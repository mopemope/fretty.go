// Package recording writes private, bounded stereo mixes and mono DI takes on the worker thread.
package recording

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/mopemope/fretty/internal/assetpath"
)

const Rate = 48000
const MaxDIFrames = Rate * 30
const MaxFrames = Rate * 600

type file interface {
	io.Writer
	io.WriterAt
	Sync() error
	Close() error
}

type WAV struct {
	di      bool
	dir     *os.Root
	f       file
	inode   *os.File
	source  linkSource
	link    linkFunc
	name    string
	frames  int
	failure error
	buf     [512 * 4]byte
}

// recordingsDir resolves the private take folder without checking where the
// process runs. Writers must use destination instead.
func recordingsDir() (string, error) {
	base := os.Getenv("XDG_DATA_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".local", "share")
	}
	base = strings.TrimRight(base, "/")
	if !filepath.IsAbs(base) || filepath.Clean(base) != base || !utf8.ValidString(base) || strings.IndexFunc(base, unicode.IsControl) >= 0 {
		return "", errors.New("Invalid recording path")
	}
	return filepath.Join(base, "fretty", "recordings"), nil
}

// A new take is never written inside the working directory or an asset
// folder, so it cannot end up in a workspace by accident.
func destination(exclude []string) (string, error) {
	path, err := recordingsDir()
	if err != nil {
		return "", err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for _, dir := range append(exclude, cwd) {
		if dir == "" {
			continue
		}
		abs, err := assetpath.Clean(dir)
		if err != nil {
			return "", err
		}
		if resolved, e := filepath.EvalSymlinks(abs); e == nil {
			abs = resolved
		}
		if rel, e := filepath.Rel(abs, path); e == nil && (rel == "." || filepath.IsLocal(rel)) {
			return "", errors.New("Choose a recording folder outside the workspace and asset folders")
		}
	}
	return path, nil
}

func owner(info os.FileInfo) uint32 { return info.Sys().(*syscall.Stat_t).Uid }

// Descend through pinned directories. Shared sticky ancestors (e.g. /tmp)
// are allowed only above the user-owned data home.
func privateDir(path string, create bool) (*os.Root, error) {
	root, err := os.OpenRoot("/")
	if err != nil {
		return nil, err
	}
	defer func() {
		if root != nil {
			root.Close()
		}
	}()
	top, err := root.Stat(".")
	if err != nil {
		return nil, err
	}
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	for i, name := range parts {
		info, e := root.Lstat(name)
		if create && errors.Is(e, os.ErrNotExist) {
			if e = root.Mkdir(name, 0700); e != nil {
				return nil, e
			}
			info, e = root.Lstat(name)
		}
		if e != nil {
			return nil, e
		}
		mine := owner(info) == uint32(os.Geteuid())
		trusted := mine || owner(info) == owner(top)
		safe := info.Mode().Perm()&0022 == 0
		if !info.IsDir() || !trusted || (!safe && info.Mode()&os.ModeSticky == 0) ||
			(i >= len(parts)-3 && (!mine || !safe)) || (i >= len(parts)-2 && info.Mode().Perm() != 0700) {
			return nil, fmt.Errorf("Check recording directory ownership, permissions and links (%q)", name)
		}
		next, e := root.OpenRoot(name)
		if e != nil {
			return nil, e
		}
		root.Close()
		root = next
		actual, e := root.Stat(".")
		if e != nil || !os.SameFile(info, actual) {
			return nil, errors.New("Recording directory changed")
		}
		if mine && safe {
			if _, e := root.Lstat(".git"); e == nil || !errors.Is(e, os.ErrNotExist) {
				return nil, errors.New("Choose a recording folder outside Git worktrees")
			}
		}
	}
	dir := root
	root = nil
	return dir, nil
}

func New(exclude ...string) (*WAV, error) {
	return newWAV(exclude, anonymous, linkFile)
}

// NewDI stores the selected input as mono IEEE float, keeping four bytes per frame.
func NewDI(exclude ...string) (*WAV, error) {
	w, err := New(exclude...)
	if err != nil {
		return nil, err
	}
	w.di = true
	w.name = strings.TrimSuffix(w.name, ".wav") + ".di.wav"
	return w, nil
}

func newWAV(exclude []string, open func(*os.Root) (*os.File, error), link linkFunc) (*WAV, error) {
	path, err := destination(exclude)
	if err != nil {
		return nil, err
	}
	dir, err := privateDir(path, true)
	if err != nil {
		return nil, err
	}
	var id [6]byte
	rand.Read(id[:])
	name := time.Now().UTC().Format("20060102T150405Z-") + hex.EncodeToString(id[:]) + ".wav"
	f, err := open(dir)
	if err != nil {
		dir.Close()
		if errors.Is(err, syscall.EOPNOTSUPP) || errors.Is(err, syscall.EISDIR) || errors.Is(err, syscall.EINVAL) {
			return nil, fmt.Errorf("O_TMPFILE unsupported: %w", err)
		}
		return nil, fmt.Errorf("Cannot create an anonymous recording file: %w", err)
	}
	w := &WAV{dir: dir, name: name, f: f, link: link}
	w.inode, err = pin(f)
	if err == nil {
		err = w.verifyInode(0)
	}
	if err == nil {
		w.source, err = selectSource(w.inode, dir, link)
		if err != nil {
			err = fmt.Errorf("Cannot publish recording: %w", err)
		}
	}
	if err == nil {
		err = w.write(make([]byte, 44))
	}
	if err != nil {
		_, err = w.Finish(err, nil, nil)
		return nil, err
	}
	return w, nil
}

func (w *WAV) write(data []byte) error {
	n, err := w.f.Write(data)
	if err == nil && n != len(data) {
		err = io.ErrShortWrite
	}
	w.failure = err
	return err
}

func pcm(x float32) int16 {
	if !(-math.MaxFloat32 <= x && x <= math.MaxFloat32) {
		return 0
	}
	return int16(min(32767, max(-32768, math.Round(float64(x)*32768))))
}

func (w *WAV) WriteBlock(raw []byte) error {
	if w.failure != nil {
		return w.failure
	}
	if w.di {
		if len(raw)%4 != 0 {
			w.failure = errors.New("Incomplete DI frame")
			return w.failure
		}
		raw = raw[:min(len(raw), 4*(MaxDIFrames-w.frames))]
		for len(raw) > 0 {
			n := min(len(raw), len(w.buf))
			for i := 0; i < n; i += 4 {
				bits := binary.NativeEndian.Uint32(raw[i:])
				if bits&0x7fffffff > math.Float32bits(math.MaxFloat32) {
					bits = 0
				}
				binary.LittleEndian.PutUint32(w.buf[i:], bits)
			}
			if err := w.write(w.buf[:n]); err != nil {
				return err
			}
			w.frames += n / 4
			raw = raw[n:]
		}
		return nil
	}
	if len(raw)%8 != 0 {
		w.failure = errors.New("Incomplete recording frame")
		return w.failure
	}
	raw = raw[:min(len(raw), 8*(MaxFrames-w.frames))]
	for len(raw) > 0 {
		n := min(len(raw)/8, len(w.buf)/4)
		for i := range n * 2 {
			x := math.Float32frombits(binary.NativeEndian.Uint32(raw[i*4:]))
			binary.LittleEndian.PutUint16(w.buf[i*2:], uint16(pcm(x)))
		}
		if err := w.write(w.buf[:n*4]); err != nil {
			return err
		}
		w.frames += n
		raw = raw[n*8:]
	}
	return nil
}

func header(bytes int) [44]byte {
	var h [44]byte
	le := binary.LittleEndian
	size := uint32(bytes)
	copy(h[:], "RIFF")
	le.PutUint32(h[4:], 36+size)
	copy(h[8:], "WAVEfmt ")
	le.PutUint32(h[16:], 16)
	le.PutUint16(h[20:], 1)
	le.PutUint16(h[22:], 2)
	le.PutUint32(h[24:], Rate)
	le.PutUint32(h[28:], Rate*4)
	le.PutUint16(h[32:], 4)
	le.PutUint16(h[34:], 16)
	copy(h[36:], "data")
	le.PutUint32(h[40:], size)
	return h
}

func diHeader(bytes int) [44]byte {
	h := header(bytes)
	binary.LittleEndian.PutUint16(h[20:], 3)
	binary.LittleEndian.PutUint16(h[22:], 1)
	binary.LittleEndian.PutUint16(h[34:], 32)
	return h
}

func (w *WAV) finalize() error {
	if w.frames == 0 {
		return errors.New("Empty recording")
	}
	h := header(w.frames * 4)
	if w.di {
		h = diHeader(w.frames * 4)
	}
	if n, err := w.f.WriteAt(h[:], 0); err != nil {
		return err
	} else if n != len(h) {
		return io.ErrShortWrite
	}
	return w.f.Sync()
}

// Rewalk without creating anything. A pinned directory can stay open after
// it has been moved or replaced, while its advertised path is no longer valid.
func (w *WAV) verifyDir() error {
	current, err := privateDir(w.dir.Name(), false)
	if err != nil {
		return err
	}
	defer current.Close()
	a, err := current.Stat(".")
	if err != nil {
		return err
	}
	b, err := w.dir.Stat(".")
	if err != nil {
		return err
	}
	if !os.SameFile(a, b) {
		return errors.New("Recording directory changed")
	}
	return nil
}

func (w *WAV) verifyInode(size int64) error {
	info, err := w.inode.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || owner(info) != uint32(os.Geteuid()) || info.Mode().Perm() != 0600 || info.Sys().(*syscall.Stat_t).Nlink != 0 || info.Size() != size {
		return errors.New("Check recording file ownership, permissions, link count and size")
	}
	return nil
}

// Finish consumes the writer. No directory entry exists until linkat
// succeeds. The one-time permit reserves the name for timeout reporting.
// The final check rejects expiry or a fault after permit. Never unlink a name
// that may already have been replaced by someone else.
func (w *WAV) Finish(abort error, permit func(string) error, check func() error) (string, error) {
	defer w.dir.Close()
	if w.source.fd != nil && w.source.fd != w.inode {
		defer w.source.fd.Close()
	}
	if w.inode != nil {
		defer w.inode.Close()
	}
	err := errors.Join(abort, w.failure)
	if err == nil {
		err = w.finalize()
	}
	if err = errors.Join(err, w.f.Close()); err != nil {
		return "", err
	}
	dir, err := w.dir.Open(".")
	if err != nil {
		return "", err
	}
	defer dir.Close()
	if err = w.verifyDir(); err != nil {
		return "", err
	}
	if err = w.verifyInode(int64(44 + w.frames*4)); err != nil {
		return "", err
	}
	path := filepath.Join(w.dir.Name(), w.name)
	if permit != nil {
		if err = permit(path); err != nil {
			return "", err
		}
	}
	if err = w.link(w.source, dir, w.name, check); err != nil {
		return "", fmt.Errorf("Cannot publish recording: %w", err)
	}
	// A changed directory or destination must not be announced as a
	// confirmed save. The successful link is never undone by path.
	if err = w.verifyDir(); err != nil {
		return "", fmt.Errorf("Recording published but destination unverified %q: %w", path, err)
	}
	actual, err := w.dir.Lstat(w.name)
	source, statErr := w.inode.Stat()
	if err != nil || statErr != nil || !os.SameFile(source, actual) {
		return "", fmt.Errorf("Recording published but file unverified %q", path)
	}
	return path, nil
}

// NewPair reserves two independent anonymous files with a shared take name.
// Each publication retains the same no-overwrite checks as a single take.
func NewPair(exclude ...string) (*WAV, *WAV, error) {
	mix, err := New(exclude...)
	if err != nil {
		return nil, nil, err
	}
	di, err := NewDI(exclude...)
	if err != nil {
		_, err = mix.Finish(err, nil, nil)
		return nil, nil, err
	}
	di.name = strings.TrimSuffix(mix.name, ".wav") + ".di.wav"
	return mix, di, nil
}

// CheckDestination checks existing ancestors without writing a probe file.
// A missing directory is distinct from a verified existing one.
func CheckDestination(exclude ...string) error {
	path, err := destination(exclude)
	if err != nil {
		return err
	}
	dir, err := privateDir(path, false)
	if err != nil {
		return err
	}
	return dir.Close()
}
