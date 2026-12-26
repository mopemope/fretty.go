//go:build cgo

package audio

import (
	"context"
	"errors"
	"io"
	"os"

	"github.com/mopemope/fretty/internal/config"
	"github.com/mopemope/fretty/internal/dsp"
	"github.com/mopemope/fretty/internal/library"
	"github.com/mopemope/fretty/internal/tui"
)

// Only a failure returned directly by open is eligible for rollback.
type ampOpenError struct{ error }

func (e *ampOpenError) Unwrap() error { return e.error }

// The stopped processor is eligible for rollback only until the next open.
type ampSession struct {
	port     *tui.AmpPort
	previous *dsp.Mono
}

func runAmp(ctx context.Context, cfg config.Config, in *os.File, w io.Writer, d *diagnostics, mono *dsp.Mono, start openStream, click *library.ClickSettings) error {
	port := &tui.AmpPort{
		StartAI: cfg.StartAI, Audio: cfg.Audio,
		Dir: cfg.ModelDir, IRDir: cfg.IRDir, RigDir: cfg.RigDir, PresetDir: cfg.PresetDir,
	}
	port.DownloadDir, _ = config.DownloadDir()
	amp := &ampSession{port: port}
	if d != nil || cfg.Oversample != "" {
		if d != nil {
			port.Disabled = "--diagnostics"
		}
		if cfg.Oversample != "" {
			port.Disabled += " --oversample " + cfg.Oversample
		}
		return runStream(ctx, cfg, in, w, true, d, nil, mono, start, amp, click)
	}
	if cfg.Rig != nil {
		// Pin the initial --rig assets too, so rollback cannot silently load changed files.
		ready, err := library.Prepare(cfg.Preset)
		if err != nil {
			return err
		}
		cfg.Preset, mono = ready.Preset, ready.Mono
		port.FullScale = cfg.Rig.FullScale
	} else if mono == nil {
		var err error
		mono, err = prepare(cfg.Preset)
		if err != nil {
			return err
		}
	}
	port.Prepare = func(p config.Preset, hash string) (*dsp.Mono, error) {
		if p.ModelFile == "" {
			return prepare(p)
		}
		return prepareCapture(p, hash, true)
	}
	var old config.Preset
	var previous tui.Audition
	var previousAI *tui.AIProposal
	var failed error
	for ctx.Err() == nil {
		port.Next = nil
		port.ModelFile, port.CabFile = cfg.ModelFile, mono.SessionCabFile()
		port.PrepareCab = mono.WithCabIR
		port.RestartNAM = mono.RestartNAM
		port.Blocks = mono.SessionBlocks(cfg.ModelFile)
		err := runStream(ctx, cfg, in, w, true, nil, nil, mono, start, amp, click)
		if err != nil {
			if failed != nil {
				return errors.Join(failed, err)
			}
			if _, opening := err.(*ampOpenError); !opening || amp.previous == nil || ctx.Err() != nil {
				return err
			}
			failed = err
			cfg.Preset = old
			port.Audition, port.AI = previous, previousAI
			port.RestoreAmpEdits()
			if old.ModelFile == "" {
				mono, err = prepare(old)
				if err == nil && old.Rig != nil {
					err = mono.UpdateEffects(amp.previous.Settings())
				}
			} else {
				mono, err = amp.previous.RestartNAM()
			}
			if err != nil {
				return errors.Join(failed, err)
			}
			mono.SetGains(old.InputDB, old.OutputDB)
			mono.SetBypass(amp.previous.Bypassed())
			amp.previous = nil
			port.Notice = "Open failed · restored muted"
			continue
		}
		if port.Next == nil || ctx.Err() != nil {
			return nil
		}
		// runStream has joined the callback. Preserve the targets captured by
		// the panel, even if a gain ramp had not reached them yet.
		amp.previous, old = mono, cfg.Preset
		if port.Next.PreviousRig.Rig != nil {
			old = port.Next.PreviousRig
		}
		previousAI = port.Next.PreviousAI
		previous, port.Audition = port.Audition, port.Next.Audition
		old.InputDB, old.OutputDB = mono.GainTargets()
		old.GainMemory = port.Next.PreviousRig.GainMemory
		cfg.Preset, mono = port.Next.Preset, port.Next.Mono
		port.Notice, failed = port.Next.Notice, nil
	}
	return nil
}
