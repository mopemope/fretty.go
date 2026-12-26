package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/mopemope/fretty/internal/config"
	"github.com/mopemope/fretty/internal/dsp"
	"github.com/mopemope/fretty/internal/recording"
	"github.com/mopemope/fretty/internal/tuner"
)

type testRecorder struct{ event recording.Status }

func (r *testRecorder) Status() recording.Status { return r.event }

func (r *testRecorder) Start(...string) {
	r.event = recording.Status{Generation: r.event.Generation + 1, Preparing: true}
}

func (r *testRecorder) StartPair(...string) { r.Start(); r.event.Pair = true }
func (r *testRecorder) StartDI(...string)   { r.Start(); r.event.DI = true }
func (r *testRecorder) Stop() {
	if r.event.Busy() {
		r.event = recording.Status{Generation: r.event.Generation, Saving: true}
	}
}

func TestRecordingPairDetails(t *testing.T) {
	for _, tc := range []struct{ mix, di, notice string }{
		{"/mix.wav", "", "Mix saved DI failed"},
		{"", "/dry.wav", "DI saved Mix failed"},
		{"", "", "Mix+DI WAV error"},
	} {
		for _, play := range []bool{false, true} {
			p := ampPanel("")
			p.playView, p.recLostFocus = play, true
			p.take = recording.Status{Pair: true, Path: tc.mix, DIPath: tc.di, Err: errors.New("no space")}
			p.recorder = &testRecorder{event: p.take}
			p.held.Output = 1
			panelView(t, p, "Focus lost", tc.notice+"  ?", "POST: lower output", "CLIP")
			sendLibrary(&p, '?')
			panelView(t, p, tc.notice, tc.mix, tc.di, "no space", "CLIP POST")
		}
	}
	p := ampPanel("")
	p.take = recording.Status{Pair: true, Path: "/mix.wav", DIPath: "/dry.wav", Frames: recording.MaxDIFrames}
	p.recorder = &testRecorder{event: p.take}
	sendLibrary(&p, '?')
	panelView(t, p, "DI 30s max", "Mix saved /mix.wav", "DI saved /dry.wav")

	p.take = recording.Status{Pair: true, Path: "/録音/" + strings.Repeat("長い", 60) + ".wav", Err: errors.New("disk full")}
	p.recorder = &testRecorder{event: p.take}
	panelView(t, p, "Mix saved DI failed", "/録音/")
	showKeys(&p, tea.KeyPgDown)
	panelView(t, p, ".wav", "disk full")
}

func TestRecordingKeys(t *testing.T) {
	key := func(c rune) tea.Msg { return tea.KeyPressMsg{Code: c} }
	size := tea.WindowSizeMsg{Width: 38, Height: 10}
	repeat := tea.KeyPressMsg{Code: 'v', IsRepeat: true}
	for name, msg := range map[string]tea.Msg{
		"toggle": key('v'), "mute": key('m'), "quit": key('q'),
		"interrupt": tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl},
		"blur":      tea.BlurMsg{},
		"width":     tea.WindowSizeMsg{Width: 37, Height: 10},
		"height":    tea.WindowSizeMsg{Width: 38, Height: 9},
		"tuner":     key('t'), "editor": key('e'),
	} {
		t.Run(name, func(t *testing.T) {
			var m dsp.Mono
			p := newPanel(&m.Controls, "test", config.Preset{})
			p.latest = func() tuner.Reading { return tuner.Reading{} }
			rec := &testRecorder{}
			p.recorder = rec
			if name == "editor" {
				p.rig = &dsp.Rig{}
			}
			send := func(msg tea.Msg) { next, _ := p.Update(msg); p = next.(panel) }
			send(size)
			send(key('v'))
			send(key('u'))
			send(repeat)
			if rec.event.Generation != 0 {
				t.Fatal(rec.event)
			}
			send(key('k'))
			send(key('v'))
			if !p.take.Preparing || !p.clicking || p.muted {
				t.Fatal(p.take)
			}
			rec.event = recording.Status{Generation: 1, Active: true, Frames: 65*48000 + 3}
			send(meterTick{})
			send(repeat)
			send(key('r'))
			view := p.View().Content
			if !strings.Contains(view, "REC 01:05  v Stop") || strings.Count(view, "\n") != 9 {
				t.Fatal(view)
			}
			for _, line := range strings.Split(view, "\n") {
				if ansi.StringWidth(line) > 38 {
					t.Fatal(line)
				}
			}
			send(msg)
			if !rec.event.Saving {
				t.Fatal(rec.event)
			}
			rec.event = recording.Status{Generation: 1, Path: "/home/test/fretty/recordings/take.wav"}
			send(meterTick{})
			send(size)
			send(tea.FocusMsg{})
			send(key('u'))
			if name == "tuner" || name == "editor" {
				send(key('v'))
			}
			if rec.event.Generation != 1 || rec.event.Busy() {
				t.Fatal(rec.event)
			}
		})
	}
}

