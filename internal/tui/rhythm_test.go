package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/mopemope/fretty/internal/dsp"
	"github.com/mopemope/fretty/internal/tuner"
)

func TestRhythmControls(t *testing.T) {
	p := ampPanel("")
	key := func(k rune) { sendLibrary(&p, k) }
	key(tea.KeyF10)
	panelView(t, p, "RHYTHM", "Rock 8", "Space Tap", "u Unmute", "m Mute", "Esc Back")
	key(tea.KeyLeft)
	key('c')
	key('d')
	if !p.muted || p.clicking {
		t.Fatal("started muted")
	}
	panelView(t, p, "Shuffle", "1 bar")
	for _, k := range "250" {
		key(k)
	}
	key(tea.KeyEnter)
	panelView(t, p, "40–240 only")
	key(tea.KeyBackspace)
	key(tea.KeyBackspace)
	key('0')
	key('0')
	key(tea.KeyEnter)
	panelView(t, p, "200 BPM")
	key('u')
	key('d')
	key(tea.KeyRight)
	key(tea.KeyEsc)
	panelView(t, p, "d Rock 8 200 BPM", "F10 Rhythm", "D Next")
	key('D')
	key('{')
	panelView(t, p, "Rock 8 Heavy 190 BPM")
	key('}')
	key('D')
	panelView(t, p, "Rock 16 200 BPM")
	key(tea.KeyF10)
	key('1')
	key('m')
	if !p.muted || p.clicking || p.click.Pattern != dsp.Rock16 || p.click.BPM != 200 {
		t.Fatal(p.click)
	}
	key(tea.KeyEsc)
	if p.quitting || p.rhythm != nil {
		t.Fatal("escape")
	}
	key(tea.KeyF10)
	applyPackMessage(&p, tea.BlurMsg{})
	if p.rhythm != nil || !p.muted {
		t.Fatal("blur")
	}
}

func TestTempoTaps(t *testing.T) {
	var r rhythmPanel
	start := time.Now()
	for _, v := range []struct{ ms, bpm int }{{0, 0}, {50, 0}, {500, 120}, {1000, 120}, {3000, 0}, {3750, 80}} {
		if got := r.tap(start.Add(time.Duration(v.ms) * time.Millisecond)); got != v.bpm {
			t.Fatal(v, got)
		}
	}
}

func TestRhythmView(t *testing.T) {
	p := ampPanel("")
	key := func(k rune) { sendLibrary(&p, k) }
	key('D')
	panelView(t, p, "D Rock 8 Heavy", "F10 Rhythm")
	key(tea.KeyF10)
	key(' ')
	panelView(t, p, "Tap again")
	key('1')
	key('0')
	key(tea.KeyEsc)
	if p.input != 0 || p.output != 0 || p.rhythm == nil {
		t.Fatal("entry escaped into gains")
	}
	for _, size := range [][2]int{{38, 10}, {38, 16}, {80, 24}} {
		p.width, p.height = size[0], size[1]
		p.held.Input = 1
		view := panelView(t, p, "RHYTHM", "Rock 8 Heavy", "PRE", "m Mute", "Esc Back", "q Quit")
		if p.height >= 16 {
			panelView(t, p, "Rock 16", "Shuffle", "Extra kicks")
		}
		t.Log("\n" + view)
	}
	key(tea.KeyF10)
	key('u')
	key('d')
	panelView(t, p, "Rock 8 Heavy", "D Next", "F10 Rhythm")
	key(tea.KeyF10)
	key('q')
	if !p.quitting || !p.controls.Muted() {
		t.Fatal("quit")
	}
}

func TestTapNearMaximumTempo(t *testing.T) {
	var r rhythmPanel
	start := time.Now()
	r.tap(start)
	// A 240 BPM performance can alternate slightly early and late taps.
	for _, ms := range []int{249, 500, 749, 1000} {
		if got := r.tap(start.Add(time.Duration(ms) * time.Millisecond)); got != 240 {
			t.Fatalf("tap at %d ms gave %d BPM", ms, got)
		}
	}
}

func TestIndependentRhythmVolumes(t *testing.T) {
	p := ampPanel("")
	p.click.GainDB, p.click.DrumGainDB = -18, -18
	key := func(k rune) { sendLibrary(&p, k) }
	key(tea.KeyF10)
	key(tea.KeyTab)
	key('.')
	panelView(t, p, "Click -18dB", "[Drums -17dB]")
	if p.clicking || !p.muted {
		t.Fatal("volume started playback")
	}
	key('u')
	key('k')
	key(',')
	key(tea.KeyTab)
	key('.')
	if !p.clicking || p.drums {
		t.Fatal("editing drums switched playback")
	}
	panelView(t, p, "[Drums -16dB]", "Click -19dB")
	key(tea.KeyEsc)
	key(',')
	key('d')
	key('.')
	panelView(t, p, "d Rock 8", "-15dB")
	key(tea.KeyF10)
	panelView(t, p, "Click -20dB", "[Drums -15dB]")
}

