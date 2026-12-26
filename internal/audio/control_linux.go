//go:build cgo

package audio

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mopemope/fretty/internal/assetpath"
	"github.com/mopemope/fretty/internal/config"
	"github.com/mopemope/fretty/internal/dsp"
	"github.com/mopemope/fretty/internal/library"
	"github.com/mopemope/fretty/internal/tui"
)

// prepare finishes all model I/O and prewarming before PulseAudio is initialized.
func prepare(preset config.Preset) (*dsp.Mono, error) {
	if preset.Rig != nil {
		m, err := preset.Rig.Prepare()
		if err != nil {
			return nil, err
		}
		m.SetGains(preset.InputDB, preset.OutputDB)
		return m, nil
	}
	if preset.ModelFile == "" {
		m := &dsp.Mono{}
		m.SetGains(preset.InputDB, preset.OutputDB)
		return m, nil
	}
	return PrepareNAM(preset, false)
}

var (
	errStopped   = errors.New("Audio stream stopped. Check device connections")
	errBuffer    = errors.New("Invalid audio buffer size. Check the server format")
	errInference = errors.New("Non-finite DSP result. Output stopped")
)

func (r *route) faultError() error {
	switch r.fault.Load() {
	case faultStopped:
		return errStopped
	case faultBuffer:
		return errBuffer
	case faultInference:
		return errInference
	}
	return nil
}

// Run starts a replacement only after runStream has joined all old callbacks.
func Run(ctx context.Context, cfg config.Config, in *os.File, w io.Writer, interactive bool, path string, prepared *dsp.Mono) error {
	return runWith(ctx, cfg, in, w, interactive, path, prepared, open)
}

type openStream func(config.Audio, *dsp.Mono, io.Writer, *diagnostics, riffSource, *analysis, *recorder) (*stream, error)