func TestRecordingDisplay(t *testing.T) {
	var m dsp.Mono
	p := newPanel(&m.Controls, "test", config.Preset{})
	p.width, p.height = 38, 10
	p.held.Input = 1
	r := &testRecorder{}
	p.recorder = r
	for text, event := range map[string]recording.Status{
		"Preparing": {Generation: 2, Preparing: true},
		"Saving":    {Generation: 2, Saving: true},
		"WAV error": {Generation: 2, Err: errors.New("full")},
		"10m max":   {Generation: 2, Frames: recording.MaxFrames, Path: "/very/long/path/to/the/directory/fretty/recordings/20261217T000000Z-123456789abc.wav"},
	} {
		r.event = event
		p.refreshRecording()
		r.event = recording.Status{Generation: 1, Active: true}
		p.refreshRecording()
		view := p.View().Content
		if !strings.Contains(view, text) || !strings.Contains(view, p.clipHint()) || strings.Count(view, "\n") != 9 {
			t.Fatal(view)
		}
		if event.Path != "" && (!strings.Contains(view, "123456789abc.wav") || strings.Contains(view, "/recordings")) {
			t.Fatal(view)
		}
		for _, line := range strings.Split(view, "\n") {
			if ansi.StringWidth(line) > 38 {
				t.Fatal(line)
			}
		}
	}
}

// The focus-lost prefix contains a multibyte separator. The truncated file
// name must still use the full width.
func TestRecordingSavedWidthAfterFocusLoss(t *testing.T) {
	var m dsp.Mono
	p := newPanel(&m.Controls, "test", config.Preset{})
	p.recorder = &testRecorder{}
	p.recLostFocus = true
	p.take = recording.Status{Generation: 2, Path: "/rec/20261217T000000Z-123456789abc-long-take-name.wav"}
	lines := p.recordingLines(38)
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "Focus lost · Saved ") || ansi.StringWidth(lines[0]) != 38 {
		t.Fatalf("%q width %d", lines, ansi.StringWidth(strings.Join(lines, "")))
	}
}

func TestRecordingSaveVisibleInRhythm(t *testing.T) {
	p := ampPanel("")
	p.width, p.height = 38, 10
	rec := &testRecorder{}
	p.recorder = rec
	p.held.Input = 1
	sendLibrary(&p, 'u')
	sendLibrary(&p, 'v')
	rec.event = recording.Status{Generation: 1, Active: true}
	applyPackMessage(&p, meterTick{})
	sendLibrary(&p, tea.KeyF10)
	sendLibrary(&p, 'v')
	panelView(t, p, "RHYTHM", "Saving recording")
	rec.event = recording.Status{Generation: 1, Path: "/home/test/fretty/recordings/take.wav"}
	applyPackMessage(&p, meterTick{})
	view := panelView(t, p, "RHYTHM", "Saved take.wav", "Esc Back", "q Quit")
	if strings.Count(view, "\n") != 9 {
		t.Fatal(view)
	}
}

