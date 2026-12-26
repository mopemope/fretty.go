package tui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/mopemope/fretty/internal/dsp"
)

var drumNames = [dsp.PatternCount]string{"Rock 8", "Rock 8 Heavy", "Rock 16", "Shuffle"}

type rhythmPanel struct {
	editDrums bool
	entryBPM  int
	digits    string
	tempoTaps
}

type tempoTaps struct {
	taps []time.Time
}

// Average the last four intervals. A long pause starts a fresh estimate.
func (r *tempoTaps) tap(now time.Time) int {
	if n := len(r.taps); n > 0 {
		gap := now.Sub(r.taps[n-1])
		// Allow 10% timing variation near the fastest beat. Dropping
		// a slightly early tap would halve the estimated tempo.
		if gap < (time.Minute/dsp.MaxBPM)*9/10 {
			return 0
		}
		// Allow the same margin for a late tap at the slowest tempo.
		if gap > (time.Minute/dsp.MinBPM)*11/10 {
			r.taps = nil
		}
		if len(r.taps) == 5 {
			r.taps = r.taps[1:]
		}
	}
	r.taps = append(r.taps, now)
	if len(r.taps) < 2 {
		return 0
	}
	elapsed := now.Sub(r.taps[0])
	bpm := int((time.Minute*time.Duration(len(r.taps)-1) + elapsed/2) / elapsed)
	return max(dsp.MinBPM, min(bpm, dsp.MaxBPM))
}

func (p *panel) syncRhythm() {
	p.controls.SetDelayTempo(p.click.BPM)
	p.clickHint = true
	if !p.clicking {
		p.controls.SetMetronome(0)
		return
	}
	p.controls.SetRhythmGains(p.click.GainDB, p.click.DrumGainDB)
	if p.drums {
		p.controls.SetDrums(p.click.BPM, p.click.Pattern, p.click.CountIn)
	} else {
		p.controls.SetClick(p.click.BPM, p.click.Meter)
	}
}

func (p panel) canOpenRhythm() bool {
	return p.latest != nil && p.page == 0 && !p.menuOpen && p.rigSlots == nil && p.canNavigate()
}

func (p *panel) rhythmKey(key string, repeat bool) {
	c := p.click
	switch key {
	case "k", "d":
		p.clickHint = true
		if repeat || p.muted {
			return
		}
		drums := key == "d"
		if drums && dsp.MeterBeats(c.Meter) != 4 {
			p.editNotice = "Drums need 4/4"
			if p.canOpenRhythm() {
				p.editNotice += " · F10 → b"
			}
			return
		}
		p.clicking = !p.clicking || p.drums != drums
		p.drums = drums
		if p.rhythm != nil {
			p.rhythm.editDrums = drums
		}
		p.resumeBeat = false
	case "D", "shift+d", "right", "left":
		if repeat {
			return
		}
		p.patternHint = true
		delta := dsp.DrumPattern(1)
		if key == "left" {
			delta = dsp.PatternCount - 1
		}
		c.Pattern = (c.Pattern + delta) % dsp.PatternCount
	case ",", ".":
		drums := p.drums
		if p.rhythm != nil {
			drums = p.rhythm.editDrums
		}
		gain := &c.GainDB
		if drums {
			gain = &c.DrumGainDB
		}
		if key == "," {
			*gain = max(dsp.MinGainDB, *gain-1)
		} else {
			*gain = min(dsp.MaxGainDB, *gain+1)
		}
	case "[", "down":
		c.BPM = max(dsp.MinBPM, c.BPM-1)
	case "]", "up":
		c.BPM = min(dsp.MaxBPM, c.BPM+1)
	case "{", "shift+[":
		c.BPM = max(dsp.MinBPM, c.BPM-10)
	case "}", "shift+]":
		c.BPM = min(dsp.MaxBPM, c.BPM+10)
	default:
		return
	}
	p.syncRhythm()
}