func runWith(ctx context.Context, cfg config.Config, in *os.File, w io.Writer, interactive bool, path string, prepared *dsp.Mono, start openStream) (err error) {
	if ctx.Err() != nil {
		return nil
	}
	withLibrary := cfg.ConfiguredLibrary || cfg.LibraryDir != ""
	if cfg.Compare != [2]string{} && (!interactive || !cfg.Riff || withLibrary || cfg.HasEffects() || path != "") {
		return errors.New("Model comparison requires riff playback")
	}
	if withLibrary && (!interactive || cfg.Riff || cfg.Rig == nil) {
		return errors.New("Library switching requires a live input Rig")
	}
	var catalog *library.Catalog
	if withLibrary {
		catalog, err = library.ScanEditor(cfg)
		if err != nil {
			return err
		}
	}
	var report *libraryReport
	var d *diagnostics
	if path != "" {
		f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			return fmt.Errorf("diagnostics: %w", e)
		}
		if !withLibrary {
			d = newDiagnostics(cfg, interactive)
			defer func() { err = errors.Join(err, d.finish(f, 2*time.Second)) }()
		} else {
			report = newLibraryReport(cfg)
			defer func() { err = errors.Join(err, writeDiagnostics(f, 2*time.Second, report)) }()
		}
	}
	var click *library.ClickSettings
	if interactive && !cfg.Riff {
		initial, loadErr := library.LoadClick(cfg.OutputDB)
		settings := initial
		click = &settings
		if loadErr != nil {
			_ = writeStartup(ctx, w, fmt.Sprintf("Cannot load click settings, using defaults: %v\n", loadErr))
		}
		// All replacement streams and callbacks have joined before saving.
		// A signal has usually cancelled ctx by now, so report a failed save
		// without it; writeStartup still bounds the wait.
		defer func() {
			if settings != initial {
				if saveErr := settings.Save(); saveErr != nil {
					_ = writeStartup(context.WithoutCancel(ctx), w, fmt.Sprintf("Cannot save click settings: %v\n", saveErr))
				}
			}
		}()
	}
	if !withLibrary {
		standalone := cfg.Rig == nil && (cfg.Name == "" || cfg.ModelFile != "" && d == nil && cfg.Oversample == "")
		savedRig := cfg.Rig != nil && cfg.RigPath != "" && d == nil && cfg.Oversample == ""
		if interactive && !cfg.Riff && (standalone || savedRig) && cfg.MIDIDevice == "" {
			return runAmp(ctx, cfg, in, w, d, prepared, start, click)
		}
		return runStream(ctx, cfg, in, w, interactive, d, nil, prepared, start, nil, click)
	}
	session := &library.Session{Catalog: catalog, MIDIDevice: cfg.MIDIDevice, MIDIOutput: cfg.MIDIOutput}
	session.RestoreSelection()
	defer func() {
		if saveErr := session.SaveSelection(); saveErr != nil {
			_ = writeStartup(context.WithoutCancel(ctx), w, fmt.Sprintf("Cannot save library state: %v\n", saveErr))
		}
	}()
	session.PreparePlayback = func(ctx context.Context, p config.Preset) (*library.Ready, error) {
		if cfg.Oversample != "" {
			ready, _, err := prepareOversample(ctx, p, cfg.Audio, cfg.Oversample, checkSingle)
			return ready, err
		}
		return library.Prepare(p)
	}
	ready, err := session.PreparePlayback(ctx, cfg.Preset)
	if ctx.Err() != nil {
		return nil
	}
	if err != nil {
		if report != nil {
			report.SetupError = "model"
		}
		return err
	}
	for ready != nil && ctx.Err() == nil {
		cfg.Preset = ready.Preset
		session.Next = nil
		if report != nil {
			d = report.stream(cfg)
			session.BeginSwitch = report.request(d)
		}
		err = runStream(ctx, cfg, in, w, true, d, session, ready.Mono, start, nil, click)
		// If a Pack candidate could not open its stream, retry the
		// still-unplayed return Rig once, with the editor handoff intact.
		h := session.PackRestart
		retry := err != nil && h != nil && !h.Returning && session.Return != nil && ctx.Err() == nil
		if report != nil {
			// The Return retry is another stream, so record the restart that
			// leads to it and keep the report readable by its summary.
			report.finishStream(d, session.Next != nil || retry)
		}
		if err != nil {
			if retry {
				if writeErr := writeStartup(ctx, w, fmt.Sprintf("Pack preview restart failed: %v\n", err)); writeErr != nil {
					return errors.Join(err, writeErr)
				}
				h.Active, h.Returning, h.Failed, h.Candidate = false, true, true, nil
				ready, session.Return = session.Return, nil
				ready.Mono.SetMuted(true)
				continue
			}
			return err
		}
		ready = session.Next
	}
	return nil
}

func runStream(ctx context.Context, cfg config.Config, in *os.File, w io.Writer, interactive bool, d *diagnostics, session *library.Session, mono *dsp.Mono, start openStream, amp *ampSession, click *library.ClickSettings) (err error) {
	if ctx.Err() != nil {
		return nil
	}
	var source riffSource
	var comparison *tui.Comparison
	if cfg.Compare != [2]string{} {
		message := "Rendering both versions of the same riff. Press Ctrl+C to cancel.\n"
		if cfg.ReampDI != "" {
			message = "Rendering DI loop. Press Ctrl+C to cancel.\n"
		}
		if err := writeStartup(ctx, w, message); err != nil || ctx.Err() != nil {
			return err
		}
		source, comparison, err = prepareComparison(ctx, cfg)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			return err
		}
	} else if cfg.Riff {
		source = riffCallback
	}
	return serveStream(ctx, cfg, in, w, interactive, d, session, mono, start, amp, click, source, comparison)
}