func TestTapNearMinimumTempo(t *testing.T) {
	var r rhythmPanel
	start := time.Now()
	r.tap(start)
	// Alternating 1530 and 1470 ms gaps average exactly 40 BPM.
	for _, ms := range []int{1530, 3000, 4530, 6000} {
		if got := r.tap(start.Add(time.Duration(ms) * time.Millisecond)); got != 40 {
			t.Fatalf("tap at %d ms: got %d BPM", ms, got)
		}
	}
	if got := r.tap(start.Add(8 * time.Second)); got != 0 {
		t.Fatal("pause did not clear taps", got)
	}
	if got := r.tap(start.Add(8500 * time.Millisecond)); got != 120 {
		t.Fatal("previous taps affected new tempo", got)
	}
}

func TestRhythmPracticeTempo(t *testing.T) {
	p := ampPanel("")
	p.height = 16
	p.click.BPM = 121
	key := func(k rune) { sendLibrary(&p, k) }
	key(tea.KeyF10)
	panelView(t, p, "CONTROLS", "h ½", "x 2×", "r 121")
	p.width = 80
	panelView(t, p, "h Half", "x Double", "r Restore 121")
	key(' ')
	key('h')
	if len(p.rhythm.taps) != 0 || p.click.BPM != 61 || !p.muted || p.clicking {
		t.Fatal(p.click)
	}
	key('h')
	if p.click.BPM != dsp.MinBPM {
		t.Fatal(p.click)
	}
	key('r')
	key('x')
	if p.click.BPM != dsp.MaxBPM {
		t.Fatal(p.click)
	}
	key('1')
	key('r')
	if p.click.BPM != dsp.MaxBPM || p.rhythm.digits != "1" {
		t.Fatal(p.click)
	}
	key(tea.KeyEsc)
	key('r')
	key('u')
	key('d')
	key('h')
	p.rhythmPanelKey(tea.KeyPressMsg{Code: 'h', Text: "h", IsRepeat: true})
	if p.click.BPM != 61 || !p.drums || !p.clicking || p.muted {
		t.Fatal(p.click)
	}
	key(tea.KeyEsc)
	key(tea.KeyF10)
	key('x')
	if p.click.BPM != 122 {
		t.Fatal(p.click)
	}
	key('r')
	if p.click.BPM != 61 {
		t.Fatal(p.click)
	}
}

func TestRhythmMeterHintsInEditor(t *testing.T) {
	for _, edit := range []rune{'e', tea.KeyF5} {
		p, _ := testLibrary(t)
		p.latest = func() tuner.Reading { return tuner.Reading{} }
		p.width, p.height = 90, 28
		showKeys(&p, tea.KeyF10, 'b', tea.KeyEsc, edit, 'u', 'd')
		view := panelView(t, p, "Drums need 4/4", "Drums 4/4 only")
		if strings.Contains(view, "F10") || p.page == 0 {
			t.Fatal("editor advertised unavailable Rhythm controls", view)
		}
		showKeys(&p, tea.KeyEsc, 'd')
		panelView(t, p, "F10 b Meter")
	}
}

func TestRhythmMeter(t *testing.T) {
	p := ampPanel("")
	for _, k := range []rune{tea.KeyF10, 'u', 'd', 'b', 'd'} {
		sendLibrary(&p, k)
	}
	if p.drums || p.clicking || p.click.Meter != "3/4" {
		t.Fatal(p.click)
	}
	sendLibrary(&p, 'k')
	sendLibrary(&p, 'b')
	if !p.clicking || p.click.Meter != "6/8" {
		t.Fatal(p.click)
	}
	panelView(t, p, "6/8", "○○○○○○", "Drums 4/4 only")
	sendLibrary(&p, 'b')
	sendLibrary(&p, 'd')
	if !p.drums || !p.clicking {
		t.Fatal("drums unavailable in 4/4")
	}
}

func TestPlaySixEighths(t *testing.T) {
	p := ampPanel("")
	p.width, p.height = 100, 32
	var m dsp.Mono
	p.controls = &m.Controls
	showKeys(&p, tea.KeyF10, 'b', 'b', 'u', 'k', tea.KeyEsc, tea.KeyF12)
	x := make([]float32, 60001)
	m.Process(x, x)
	panelView(t, p, "PLAY", "6/8", "BAR 001", "·5·", "[●●●]", "○○○○○●")
}
