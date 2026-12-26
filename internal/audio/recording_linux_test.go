//go:build cgo

package audio

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/mopemope/fretty/internal/config"
	"github.com/mopemope/fretty/internal/dsp"
	"github.com/mopemope/fretty/internal/library"
	"github.com/mopemope/fretty/internal/recording"
)

func waitRecording(t *testing.T, r *recorder, active bool) recording.Status {
	t.Helper()
	end := time.Now().Add(3 * time.Second)
	for time.Now().Before(end) {
		s := r.Status()
		if active && s.Active || !active && !s.Busy() {
			return s
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("active=%v status=%+v", active, r.Status())
	return recording.Status{}
}

func TestRecordingOutput(t *testing.T) {
	for _, mode := range []string{"normal", "diagnostics"} {
		t.Run(mode, func(t *testing.T) {
			base := t.TempDir()
			t.Setenv("XDG_DATA_HOME", base)
			m := prepared(t, stereoRig(t, .5, -2))
			route, err := newRoute(2, 0, 256, m)
			if err != nil {
				t.Fatal(err)
			}
			r := newRecorder(256)
			route.recording = r
			var d *diagnostics
			if mode == "diagnostics" {
				d = newDiagnostics(config.Config{}, true)
			}
			data := route.callbacks(d).Data
			in := bytes.Repeat(pcm(.25, 1), 256)
			out := make([]byte, 256*8)
			data(out, in, 256)
			if files, _ := os.ReadDir(base); len(files) != 0 {
				t.Fatal(files)
			}
			m.SetMuted(false)
			m.SetGains(-3, -4)
			r.Start()
			waitRecording(t, r, true)
			data(nil, nil, 0)
			var want []byte
			for i := range 400 {
				if i == 140 {
					m.SetMetronome(120)
				}
				if i == 250 {
					m.SetBypass(true)
				}
				n := 17 + i%85
				data(out[:n*8], in[:n*8], uint32(n))
				if i == 0 && bytes.Equal(out[:4], out[4:8]) {
					t.Fatal("mono")
				}
				for j := range n * 2 {
					x := math.Float32frombits(binary.NativeEndian.Uint32(out[j*4:]))
					want = binary.LittleEndian.AppendUint16(want, uint16(int16(math.Round(float64(x)*32768))))
				}
				clear(out)
				if i%32 == 31 {
					take := r.current.Load()
					deadline := time.Now().Add(time.Second)
					for r.Status().Active && blocksOf(take.state.Load())-take.read.Load() > 32 {
						if time.Now().After(deadline) {
							t.Fatal("writer stalled")
						}
						time.Sleep(time.Millisecond)
					}
				}
			}
			r.Stop()
			r.Stop()
			for range 100 {
				data(out, in, 256)
			}
			s := waitRecording(t, r, false)
			got, err := os.ReadFile(s.Path)
			if err != nil || s.Err != nil || len(got) != 44+len(want) || !bytes.Equal(got[44:], want) || s.Frames*4 != len(want) {
				t.Fatalf("%+v %v %d want %d", s, err, len(got), len(want))
			}
		})
	}
}

func TestRecordingStopAck(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	r := newRecorder(16)
	for i := 1; i <= 12; i++ {
		r.Start()
		waitRecording(t, r, true)
		r.publish(r.begin(), pcm(.25, .5))
		flight := r.begin()
		r.Stop()
		r.Start()
		if !r.Status().Saving || r.begin() != nil {
			t.Fatal(r.Status())
		}
		r.publish(flight, pcm(-1, -1))
		s := waitRecording(t, r, false)
		if s.Generation != uint64(i) || s.Frames != 1 || s.Err != nil {
			t.Fatal(s)
		}
	}
}

type stalled struct {
	sink
	pause chan struct{}
	fail  bool
}

func (s stalled) WriteBlock(b []byte) error {
	<-s.pause
	if s.fail {
		return io.ErrClosedPipe
	}
	return s.sink.WriteBlock(b)
}

func TestRecordingAbort(t *testing.T) {
	for _, mode := range []string{"full", "timeout", "write", "fault", "mute", "preparing", "device"} {
		t.Run(mode, func(t *testing.T) {
			base := t.TempDir()
			t.Setenv("XDG_DATA_HOME", base)
			route, _ := newBypassRoute(1, 0, 64)
			r := newRecorder(64)
			route.recording = r
			pause := make(chan struct{})
			r.open = func(...string) (sink, error) {
				if mode == "preparing" {
					<-pause
				}
				w, err := recording.New()
				return stalled{w, pause, mode == "write"}, err
			}
			route.active.Load().SetMuted(mode == "mute")
			r.Start()
			out := pcm(0, 0)
			if mode != "preparing" {
				waitRecording(t, r, true)
				route.data(out, pcm(.5), 1)
			}
			switch mode {
			case "preparing":
				r.Stop()
			case "full":
				for range slots {
					route.data(out, pcm(.5), 1)
				}
				if !r.Status().Saving || r.Status().Frames != slots || !bytes.Equal(out, pcm(.5, .5)) || route.halted() {
					t.Fatal(r.Status())
				}
			case "fault":
				route.data(out, nil, 1)
			case "device":
				route.callbacks(nil).Stop()
			case "timeout":
				r.shutdown()
				var buf bytes.Buffer
				r.report(&buf, time.Millisecond)
				if !strings.Contains(buf.String(), "timed out") {
					t.Fatal(buf.String())
				}
			}
			close(pause)
			s := waitRecording(t, r, false)
			if s.Err == nil || s.Path != "" {
				t.Fatal(s)
			}
			files, e := os.ReadDir(filepath.Join(base, "fretty", "recordings"))
			if e != nil || len(files) != 0 {
				t.Fatal(files, e)
			}
		})
	}
}

func TestRecordingSupervisor(t *testing.T) {
	for _, mode := range []string{"EOF", "context", "quit"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("XDG_DATA_HOME", t.TempDir())
			r, _ := newBypassRoute(1, 0, 64)
			r.recording = newRecorder(64)
			in, keys, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer in.Close()
			defer keys.Close()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			screen := &screenProbe{name: "BYPASS", ready: make(chan struct{})}
			go func() { done <- controlTUI(ctx, r, in, screen, "", config.Preset{}, nil, nil, nil, nil) }()
			select {
			case <-screen.ready:
			case <-time.After(3 * time.Second):
				t.Fatal("startup")
			}
			keys.WriteString("uv")
			waitRecording(t, r.recording, true)
			r.data(make([]byte, 8), pcm(.25), 1)
			switch mode {
			case "EOF":
				keys.Close()
			case "context":
				cancel()
			case "quit":
				keys.WriteString("q")
			}
			select {
			case err := <-done:
				if mode == "EOF" && !errors.Is(err, io.EOF) || mode != "EOF" && err != nil {
					t.Fatal(err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("shutdown")
			}
			var b bytes.Buffer
			r.recording.report(&b, time.Second)
			if strings.Count(b.String(), "Recording saved") != 1 || r.recording.Status().Frames != 1 || !r.active.Load().Muted() {
				t.Fatal(b.String(), r.recording.Status())
			}
		})
	}
}

func TestRecordingModes(t *testing.T) {
	for _, mode := range []string{"line", "riff", "midi", "library", "fixed", "midiLibrary"} {
		t.Run(mode, func(t *testing.T) {
			cfg := config.Config{Audio: config.Audio{BlockFrames: 128}, Riff: mode == "riff"}
			if mode == "midi" {
				cfg.MIDIDevice = "test"
			}
			var session *library.Session
			if mode == "midiLibrary" {
				cfg.MIDIDevice = "test"
				session = &library.Session{MIDIDevice: cfg.MIDIDevice}
			}
			if mode == "library" {
				session = &library.Session{}
			}
			called := false
			start := func(_ config.Audio, _ *dsp.Mono, _ io.Writer, _ *diagnostics, _ riffSource, _ *analysis, r *recorder) (*stream, error) {
				called = true
				if (r != nil) != (mode == "fixed" || mode == "library" || mode == "midiLibrary") {
					t.Fatal(mode)
				}
				return nil, errors.New("before device")
			}
			runStream(context.Background(), cfg, nil, io.Discard, mode != "line", nil, session, &dsp.Mono{}, start, nil, nil)
			if !called {
				t.Fatal("not reached")
			}
		})
	}
}

func BenchmarkRecording(b *testing.B) {
	for _, mode := range []string{"none", "off", "on"} {
		b.Run(mode, func(b *testing.B) {
			route, _ := newBypassRoute(2, 1, 256)
			route.active.Load().SetMuted(false)
			in := bytes.Repeat(pcm(-.5, .25), 256)
			out := make([]byte, len(in))
			r := newRecorder(256)
			if mode != "none" {
				route.recording = r
			}
			t := &take{}
			if mode == "on" {
				r.current.Store(t)
				r.armed.Store(t)
			}
			b.ReportAllocs()
			for b.Loop() {
				route.data(out, in, 256)
				if mode == "on" {
					// Simulate a consumer and renew the frame budget outside the callback.
					s := t.state.Load()
					t.read.Store(blocksOf(s))
					if framesOf(s) > recording.MaxFrames/2 {
						t.state.Store(0)
						t.read.Store(0)
					}
				}
			}
		})
	}
}

func TestRecordingConcurrentStop(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	route, _ := newBypassRoute(1, 0, 512)
	route.active.Load().SetMuted(false)
	r := newRecorder(512)
	route.recording = r
	in := bytes.Repeat(pcm(.125), 512)
	out := make([]byte, 4096)
	for i := range 20 {
		r.Start()
		waitRecording(t, r, true)
		route.data(out, in, 512)
		done := make(chan struct{})
		go func() {
			for range 48 {
				route.data(out, in, 512)
			}
			close(done)
		}()
		if i%2 == 0 {
			time.Sleep(20 * time.Microsecond)
		}
		r.Stop()
		atStop := r.Status().Frames
		<-done
		s := waitRecording(t, r, false)
		f, e := os.Stat(s.Path)
		if e != nil || s.Err != nil || atStop != s.Frames || f.Size() != 44+4*int64(atStop) {
			t.Fatal(atStop, s, e)
		}
	}
}

func TestRecordingAutoStop(t *testing.T) {
	r := newRecorder(128)
	take := &take{done: make(chan struct{})}
	take.state.Store(recording.MaxFrames - 7)
	r.current.Store(take)
	r.armed.Store(take)
	r.publish(r.begin(), make([]byte, 128*8))
	if r.begin() != nil || !r.Status().Saving || r.Status().Frames != recording.MaxFrames || r.lengths[0] != 7*8 {
		t.Fatal(r.Status())
	}
}

// Suspend the callback at its first diagnostic timestamp. A take started
// while it is suspended must never get that buffer, even across generations.
func TestRecordingDiagnosticEntry(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	route, _ := newBypassRoute(1, 0, 64)
	route.active.Load().SetMuted(false)
	r := newRecorder(64)
	route.recording = r
	d := newDiagnostics(config.Config{}, true)
	first := true
	d.now = func() time.Duration {
		if first {
			first = false
			r.Start()
			waitRecording(t, r, true)
		}
		return time.Millisecond
	}
	data := d.wrap(route)
	data(make([]byte, 8), pcm(-.5), 1)
	data(make([]byte, 8), pcm(.25), 1)
	r.Stop()
	s := waitRecording(t, r, false)
	b, e := os.ReadFile(s.Path)
	if e != nil || s.Frames != 1 || len(b) != 48 || !bytes.Equal(b[44:], []byte{0, 32, 0, 32}) {
		t.Fatalf("unexpected take %+v, %v", s, e)
	}
}

func TestRecordingStopDuringDiagnosticCallback(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	route, _ := newBypassRoute(1, 0, 64)
	route.active.Load().SetMuted(false)
	r := newRecorder(64)
	route.recording = r
	r.Start()
	waitRecording(t, r, true)
	route.data(make([]byte, 8), pcm(.25), 1)
	d := newDiagnostics(config.Config{}, true)
	entered, resume := make(chan struct{}), make(chan struct{})
	first := true
	d.now = func() time.Duration {
		if first {
			first = false
			close(entered)
			<-resume
		}
		return time.Millisecond
	}
	done := make(chan struct{})
	go func() { defer close(done); d.wrap(route)(make([]byte, 8), pcm(-.5), 1) }()
	<-entered
	r.Stop()
	r.Start()
	during := r.Status()
	close(resume)
	<-done
	s := waitRecording(t, r, false)
	if !during.Saving || during.Generation != 1 || s.Err != nil || s.Frames != 1 {
		t.Fatal(during, s)
	}
	r.Start()
	waitRecording(t, r, true)
	route.data(make([]byte, 8), pcm(.5), 1)
	r.Stop()
	next := waitRecording(t, r, false)
	if next.Generation != 2 || next.Frames != 1 || next.Path == s.Path || next.Err != nil {
		t.Fatal(next)
	}
}

// Pause immediately before the publication decision or after the actual
// filesystem operation but before the worker can acknowledge completion.
type pausedPublication struct {
	sink
	stage           string
	entered, resume chan struct{}
}

func (w pausedPublication) Finish(abort error, permit func(string) error, check func() error) (string, error) {
	pause := func() { close(w.entered); <-w.resume }
	path, err := w.sink.Finish(abort, func(path string) error {
		if w.stage == "before" {
			pause()
		}
		if err := permit(path); err != nil {
			return err
		}
		if w.stage == "authorized" {
			pause()
		}
		return nil
	}, check)
	if w.stage == "after" {
		pause()
	}
	return path, err
}

func pauseRecording(t *testing.T, stage string) (*recorder, chan struct{}) {
	t.Helper()
	r := newRecorder(64)
	entered, resume := make(chan struct{}), make(chan struct{})
	r.open = func(...string) (sink, error) {
		w, e := recording.New()
		if stage == "write" {
			return stalled{w, resume, false}, e
		}
		return pausedPublication{w, stage, entered, resume}, e
	}
	r.Start()
	waitRecording(t, r, true)
	r.publish(r.begin(), pcm(.25, -.5))
	r.shutdown()
	if stage != "write" {
		select {
		case <-entered:
		case <-time.After(3 * time.Second):
			close(resume)
			t.Fatal("not paused", r.Status())
		}
	}
	return r, resume
}

// Exit without resuming the worker. Go does not run its defers on os.Exit.
func TestRecordingTimeoutExit(t *testing.T) {
	if stage := os.Getenv("FRETTY_TEST_EXIT_STAGE"); stage != "" {
		r, _ := pauseRecording(t, stage)
		r.report(os.Stdout, time.Millisecond)
		os.Exit(23)
	}
	for _, stage := range []string{"write", "before", "authorized", "after"} {
		t.Run(stage, func(t *testing.T) {
			base := t.TempDir()
			cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestRecordingTimeoutExit$")
			cmd.Env = append(os.Environ(), "FRETTY_TEST_EXIT_STAGE="+stage, "XDG_DATA_HOME="+base)
			output, err := cmd.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 23 || !bytes.Contains(output, []byte("timed out")) {
				t.Fatal(err, string(output))
			}
			dir := filepath.Join(base, "fretty", "recordings")
			entries, e := os.ReadDir(dir)
			if e != nil {
				t.Fatal(e)
			}
			if stage == "authorized" {
				if len(entries) != 0 || !bytes.Contains(output, []byte("Check")) {
					t.Fatal(entries, string(output))
				}
				return
			}
			if stage != "after" {
				if len(entries) != 0 || !bytes.Contains(output, []byte("Publication canceled")) {
					t.Fatal(entries, string(output))
				}
				return
			}
			if len(entries) != 1 || !strings.HasSuffix(entries[0].Name(), ".wav") {
				t.Fatal(entries)
			}
			path := filepath.Join(dir, entries[0].Name())
			b, e := os.ReadFile(path)
			if e != nil || !bytes.Contains(output, []byte(path)) || len(b) != 48 || binary.LittleEndian.Uint32(b[40:]) != 4 || !bytes.Equal(b[44:], []byte{0, 32, 0, 192}) {
				t.Fatal(e, string(output), b)
			}
		})
	}
}

func TestRecordingTimeoutDuringPublication(t *testing.T) {
	for _, stage := range []string{"before", "authorized", "after"} {
		t.Run(stage, func(t *testing.T) {
			base := t.TempDir()
			t.Setenv("XDG_DATA_HOME", base)
			dir := filepath.Join(base, "fretty", "recordings")
			r, resume := pauseRecording(t, stage)
			var out bytes.Buffer
			r.report(&out, time.Millisecond)
			if stage == "after" {
				entries, err := os.ReadDir(dir)
				if err != nil || len(entries) != 1 {
					close(resume)
					t.Fatal(err, entries)
				}
				target := filepath.Join(dir, entries[0].Name())
				if err = os.Rename(target, target+".original"); err != nil {
					close(resume)
					t.Fatal(err)
				}
				if err = os.WriteFile(target, []byte("keep"), 0600); err != nil {
					close(resume)
					t.Fatal(err)
				}
			}
			close(resume)
			s := waitRecording(t, r, false)
			if stage != "after" {
				entries, err := os.ReadDir(dir)
				if err != nil || len(entries) != 0 || s.Err == nil || s.Path != "" {
					t.Fatal(s, entries, err)
				}
			} else {
				b, err := os.ReadFile(s.Path)
				if err != nil || string(b) != "keep" || !strings.Contains(out.String(), s.Path) {
					t.Fatal(err, s, out.String())
				}
			}
		})
	}
}

func TestRecordingUnsupportedRecovery(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	route, _ := newBypassRoute(1, 0, 64)
	route.active.Load().SetMuted(false)
	r := newRecorder(64)
	route.recording = r
	open := r.open
	r.open = func(...string) (sink, error) { return nil, syscall.EOPNOTSUPP }
	r.Start()
	failed := waitRecording(t, r, false)
	if !errors.Is(failed.Err, syscall.EOPNOTSUPP) || failed.Path != "" || r.begin() != nil {
		t.Fatal(failed)
	}
	out := make([]byte, 8)
	route.data(out, pcm(.25), 1)
	if route.halted() || !bytes.Equal(out, pcm(.25, .25)) {
		t.Fatal(out)
	}
	r.open = open
	r.Start()
	waitRecording(t, r, true)
	route.data(out, pcm(.25), 1)
	r.Stop()
	next := waitRecording(t, r, false)
	if next.Generation != failed.Generation+1 || next.Path == "" || next.Err != nil || next.Frames != 1 {
		t.Fatal(next)
	}
}

func TestRecordingLiveRigExclusions(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_DATA_HOME", root)
	r := newRecorder(64, t.TempDir())
	r.Start(root)
	if result := waitRecording(t, r, false); result.Err == nil || result.Path != "" {
		t.Fatal(result)
	}
}

func TestRecordingPair(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	route, err := newBypassRoute(2, 1, 128)
	if err != nil {
		t.Fatal(err)
	}
	route.active.Load().SetMuted(false)
	r := newRecorder(128)
	route.recording = r
	r.StartPair()
	if !waitRecording(t, r, true).Pair {
		t.Fatal("not armed")
	}
	// Aliased buffers ensure raw DI must be captured before rendering.
	for _, n := range []int{128, 17, 3} {
		in := bytes.Repeat(pcm(-.5, .25), n)
		route.data(in, in, uint32(n))
	}
	r.Stop()
	s := waitRecording(t, r, false)
	if s.Err != nil || s.Frames != 148 || s.DIPath != strings.TrimSuffix(s.Path, ".wav")+".di.wav" {
		t.Fatal(s)
	}
	dry, err := dsp.ReadDI(s.DIPath)
	if err != nil || len(dry) != s.Frames {
		t.Fatal(err, len(dry))
	}
	mix, err := os.ReadFile(s.Path)
	if err != nil || len(mix) != 44+s.Frames*4 {
		t.Fatal(err, len(mix))
	}
	for i, x := range dry {
		if x != .25 || binary.LittleEndian.Uint32(mix[44+i*4:]) != 0x20002000 {
			t.Fatal(i, x)
		}
	}
}

type failedPublication struct{ sink }

func (w failedPublication) Finish(_ error, permit func(string) error, check func() error) (string, error) {
	return w.sink.Finish(errors.New("publication failure"), permit, check)
}

func TestRecordingPairPartialFailure(t *testing.T) {
	for _, failDI := range []bool{false, true} {
		t.Setenv("XDG_DATA_HOME", t.TempDir())
		r := newRecorder(128)
		open := r.openPair
		r.openPair = func(extra ...string) (sink, sink, error) {
			mix, dry, err := open(extra...)
			if failDI {
				dry = failedPublication{dry}
			} else {
				mix = failedPublication{mix}
			}
			return mix, dry, err
		}
		r.StartPair()
		waitRecording(t, r, true)
		r.publish(r.begin(), pcm(.25, .25))
		r.Stop()
		s := waitRecording(t, r, false)
		want, path := "DI saved, Mix failed", s.DIPath
		if failDI {
			want, path = "Mix saved, DI failed", s.Path
		}
		if s.Err == nil || !strings.Contains(s.Err.Error(), want) || (s.Path != "") != failDI || (s.DIPath != "") == failDI {
			t.Fatal(s)
		}
		if _, err := os.Stat(path); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRecordingPairLimit(t *testing.T) {
	r := newRecorder(128)
	v := &take{done: make(chan struct{})}
	v.result.Pair = true
	v.state.Store(recording.MaxDIFrames - 7)
	r.current.Store(v)
	r.armed.Store(v)
	r.diInput[27], r.diInput[28] = 1, 2
	r.publish(r.begin(), make([]byte, 128*8))
	if r.begin() != nil || !r.Status().Saving || r.Status().Frames != recording.MaxDIFrames || r.lengths[0] != 7*8 || r.ring[0][83] != 1 || r.ring[0][84] != 0 {
		t.Fatal(r.Status())
	}
}

func TestRecordingExcludesPhysicalModelParent(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if err := os.Mkdir(b+"/sub", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(b+"/sub", a+"/link"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../nam/testdata/synthetic.nam")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b+"/amp.nam", raw, 0600); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{Audio: config.Audio{InputDevice: "in", OutputDevice: "out", SampleRateHz: 48000, BlockFrames: 128}, Preset: config.Preset{ModelFile: a + "/link/../amp.nam"}}
	stop := errors.New("mock start")
	start := func(_ config.Audio, _ *dsp.Mono, _ io.Writer, _ *diagnostics, _ riffSource, _ *analysis, r *recorder) (*stream, error) {
		for _, home := range []string{b, a} {
			t.Setenv("XDG_DATA_HOME", home)
			w, err := r.open()
			if err == nil {
				w.Finish(stop, nil, nil)
			}
			if home == b && (err == nil || !strings.Contains(err.Error(), "asset folders")) || home == a && err != nil {
				t.Errorf("home %s, asset directory %s: %v", home, b, err)
			}
		}
		return nil, stop
	}
	if err := runWith(t.Context(), cfg, nil, io.Discard, true, "", nil, start); !errors.Is(err, stop) {
		t.Fatal(err)
	}
}