func serveStream(ctx context.Context, cfg config.Config, in *os.File, w io.Writer, interactive bool, d *diagnostics, session *library.Session, mono *dsp.Mono, start openStream, amp *ampSession, click *library.ClickSettings, source riffSource, comparison *tui.Comparison) (err error) {
	// Only the replacement stream may deliver the previous UI's notice.
	// Discard it on any startup failure, including a failed device open.
	var notice *library.SwitchRequest
	if session != nil {
		notice, session.RestartNotice = session.RestartNotice, nil
	}
	if comparison != nil {
		cfg.InputDB, cfg.OutputDB = 0, -18
		mono = &dsp.Mono{}
		mono.SetGains(cfg.InputDB, cfg.OutputDB)
	}
	if mono == nil {
		mono, err = prepareFixed(ctx, cfg, d, checkSingle)
	}
	// Ctrl+C during the oversampling timing run is a cancellation, not a model fault.
	if ctx.Err() != nil {
		return nil
	}
	if err != nil {
		if d != nil {
			d.fail("model", d.now())
		}
		return err
	}
	// Collect the device report without blocking device initialization on stdout.
	var report strings.Builder
	if cfg.Oversample != "" {
		if hasNAM(cfg.Preset) {
			fmt.Fprintf(&report, "NAM %s (+%d samples)\n", mono.QualityLabel(), mono.OversampleDelay())
		} else {
			report.WriteString("No NAM (oversampling unavailable)\n")
		}
	}
	if cfg.Rig != nil {
		fmt.Fprintf(&report, "Rig %q\n", cfg.Name)
		for i, b := range cfg.Rig.Blocks {
			adj := mono.Correction(i)
			if b.Calibrate || b.Normalize || b.SendCalibrated {
				fmt.Fprintf(&report, "%q trim IN %+.2f / OUT %+.2f dB\n", b.ID, adj.Input, adj.Output)
			}
		}
	}
	if cfg.ModelFile != "" {
		fmt.Fprintf(&report, "NAM %q\n", filepath.Base(cfg.ModelFile))
	}
	if backend := mono.NAMBackend(); backend != "" {
		fmt.Fprintf(&report, "NAM backend: %s\n", backend)
	}
	var a *analysis
	if interactive && !cfg.Riff {
		a = &analysis{}
		join := a.start()
		defer join() // registered before s.close so callbacks finish first
	}
	if d != nil && d.live != nil {
		d.live.Delay = mono.OversampleDelay()
		if cfg.Oversample == "4" || cfg.Oversample == "auto" {
			d.live.Factor = mono.OversampleFactor()
		}
		d.live.Open = d.now()
	}
	var rec *recorder
	fixed := session == nil && cfg.MIDIDevice == ""
	liveLibrary := session != nil && !session.Offline
	if interactive && !cfg.Riff && (fixed || liveLibrary) && comparison == nil {
		dirs := []string{cfg.ModelDir, cfg.IRDir, cfg.PresetDir, cfg.RigDir, cfg.LibraryDir}
		if cab := mono.SessionCabFile(); cab != "" {
			dirs = append(dirs, assetpath.Parent(cab))
		}
		if cfg.ModelFile != "" {
			dirs = append(dirs, assetpath.Parent(cfg.ModelFile))
		}
		if cfg.Rig != nil {
			for _, block := range cfg.Rig.Blocks {
				if block.File != "" {
					dirs = append(dirs, assetpath.Parent(block.File))
				}
			}
		}
		rec = newRecorder(cfg.Audio.BlockFrames, dirs...)
	}
	s, err := start(cfg.Audio, mono, &report, d, source, a, rec)
	if err != nil {
		if d != nil {
			d.fail("open", d.now())
		}
		if amp != nil {
			return &ampOpenError{fmt.Errorf("%s%w", report.String(), err)}
		}
		return fmt.Errorf("%s%w", report.String(), err)
	}
	var port *tui.AmpPort
	if amp != nil {
		// The old stream has joined. Drop the rollback reference before
		// entering the new event loop, which can run indefinitely.
		amp.previous = nil
		port = amp.port
	}
	if d != nil && d.live != nil {
		d.live.Started = d.now()
	}
	defer func() {
		if d != nil && d.live != nil {
			d.live.Closing = d.now()
		}
		closeErr := s.close()
		if d != nil && closeErr != nil {
			d.fail("close", d.now())
		}
		err = s.route.finalError(err, closeErr)
		rec.report(w, 2*time.Second)
	}()
	if d != nil {
		s.route.mark = d.mark
		if interactive {
			report.WriteString("Diagnostics enabled. Press Ctrl+O to mark an audible gap.\n")
		} else {
			report.WriteString("Diagnostics enabled. Type mark to flag an audible gap.\n")
		}
	}
	if interactive {
		if session != nil {
			session.RestartNotice = notice
			defer func() {
				if session.RestartNotice == notice {
					session.RestartNotice = nil
				}
			}()
		}
		return controlTUI(ctx, s.route, in, w, report.String(), cfg.Preset, session, comparison, port, click)
	}
	return control(ctx, s.route, in, w, report.String())
}

