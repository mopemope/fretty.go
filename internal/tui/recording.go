package tui

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/mopemope/fretty/internal/assetpath"
	"github.com/mopemope/fretty/internal/recording"
)

type Recorder interface {
	Start(extraDirs ...string)
	StartDI(extraDirs ...string)
	StartPair(extraDirs ...string)
	Stop()
	Status() recording.Status
}

func (p *panel) refreshRecording() {
	if p.recorder != nil {
		if event := p.recorder.Status(); event.Generation >= p.take.Generation {
			// Repeated status polls must not extend the success message.
			if event.Path == "" || event.Err != nil || event.Busy() {
				p.tunerSavedUntil = time.Time{}
			} else if event.Generation != p.take.Generation || event.Path != p.take.Path || p.take.Busy() {
				p.tunerSavedUntil = p.tunerNow().Add(3 * time.Second)
			}
			p.take = event
		}
	}
}

func (p *panel) stopRecording() {
	if p.recorder != nil {
		p.recorder.Stop()
		p.refreshRecording()
	}
}

func (p panel) canRecord() bool {
	return p.recorder != nil && p.page == 0 && p.demoTick == nil && (p.browser == nil || !p.browser.session.Offline && p.browser.inactive())
}

func (p *panel) toggleTake(di, pair bool) {
	if !p.canRecord() || p.muted {
		return
	}
	if p.take.Busy() {
		p.stopRecording()
		return
	}
	p.recLostFocus = false
	// A live Rig change can introduce assets outside the stream's initial roots.
	var dirs []string
	if p.browser != nil && p.rig != nil {
		dirs = append(dirs, p.browser.session.Dir)
		if path := p.browser.original.RigPath; path != "" {
			dirs = append(dirs, assetpath.Parent(path))
		}
		for _, block := range p.rig.Blocks {
			if block.File != "" {
				dirs = append(dirs, assetpath.Parent(block.File))
			}
		}
	}
	if pair {
		p.recorder.StartPair(dirs...)
	} else if di {
		p.recorder.StartDI(dirs...)
	} else {
		p.recorder.Start(dirs...)
	}
	p.refreshRecording()
}

func (p panel) recordingLines(w int) []string {
	s := p.take
	if p.recorder == nil {
		return nil
	}
	stop := "  v Stop"
	if p.inputNotice != "" || p.helpSearch != nil || p.pendingInput != nil || p.chooser != nil && p.chooser.editing != "" {
		stop = ""
	}
	reason := ""
	if p.recLostFocus {
		reason = "Focus lost · "
	} else if (s.DI || s.Pair) && s.Frames == recording.MaxDIFrames {
		reason = "DI 30s max "
	} else if s.Frames == recording.MaxFrames {
		reason = "10m max "
	}
	kind := ""
	if s.Pair {
		kind = "Mix+DI "
	} else if s.DI {
		kind = "DI "
	}
	if stop != "" && (s.Active || s.Preparing) {
		if w >= 48 {
			stop += "  m Mute stops REC"
		} else if s.Active && !s.DI {
			stop += "  m stops REC"
		}
	}
	switch {
	case s.Preparing:
		return []string{"Preparing " + kind + "recording" + stop}
	case s.Active:
		seconds := s.Frames / recording.Rate
		return []string{fmt.Sprintf("● REC %s%02d:%02d", kind, seconds/60, seconds%60) + stop}
	case s.Saving:
		return []string{reason + "Saving recording…"}
	case s.Pair && s.Err != nil:
		return []string{reason + p.recordingFailure()}
	case s.Err != nil:
		return []string{ansi.Truncate(fmt.Sprintf("%sWAV error %q", reason, s.Err.Error()), w, "…")}
	case s.Path != "":
		if s.Pair && p.help {
			return []string{reason + "Mix+DI saved"}
		}
		file := cleanLabel(filepath.Base(s.Path))
		if !p.help && !p.menuOpen && !p.tuning() && (p.page == 0 || p.browser != nil && p.browser.session.Return != nil) {
			prefix := reason + "Saved "
			if s.Pair {
				prefix = reason + "Mix+DI saved "
			}
			return []string{prefix + ansi.TruncateLeft(file, max(0, ansi.StringWidth(file)+ansi.StringWidth(prefix)-w+1), "…")}
		}
		file = ansi.Truncate(file, w, "…")
		dir := cleanLabel(filepath.Dir(s.Path))
		if ansi.StringWidth(dir) > w {
			dir = ansi.TruncateLeft(dir, ansi.StringWidth(dir)-w+1, "…")
		}
		return []string{reason + "Saved", file, dir}
	}
	return nil
}

// Reserve warnings before sizing a chooser list. A saved path remains
// available on Amp without reducing the number of visible choices.
func (p panel) chooserAlerts(w int) []string {
	var lines []string
	if p.take.Busy() || p.take.Err != nil {
		lines = p.recordingLines(w)
	}
	return p.appendWarning(lines)
}

func (p panel) blockedHint() string {
	if p.take.Saving {
		return "Wait for save  Esc Back"
	}
	return "Stop REC first  Esc Back"
}

// For paired takes the writer publishes each file independently. Keep the
// outcome visible even when a long path or error would fill the whole row.
func (p panel) recordingFailure() string {
	s := p.take
	switch {
	case !s.Pair:
		return "WAV error"
	case s.Path != "":
		return "Mix saved DI failed"
	case s.DIPath != "":
		return "DI saved Mix failed"
	default:
		return "Mix+DI WAV error"
	}
}

// Keep recording status in the title so the tuner controls never move.
func (p panel) tunerRecordingNotice() string {
	s := p.take
	switch {
	case s.Saving:
		return "Saving WAV"
	case s.Err != nil:
		return p.recordingFailure()
	case s.Path != "" && p.tunerNow().Before(p.tunerSavedUntil):
		return "Saved WAV"
	}
	return ""
}

// Long paths and errors belong in the scrollable body, not the fixed header.
func (p panel) recordingDetails() []string {
	s := p.take
	if s.Busy() {
		return p.recordingLines(p.contentWidth())
	}
	var lines []string
	if s.Path != "" {
		kind := "Saved "
		if s.Pair {
			kind = "Mix saved "
		}
		lines = append(lines, kind+cleanLabel(s.Path))
	}
	if s.DIPath != "" {
		lines = append(lines, "DI saved "+cleanLabel(s.DIPath))
	}
	if s.Err != nil {
		lines = append(lines, "WAV error "+cleanLabel(s.Err.Error()))
	}
	return lines
}