func (p *panel) rhythmPanelKey(msg tea.KeyPressMsg) {
	r, key := p.rhythm, shortcut(msg)
	switch key {
	case "esc", "f10":
		if !msg.IsRepeat {
			if key == "esc" && r.digits != "" {
				r.digits = ""
				return
			}
			p.rhythm = nil
			p.clickHint = true
		}
	case "m":
		p.muteFor("Manual")
		r.digits = ""
	case "u":
		if !msg.IsRepeat && r.digits == "" {
			p.mute(false)
		}
	case "v":
		if !msg.IsRepeat && (p.take.Active || p.take.Preparing) {
			p.stopRecording()
		}
	case "tab", "shift+tab":
		if !msg.IsRepeat && r.digits == "" {
			r.editDrums = !r.editDrums
		}
	case "b":
		if !msg.IsRepeat && r.digits == "" {
			r.taps = nil
			p.click.Meter = dsp.NextMeter(p.click.Meter)
			if p.drums {
				p.clicking, p.drums, p.resumeBeat = false, false, false
			}
			r.editDrums = false
			p.editNotice = ""
			p.syncRhythm()
		}
	case "c":
		if !msg.IsRepeat {
			p.click.CountIn = !p.click.CountIn
		}
	case "h", "x", "r":
		if msg.IsRepeat || r.digits != "" {
			return
		}
		r.taps = nil
		switch key {
		case "h":
			p.click.BPM = max(dsp.MinBPM, (p.click.BPM+1)/2)
		case "x":
			p.click.BPM = min(dsp.MaxBPM, p.click.BPM*2)
		case "r":
			p.click.BPM = r.entryBPM
		}
		p.syncRhythm()
	case "backspace":
		if len(r.digits) > 0 {
			r.digits = r.digits[:len(r.digits)-1]
		}
	case "enter":
		if bpm, _ := strconv.Atoi(r.digits); bpm >= dsp.MinBPM && bpm <= dsp.MaxBPM {
			p.click.BPM = bpm
			r.digits = ""
			p.syncRhythm()
		}
	case "space", " ":
		if !msg.IsRepeat {
			r.digits = ""
			if bpm := r.tap(time.Now()); bpm != 0 {
				p.click.BPM = bpm
				p.syncRhythm()
			}
		}
	default:
		if len(key) == 1 && key[0] >= '0' && key[0] <= '9' {
			if !msg.IsRepeat && len(r.digits) < 3 {
				r.digits += key
				r.taps = nil
			}
			return
		}
		if r.digits != "" && key != "d" && key != "k" {
			return
		}
		r.taps = nil
		p.rhythmKey(key, msg.IsRepeat)
	}
}

func (p panel) pulse() string {
	dots := []rune(strings.Repeat("○", dsp.MeterBeats(p.click.Meter)))
	if beat := p.controls.ClickBeat(); beat > 0 && beat <= len(dots) {
		dots[beat-1] = '●'
	}
	return string(dots)
}

