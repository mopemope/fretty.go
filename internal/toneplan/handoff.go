package toneplan

import (
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/mopemope/fretty/internal/dsp"
)

const maxBatches = 8

var batchName = regexp.MustCompile(`^[A-Z2-7]{26,64}\.plan$`)
var unavailable = errors.New("Proposal queue unavailable. Check cache access and expiry")

type Batch struct {
	ID    string     `json:"id"`
	Plans []PlanSpec `json:"plans"`
}

func private(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && st.Uid == uint32(os.Geteuid()) && info.Mode().Perm()&0077 == 0
}

type queueMode int

const (
	peekQueue queueMode = iota
	readQueue
	maintainQueue
)

// Serialize expiry and publication across CLI processes. Neither the user
// request nor the proposal supplies a filesystem path.
func queue(mode queueMode) (*os.File, []os.FileInfo, error) {
	maintain := mode == maintainQueue
	base, err := os.UserCacheDir()
	if err != nil {
		return nil, nil, err
	}
	// Check the nearest existing ancestor before MkdirAll can create anything
	// through a redirected cache path. A missing XDG cache is normal.
	for parent := filepath.Clean(base); ; parent = filepath.Dir(parent) {
		if _, err := os.Lstat(parent); errors.Is(err, os.ErrNotExist) && parent != filepath.Dir(parent) {
			continue
		}
		if !dsp.DirectAssetPath(parent) {
			return nil, nil, unavailable
		}
		break
	}
	path := filepath.Join(base, "fretty-tone")
	if maintain {
		if err := os.MkdirAll(path, 0700); err != nil {
			return nil, nil, err
		}
	}
	st, err := os.Lstat(path)
	if mode == readQueue && errors.Is(err, os.ErrNotExist) {
		return nil, nil, os.ErrNotExist
	}
	if err != nil || !st.IsDir() || !private(st) {
		return nil, nil, unavailable
	}
	dir, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	opened, err := dir.Stat()
	if err != nil || !os.SameFile(st, opened) || mode != peekQueue && syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		dir.Close()
		return nil, nil, unavailable
	}
	// Leave room for a few staging files left by an interrupted store.
	files, err := dir.Readdir(2*maxBatches + 1)
	if err != nil && err != io.EOF || len(files) > 2*maxBatches {
		dir.Close()
		return nil, nil, unavailable
	}
	var live []os.FileInfo
	plans := 0
	for _, f := range files {
		// store stages and links only while holding this lock, so a staging
		// file seen here belongs to a process that stopped before cleanup.
		if strings.HasPrefix(f.Name(), ".tone-") && f.Mode().IsRegular() && private(f) && f.Size() <= MaxJSON {
			if maintain {
				if err := os.Remove(filepath.Join(path, f.Name())); err != nil {
					dir.Close()
					return nil, nil, err
				}
			}
			continue
		}
		// A writer may have stopped after linking a new set but before
		// removing the oldest one. Never expose more than maxBatches.
		if plans++; plans > maxBatches+1 {
			dir.Close()
			return nil, nil, unavailable
		}
		age := time.Since(f.ModTime())
		if !f.Mode().IsRegular() || !private(f) || !batchName.MatchString(f.Name()) || f.Size() > MaxJSON || age < 0 {
			dir.Close()
			return nil, nil, unavailable
		}
		if age >= 24*time.Hour {
			if !maintain {
				continue
			}
			if err := os.Remove(filepath.Join(path, f.Name())); err != nil {
				dir.Close()
				return nil, nil, err
			}
			continue
		}
		live = append(live, f)
	}
	slices.SortFunc(live, func(a, b os.FileInfo) int {
		if order := b.ModTime().Compare(a.ModTime()); order != 0 {
			return order
		}
		return strings.Compare(a.Name(), b.Name())
	})
	if len(live) > maxBatches {
		if maintain {
			if err := os.Remove(filepath.Join(dir.Name(), live[maxBatches].Name())); err != nil {
				dir.Close()
				return nil, nil, err
			}
		}
		live = live[:maxBatches]
	}
	return dir, live, nil
}

func store(plans []PlanSpec) (string, error) {
	b := Batch{ID: rand.Text(), Plans: plans}
	if err := publishBatch(b); err != nil {
		return "", err
	}
	return b.ID, nil
}

func publishBatch(b Batch) error {
	data, err := json.Marshal(b)
	if err != nil || len(data) > MaxJSON {
		return unavailable
	}
	dir, files, err := queue(maintainQueue)
	if err != nil {
		return err
	}
	defer dir.Close()
	// Hold the writer lock across publication and eviction. A failed write
	// or link must never cost a previously published set.
	dest := filepath.Join(dir.Name(), b.ID+".plan")
	if err := publish(dest, data); err != nil {
		return err
	}
	if len(files) == maxBatches {
		if err := os.Remove(filepath.Join(dir.Name(), files[len(files)-1].Name())); err != nil {
			return errors.Join(err, os.Remove(dest))
		}
	}
	return nil
}

func Batches() ([]Batch, error) {
	return readBatches(true)
}

// LatestBatchID checks the queue without expiring files or scanning assets.
func LatestBatchID() string {
	ids, _ := PeekBatchIDs()
	if len(ids) == 0 {
		return ""
	}
	return ids[0]
}

// PeekBatchIDs returns metadata only, including ties, for UI notifications.
func PeekBatchIDs() ([]string, error) {
	// A notification is only a hint. Never hold the nonblocking writer
	// lock or open plan contents during polling. The chooser validates both.
	dir, files, err := queue(peekQueue)
	if err != nil {
		return nil, unavailable
	}
	defer dir.Close()
	var ids []string
	for _, file := range files {
		ids = append(ids, strings.TrimSuffix(file.Name(), ".plan"))
	}
	return ids, nil
}

func readBatches(maintain bool) ([]Batch, error) {
	batches, err := listBatches(maintain)
	if len(batches) == 0 {
		return nil, unavailable
	}
	return batches, err
}

// QueueBatches returns validated sets for the chooser. An empty queue is
// normal. A failed read (including lock contention) can be retried.
func QueueBatches() ([]Batch, error) { return listBatches(true) }

func listBatches(maintain bool) ([]Batch, error) {
	mode := readQueue
	if maintain {
		mode = maintainQueue
	}
	dir, files, err := queue(mode)
	if !maintain && errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, unavailable
	}
	defer dir.Close()
	var batches []Batch
	for _, info := range files {
		f, err := os.Open(filepath.Join(dir.Name(), info.Name()))
		if err != nil {
			return nil, unavailable
		}
		data, err := io.ReadAll(io.LimitReader(f, MaxJSON+1))
		f.Close()
		var b Batch
		if err != nil || Decode(data, &b) != nil || b.ID+".plan" != info.Name() || len(b.Plans) < 1 || len(b.Plans) > 3 {
			return nil, unavailable
		}
		for i, s := range b.Plans {
			annotated, err := s.annotated()
			if err != nil {
				return nil, unavailable
			}
			b.Plans[i] = annotated
		}
		batches = append(batches, b)
	}
	return batches, nil
}
