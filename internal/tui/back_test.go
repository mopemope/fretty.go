package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/mopemope/fretty/internal/library"
	"github.com/mopemope/fretty/internal/tuner"
)

func TestEscapeOneLevel(t *testing.T) {
	for page := 0; page <= 4; page++ {
		p, _ := testLibrary(t)
		p.width = 80
		p.latest = func() tuner.Reading { return tuner.Reading{} }
		sendLibrary(&p, 'u')
		for i := 0; i < page; i++ {
			sendLibrary(&p, 'e')
		}
		sendLibrary(&p, tea.KeyDown)
		sendLibrary(&p, tea.KeyLeft)
		before, field, output := p.controls.Settings(), p.field, p.outputSelected
		sendLibrary(&p, 't')
		repeat := func() { m, _ := p.Update(tea.KeyPressMsg{Code: tea.KeyEsc, IsRepeat: true}); p = m.(panel) }
		repeat()
		panelView(t, p, "Esc Back")
		if !p.tuning() {
			t.Fatal("repeat closed tuner")
		}
		sendLibrary(&p, '?')
		sendLibrary(&p, tea.KeyEsc)
		repeat()
		if !p.tuning() || p.help {
			t.Fatal("leaked through help")
		}
		sendLibrary(&p, tea.KeyEsc)
		repeat()
		if p.quitting || p.page != page || p.field != field || p.outputSelected != output || p.generation != 2 || p.controls.Generation() != 2 || p.controls.Muted() || p.controls.Settings() != before {
			t.Fatal(p.View().Content)
		}
		if page != 0 {
			panelView(t, p, "Esc Back", "e Next")
			if sendLibrary(&p, tea.KeyEsc) != nil {
				t.Fatal("unexpected command")
			}
			repeat()
			if p.page != 0 || p.quitting || p.controls.Muted() || p.controls.Settings() != before {
				t.Fatal(p.View().Content)
			}
		}
		sendLibrary(&p, tea.KeyEsc)
		if p.quitting || p.controls.Muted() {
			t.Fatal("Esc left Amp")
		}
		sendLibrary(&p, 'q')
		if p.confirm != nil {
			sendLibrary(&p, 'd')
		}
		if !p.quitting || !p.controls.Muted() {
			t.Fatal("amp quit")
		}
	}
}

func TestEscapeSafety(t *testing.T) {
	for _, enter := range []string{"e", "et"} {
		for _, msg := range []tea.Msg{tea.KeyPressMsg{Code: 'q'}, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}, tea.BlurMsg{}, tea.WindowSizeMsg{Width: 37, Height: 10}} {
			p, _ := testLibrary(t)
			p.latest = func() tuner.Reading { return tuner.Reading{} }
			for _, c := range "u" + enter {
				sendLibrary(&p, c)
			}
			m, _ := p.Update(msg)
			p = m.(panel)
			if !p.controls.Muted() {
				t.Fatal(msg)
			}
			if !p.quitting && (p.blurred || p.small()) {
				sendLibrary(&p, tea.KeyEsc)
			}
			if !p.quitting {
				t.Fatal(msg)
			}
		}
	}
}

func TestEscapeLibraryPriority(t *testing.T) {
	p, s := testLibrary(t)
	for _, c := range "ei/q" {
		sendLibrary(&p, c)
	}
	if p.browser.text != "q" || p.quitting {
		t.Fatal("search")
	}
	sendLibrary(&p, tea.KeyEsc)
	if !p.browser.visible || p.browser.prompt != "" || p.page != 1 {
		t.Fatal("cancel search")
	}
	sendLibrary(&p, 'd')
	sendLibrary(&p, tea.KeyEsc)
	sendLibrary(&p, tea.KeyEsc)
	if !p.browser.unsaved() || !p.browser.visible || p.browser.exitAction != "" || p.page != 1 {
		t.Fatal("discard")
	}
	sendLibrary(&p, tea.KeyEsc)
	sendLibrary(&p, 'y')
	s.Return = &library.Ready{}
	sendLibrary(&p, tea.KeyEsc)
	if !p.quitting || s.Return == nil || p.page != 1 {
		t.Fatal("preview")
	}
}

func TestEscapeAfterFocusRecovery(t *testing.T) {
	for _, loss := range []tea.Msg{tea.BlurMsg{}, tea.WindowSizeMsg{Width: 38, Height: 9}} {
		p, _ := testLibrary(t)
		p.browser = nil
		p.latest = func() tuner.Reading { return tuner.Reading{} }
		rec := &testRecorder{}
		p.recorder = rec
		for _, c := range "uvet" {
			sendLibrary(&p, c)
		}
		for _, event := range []tea.Msg{loss, tea.FocusMsg{}, tea.WindowSizeMsg{Width: 38, Height: 10}} {
			m, _ := p.Update(event)
			p = m.(panel)
		}
		sendLibrary(&p, tea.KeyEsc)
		if p.quitting || p.tuning() || p.page != 1 || !p.controls.Muted() || !rec.event.Saving || rec.event.Generation != 1 {
			t.Fatal(p.View().Content)
		}
	}
}

func TestPreviewEditorGainHint(t *testing.T) {
	p, s := testLibrary(t)
	showKeys(&p, 'i', 'd')
	applyPackMessage(&p, sendLibrary(&p, 'v')())
	if s.Next == nil || s.Return == nil {
		t.Fatal("no preview")
	}
	p = sessionPanel(s.Next, s)
	s.Next = nil
	p.width, p.height = 100, 32
	showKeys(&p, 'e', 'a')
	panelView(t, p, "Gain A/B on Amp", "y Keep / n Revert")
	if strings.Contains(p.View().Content, "Esc Back") {
		t.Fatal("advertised Back during preview")
	}
	sendLibrary(&p, 'y')
	if s.Return != nil || strings.Contains(p.View().Content, "Revert") {
		t.Fatal("stale preview controls after Keep")
	}
	sendLibrary(&p, tea.KeyEsc)
	if p.quitting || p.page != 0 {
		t.Fatal("Esc did not return to Amp after Keep")
	}
}

func TestPlayPreviewFooter(t *testing.T) {
	p, s := testLibrary(t)
	showKeys(&p, tea.KeyF12, 'i', 'd')
	applyPackMessage(&p, sendLibrary(&p, 'v')())
	if s.Next == nil || s.Return == nil || !s.PlayView {
		t.Fatal("no Play preview")
	}
	p = sessionPanel(s.Next, s)
	s.Next = nil
	for _, w := range []int{38, 100} {
		p.width = w
		if strings.Contains(p.View().Content, "Esc Back") {
			t.Fatal(p.View().Content)
		}
	}
	sendLibrary(&p, 'y')
	panelView(t, p, "Esc Back")
}