func (p panel) rhythmLines(w int, state string) []string {
	r, c := p.rhythm, p.click
	transport := "k Click    d Drums"
	if p.clicking {
		if p.drums {
			transport = "k Click    d Stop drums"
		} else {
			transport = "k Stop click    d Drums"
		}
	}
	if dsp.MeterBeats(c.Meter) != 4 {
		transport = "k Click · Drums require 4/4"
	}
	count := "OFF"
	if c.CountIn {
		count = "1 bar"
	}
	if p.controls.CountingIn() {
		count = "COUNT"
	}
	tempo := fmt.Sprintf("%d BPM %s   c Count-in %s", c.BPM, p.pulse(), count)
	click := fmt.Sprintf("Click %+ddB", c.GainDB)
	drums := fmt.Sprintf("Drums %+ddB", c.DrumGainDB)
	if r.editDrums {
		drums = "[" + drums + "]"
	} else {
		click = "[" + click + "]"
	}
	edit := "Type BPM + Enter   Space Tap"
	if r.digits != "" {
		edit = "BPM " + r.digits + "_  Enter Set  Esc Cancel"
		if n, _ := strconv.Atoi(r.digits); n < dsp.MinBPM || n > dsp.MaxBPM {
			edit = "BPM " + r.digits + "_  40–240 only  Esc Cancel"
		}
	} else if len(r.taps) > 0 {
		edit = "Space Tap again   Type BPM + Enter"
	}
	meter := c.Meter
	if meter == "" {
		meter = "4/4"
	}
	if dsp.MeterBeats(meter) != 4 {
		tempo = fmt.Sprintf("%d BPM %s · Drums 4/4 only", c.BPM, p.pulse())
	}
	lines := []string{accent.Render("RHYTHM") + "   " + state + "  b " + meter, strong.Render(tempo)}
	if r.digits != "" {
		lines = append(lines, drumNames[c.Pattern], edit, "Backspace Erase   Space Tap", click+"  "+drums, transport)
	} else {
		if p.height >= 16 {
			lines = append(lines, section("PATTERN   ← →", w))
			descriptions := []string{"Straight eighths", "Extra kicks", "Sixteenth hats", "Swing eighths"}
			for i, name := range drumNames {
				row := fmt.Sprintf("%-14s %s", name, descriptions[i])
				if dsp.DrumPattern(i) == c.Pattern {
					row = accent.Render("› " + row)
				} else {
					row = "  " + row
				}
				lines = append(lines, row)
			}
			label := fmt.Sprintf("CONTROLS   h Half  x Double  r Restore %d", r.entryBPM)
			if w < 48 {
				label = fmt.Sprintf("CONTROLS  h ½  x 2×  r %d", r.entryBPM)
			}
			lines = append(lines, section(label, w))
		} else {
			lines = append(lines, "← → Pattern   "+accent.Render(drumNames[c.Pattern]))
		}
		lines = append(lines,
			"↑ ↓ BPM ±1   { } ±10   , . Volume",
			edit,
			"Tab  "+click+"  "+drums,
			transport,
		)
	}
	lines = p.appendWarning(lines)
	lines = append(lines, p.recordingLines(w)...)
	if r.digits != "" {
		return append(lines, "m Mute   F10 Back   q Quit")
	}
	return append(lines, p.muteKey()+"   Esc Back   q Quit")
}

func (p panel) clickLines(w int) []string {
	c := p.click
	status := fmt.Sprintf("k Click/d Drums OFF %d BPM", c.BPM)
	switch {
	case p.muted:
		status = fmt.Sprintf("u → k Click/d Drums %d BPM", c.BPM)
	case p.clicking:
		label := "k Click ON"
		if p.drums {
			label = "d " + drumNames[c.Pattern]
		}
		if p.controls.CountingIn() {
			label = "d Count-in"
		}
		status = fmt.Sprintf("%s %d BPM %s", label, c.BPM, p.pulse())
	}
	if p.resumeBeat && !p.clicking && !p.patternHint {
		key := "k Click"
		if p.drums {
			key = "d Drums"
		}
		if p.muted {
			key = "u → " + key
		}
		status = fmt.Sprintf("%s resume %d BPM", key, c.BPM)
	}
	if dsp.MeterBeats(c.Meter) != 4 {
		status = fmt.Sprintf("%s %d BPM k Click", c.Meter, c.BPM)
		if p.clicking {
			status += " " + p.pulse()
		}
	}
	target, gain := "k", c.GainDB
	if p.drums {
		target, gain = "d", c.DrumGainDB
	}
	if p.clicking {
		target = ""
	}
	status += fmt.Sprintf(" %s%+ddB", target, gain)
	tempo := "[] BPM"
	if p.stageMix.chain {
		tempo = ""
	}
	hints := strings.TrimSpace(tempo + "  ,. Vol")
	if p.page == 0 {
		if p.patternHint && (!p.clicking || !p.drums) {
			hints = "Shift+D " + drumNames[c.Pattern]
		} else {
			hints += "  Shift+D Next"
		}
		if p.canOpenRhythm() {
			hints += "  F10 Rhythm"
		}
	}
	if dsp.MeterBeats(c.Meter) != 4 {
		hints = "Drums 4/4 only"
		if p.canOpenRhythm() {
			hints = "F10 b Meter · " + hints
		}
	}
	if ansi.StringWidth(hints) > w {
		hints = strings.ReplaceAll(hints, "  ", " ")
	}
	if ansi.StringWidth(hints) > w {
		hints = strings.Replace(hints, "Shift+D", "D", 1)
	}
	if ansi.StringWidth(status+" "+hints) <= w {
		return []string{status + " " + hints}
	}
	return []string{status, hints}
}