func TestRecordingStageDialogs(t *testing.T) {
	for _, size := range [][2]int{{38, 10}, {80, 24}} {
		for _, keys := range [][]rune{{'6'}, {tea.KeyEnter, tea.KeyDelete}, {'o'}} {
			p := multiStagePanel(t)
			p.width, p.height = size[0], size[1]
			rec := &testRecorder{}
			p.recorder = rec
			sendLibrary(&p, 'u')
			sendLibrary(&p, 'v')
			if p.width == 80 {
				panelView(t, p, "e Edit stops REC")
			}
			for _, k := range keys {
				if cmd := sendLibrary(&p, k); cmd != nil {
					deliverAmp(t, &p, cmd)
				}
			}
			p.held.Output = 1
			panelView(t, p, "Preparing", "v Stop", "CLIP POST")
			rec.event = recording.Status{Generation: 1, Active: true, Frames: recording.Rate * 99}
			applyPackMessage(&p, meterTick{})
			view := panelView(t, p, "REC 01:39", "v Stop", "CLIP POST", "Live")
			if strings.Contains(view, "y Remove") || strings.Contains(view, "Enter Load") || strings.Contains(view, "Enter Type") {
				t.Fatal(view)
			}
			if keys[0] == tea.KeyEnter {
				sendLibrary(&p, 'y')
				if p.confirm != nil || !p.take.Active {
					t.Fatal("removal interrupted recording")
				}
			}
			if keys[0] == 'o' {
				sendLibrary(&p, '/')
				if strings.Contains(panelView(t, p, "REC", "m stops REC", "Esc Cancel", "Esc then v", "CLIP POST"), "v Stop") {
					t.Fatal("inactive stop key advertised in text prompt")
				}
				sendLibrary(&p, tea.KeyEsc)
			}
			sendLibrary(&p, 'v')
			panelView(t, p, "Saving", "CLIP POST")
			if !p.take.Saving || p.muted {
				t.Fatal("stop failed")
			}
			rec.event = recording.Status{Generation: 1, Err: errors.New("full")}
			applyPackMessage(&p, meterTick{})
			panelView(t, p, "WAV error", "CLIP POST")
		}
	}
}

func TestRecordingLastStageRemoval(t *testing.T) {
	p := dirtyAmp(t)
	p.recorder = &testRecorder{}
	for _, k := range []rune{'u', 'v', tea.KeyEnter, tea.KeyDelete, 'y'} {
		sendLibrary(&p, k)
	}
	panelView(t, p, "Stop REC first", "v Stop")
	if p.confirm != nil || !p.take.Preparing || p.muted {
		t.Fatal("discard prompt interrupted take")
	}
	sendLibrary(&p, 'v')
	sendLibrary(&p, 'y')
	panelView(t, p, "Wait for save")
	if p.confirm != nil || !p.take.Saving {
		t.Fatal("discard prompt during save")
	}
	p.recorder.(*testRecorder).event = recording.Status{Generation: 1, Path: "take.wav"}
	applyPackMessage(&p, meterTick{})
	panelView(t, p, "y Switch to dry", "Unsaved")
	sendLibrary(&p, 'y')
	if p.confirm == nil {
		t.Fatal("lost discard protection after save")
	}
}