// A final callback can fail while quit, EOF or cancellation is being handled.
// Check the latched fault after Uninit has joined the audio thread.
func (r *route) finalError(err, closeErr error) error {
	if fault := r.faultError(); fault != nil && !errors.Is(err, fault) {
		err = errors.Join(err, fault)
	}
	return errors.Join(err, closeErr)
}

const prompt = "Muted. Type unmute to play, mute to silence or quit to exit. Commands have no echo from the app.\n"

// The CLI owns stdout for the lifetime of the process. A blocked Write may
// outlive shutdown, so the writer must hold no stream or callback resources.
func writeStartup(ctx context.Context, w io.Writer, message string) error {
	result := make(chan error, 1)
	go func() {
		n, err := io.WriteString(w, message)
		if err == nil && n != len(message) {
			err = io.ErrShortWrite
		}
		result <- err
	}()
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return nil
	case <-timer.C:
		return errors.New("Timed out writing startup instructions")
	case err := <-result:
		return err
	}
}

func control(ctx context.Context, r *route, in io.Reader, w io.Writer, report string) error {
	defer r.active.Load().SetMuted(true)
	// Accept unmute only after the entire startup message has been written.
	if err := writeStartup(ctx, w, report+prompt); err != nil || ctx.Err() != nil {
		return err
	}
	lines := make(chan string)
	done := make(chan struct{})
	defer close(done)
	scanner := bufio.NewScanner(in)
	go func() {
		defer close(lines)
		for scanner.Scan() {
			select {
			case lines <- scanner.Text():
				if scanner.Text() == "quit" {
					return
				}
			case <-done:
				return
			}
		}
	}()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		if err := r.streamError(); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		case line, ok := <-lines:
			if !ok {
				return scanner.Err()
			}
			switch line {
			case "quit":
				return nil
			case "mark":
				if r.mark != nil {
					r.mark()
				} else {
					// Unrecognized commands must still fail closed.
					r.active.Load().SetMuted(true)
				}
			case "unmute":
				if ctx.Err() != nil {
					return nil
				}
				r.active.Load().SetMuted(false)
			default:
				// Both "mute" and unrecognized input fail closed.
				r.active.Load().SetMuted(true)
			}
		}
	}
}

func (r *route) streamError() error {
	if err := r.faultError(); err != nil {
		return err
	}
	if r.stopped.Load() {
		return errStopped
	}
	return nil
}

// prepareFixed captures the decision before the stream can start callbacks.
func prepareFixed(ctx context.Context, cfg config.Config, d *diagnostics, check singleBudget) (*dsp.Mono, error) {
	var mono *dsp.Mono
	var err error
	var result admission
	if cfg.Oversample != "" {
		var ready *library.Ready
		ready, result, err = prepareOversample(ctx, cfg.Preset, cfg.Audio, cfg.Oversample, check)
		if err == nil {
			mono = ready.Mono
		} else if cfg.Rig == nil {
			// The single capture is wrapped in a Rig for the timing probe.
			// Keep errors tied to the user's actual configuration field.
			err = fmt.Errorf("model_file: cannot prepare NAM model: %w", err)
		}
	} else {
		mono, err = prepare(cfg.Preset)
	}
	if err == nil && d != nil && d.NAM != nil {
		d.NAM.prepared(cfg, mono.OversampleFactor(), result)
	}
	return mono, err
}