func TestRecordingAlertsInTones(t *testing.T) {
	for _, size := range [][2]int{{38, 10}, {80, 24}} {
		p := ampPanel("")
		p.width, p.height = size[0], size[1]
		rec := &testRecorder{}
		p.recorder = rec
		p.amp.Disabled = "--diagnostics"
		sendLibrary(&p, 'u')
		sendLibrary(&p, 'v')
		p.held.Output = 1
		sendLibrary(&p, 'o')
		panelView(t, p, "Switching unavailable", "Preparing", "v Stop", "CLIP POST")
		rec.event = recording.Status{Generation: 1, Active: true, Frames: recording.Rate * 99}
		applyPackMessage(&p, meterTick{})
		panelView(t, p, "REC 01:39", "v Stop", "CLIP POST")
		sendLibrary(&p, 'v')
		panelView(t, p, "Saving", "CLIP POST")
		rec.event = recording.Status{Generation: 1, Err: errors.New("full")}
		applyPackMessage(&p, meterTick{})
		panelView(t, p, "WAV error", "CLIP POST")
		sendLibrary(&p, tea.KeyEsc)
		p.amp.Disabled = ""
		p.amp.Dir = stageAI(t)
		deliverAmp(t, &p, sendLibrary(&p, 'o'))
		sendLibrary(&p, 'a')
		panelView(t, p, "Selected NAM", "CLIP POST", "WAV error")
		sendLibrary(&p, tea.KeyEsc)
		for _, tab := range []string{"[AI]", "[Get NAM]", "[Edit Rig]", "[My Tones]"} {
			if cmd := sendLibrary(&p, tea.KeyTab); cmd != nil {
				deliverAmp(t, &p, cmd)
			}
			view := panelView(t, p, tab, "CLIP POST", "WAV error")
			if strings.Count(view, "CLIP POST") != 1 {
				t.Fatal(view)
			}
		}
	}
}

func TestLibraryRecordingResult(t *testing.T) {
	p, _ := testLibrary(t)
	rec := &testRecorder{}
	p.recorder = rec
	sendLibrary(&p, 'u')
	sendLibrary(&p, 'v')
	if !strings.Contains(strings.Join(p.libraryActions(), " "), "stops REC") {
		t.Fatal("missing Library stop warning")
	}
	sendLibrary(&p, 'i')
	panelView(t, p, "Library Muted", "Saving WAV")
	rec.event = recording.Status{Generation: 1, Path: "take.wav"}
	applyPackMessage(&p, meterTick{})
	panelView(t, p, "WAV saved")
	rec.event = recording.Status{Generation: 2, Err: errors.New("full")}
	applyPackMessage(&p, meterTick{})
	panelView(t, p, "WAV error")
}

func TestDIRecordingKeys(t *testing.T) {
	var m dsp.Mono
	p := newPanel(&m.Controls, "", config.Preset{})
	p.recorder = &testRecorder{}
	send := func(msg tea.Msg) { next, _ := p.Update(msg); p = next.(panel) }
	send(tea.WindowSizeMsg{Width: 38, Height: 10})
	key := tea.KeyPressMsg{Code: 'v', Mod: tea.ModShift}
	send(key)
	if p.take.Busy() {
		t.Fatal("started muted")
	}
	send(tea.KeyPressMsg{Code: 'u'})
	send(key)
	if !p.take.DI || !p.take.Preparing {
		t.Fatal(p.take)
	}
	send(tea.KeyPressMsg{Code: 'v'})
	if !p.take.Saving {
		t.Fatal(p.take)
	}
}

func TestLibraryKeyboardPair(t *testing.T) {
	p, _ := testLibrary(t)
	p.recorder = &testRecorder{}
	key := tea.KeyPressMsg{Code: 'v', Mod: tea.ModAlt}
	applyPackMessage(&p, key)
	if p.take.Busy() {
		t.Fatal("started muted")
	}
	sendLibrary(&p, 'u')
	applyPackMessage(&p, key)
	if !p.take.Pair || !p.take.Preparing {
		t.Fatal(p.take)
	}
	sendLibrary(&p, 'v')
	if !p.take.Saving {
		t.Fatal("pair did not stop")
	}
}

type rigRecorder struct {
	testRecorder
	dirs []string
}

func (r *rigRecorder) Start(dirs ...string) { r.dirs = dirs }

func TestLiveRecordingPreservesParentSteps(t *testing.T) {
	p, _ := testLibrary(t)
	rec := &rigRecorder{}
	p.recorder = rec
	p.browser.original.RigPath = "library/link/../amp.json"
	p.rig.Blocks[0].File = "models/link/../amp.nam"
	sendLibrary(&p, 'u')
	sendLibrary(&p, 'v')
	if !slices.Contains(rec.dirs, "library/link/../") || !slices.Contains(rec.dirs, "models/link/../") {
		t.Fatal(rec.dirs)
	}
}
