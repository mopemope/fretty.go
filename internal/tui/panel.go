// Package tui provides the keyboard controls for a single amp session.
package tui

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/mopemope/fretty/internal/config"
	"github.com/mopemope/fretty/internal/dsp"
	"github.com/mopemope/fretty/internal/library"
	"github.com/mopemope/fretty/internal/practice"
	"github.com/mopemope/fretty/internal/recording"
	"github.com/mopemope/fretty/internal/tuner"
)

type panel struct {
	markGap   func()
	practice  *practicePanel
	gateLearn *dsp.GateLearn
	knobCache *knobCache
	rackCache *rackCache
	setTuning func(bool)
	scanCtx   context.Context
	amp       *AmpPort
	chooser   *chooser
	confirm   *editPrompt
	tone      *toneCompare
	rhythm    *rhythmPanel

	delayTaps   tempoTaps
	reductionDB float64
	fxPeaks     dsp.FXReading
	fxMenu      *fxPresetMenu
	pairs       fxPairs
	fxView      fxView
	fxFields    [len(fxNames)]int
	fxPresetState

	number            *numberEntry
	settings          *settingsPanel
	recentCommands    [5]string
	palette           *commandPalette
	display           displayOptions
	nextRig           string
	midiUnavailable   bool
	peaksClearedUntil time.Time
	tunerSavedUntil   time.Time

	menuOpen   bool
	menuIndex  int
	help       bool
	helpTop    int
	helpSearch *helpFilter
	recorder   Recorder
	take       recording.Status
	browser    *browser
	rigSlots   *rigSlotMenu
	show       *showMenu
	comparison *Comparison
	editor
	tunerDisplay

	playView                 bool
	slotLabels               [library.RigSlotCount]string
	outputPedal              outputPedal
	ccDown                   [128]bool
	ccAccepted               [128]bool
	resetUntil               time.Time
	resetTarget              string
	resetFrom                int
	recLostFocus             bool
	resumeBeat               bool
	pendingInput             *tea.KeyPressMsg
	inputNotice              string
	click                    *library.ClickSettings
	clicking, clickHint      bool
	patternHint              bool
	drums                    bool
	otherInput, otherOutput  int
	memoryB                  bool
	latest                   func() tuner.Reading
	generation               uint64
	tunerNow                 func() time.Time
	tunerA4                  int
	silentTuner              bool
	compactTuner             bool
	tunerNotice              string
	tunerNoticeUntil         time.Time
	controls                 *dsp.Controls
	demoTick                 func()
	demoIndex                int
	demoNAM                  bool
	demoPedals               []string
	demoNoAmp                bool
	demoPre                  int // Number of pedals before the amp, also its block index.
	demoStages               [8]dsp.BlockEdit
	stageMix                 stageMixFocus
	demoCab                  string
	demoKnobs                knobSettings
	demoFX                   dsp.FX
	demoSaved                []demoSnapshot
	demoSource               string
	baseline                 *ampBaseline
	edits                    ampHistory
	chainChanged             bool
	rigSource                config.Preset
	saveNotice, muteReason   string
	errorNotice              string
	expiringNotice           string
	noticeDeadline           time.Time
	gapDeadline              time.Time
	tones                    *toneHistory
	pendingAI                string
	aiTicks                  int
	knob, gainIndex          int
	hasEffects               bool
	name                     string
	current, held            dsp.Peaks
	heldOutputWithEffects    bool
	meterModeChanged         bool
	width, height            int
	input, output            int
	outputSelected           bool
	muted, quitting, blurred bool
}

func newPanel(controls *dsp.Controls, name string, preset config.Preset) panel {
	controls.SetMuted(true)
	p := panelFor(controls, name, preset, true)
	p.muteReason = "Startup"
	return p
}

func panelFor(controls *dsp.Controls, name string, preset config.Preset, muted bool) panel {
	// The audio thread already has these gains before the device starts.
	if preset.Name != "" {
		name = preset.Name + " / " + name
	}
	// Preset names, file names and model metadata are external terminal text.
	name = strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return '�'
		}
		return r
	}, name)
	// Match the old attenuation at startup, then keep click gain independent.
	p := panel{
		tones: new(toneHistory), knobCache: new(knobCache),
		rackCache: new(rackCache),
		tunerNow:  time.Now, tunerA4: tuner.DefaultA4,
		rigSource: preset, editor: editor{rig: preset.Rig}, click: new(library.DefaultClick(preset.OutputDB)), controls: controls, hasEffects: preset.HasEffects(), name: name, muted: muted,
		input: preset.InputDB, output: preset.OutputDB,
	}
	p.restoreGainMemory(preset.GainMemory)
	return p
}

func (p *panel) restoreGainMemory(g config.GainMemory) {
	p.memoryB = g.Active == "B"
	if g.Active == "" {
		p.otherInput, p.otherOutput = p.input, p.output
	} else {
		p.otherInput, p.otherOutput = g.OtherInput, g.OtherOutput
	}
}

func (p panel) savedGainMemory() config.GainMemory {
	active := "A"
	if p.memoryB {
		active = "B"
	} else if p.input == p.otherInput && p.output == p.otherOutput {
		return config.GainMemory{}
	}
	return config.GainMemory{Active: active, OtherInput: p.otherInput, OtherOutput: p.otherOutput}
}

type Tuner struct {
	Latest    func() tuner.Reading
	SetActive func(bool)
}

func Run(ctx context.Context, in io.Reader, out io.Writer, controls *dsp.Controls, name string, preset config.Preset, pitch Tuner, session *library.Session, comparison *Comparison, rec Recorder, amp *AmpPort, click *library.ClickSettings, backing *practice.Player, markGap func()) error {
	model := newPanel(controls, name, preset)
	model.markGap = markGap
	model.display = displayDefaults()
	model.latest, model.setTuning = pitch.Latest, pitch.SetActive
	if pitch.Latest != nil {
		model.loadTunerSettings()
	}
	if amp != nil {
		model.restoreTunerSettings(amp.tuner)
		amp.tones.restore()
	} else if session != nil {
		model.tones.restore()
	}
	model.attachAmp(amp)
	if amp != nil && !amp.tones.save() {
		model.failureNotice("Tone history save failed")
	}
	if comparison == nil && pitch.Latest != nil && backing != nil && (session == nil || !session.Offline) {
		model.practice = &practicePanel{player: backing}
		defer backing.Stop()
	}
	if click != nil {
		model.click = click
		controls.SetDelayTempo(click.BPM)
	}
	if comparison == nil && (session == nil || !session.Offline) {
		model.recorder = rec
	}
	model.comparison = comparison
	model.outputSelected = comparison != nil
	if session != nil {
		session.EnableBackup()
		model.attachLibrary(session, preset)
		model.browser.consumeRestartNotice()
	}
	ctx, cancel := context.WithCancel(ctx)
	model.scanCtx = ctx
	model.startAI()
	p := tea.NewProgram(model, tea.WithContext(ctx), tea.WithInput(in), tea.WithOutput(out), tea.WithoutSignalHandler(),
		tea.WithWindowSize(80, 24)) // Fallback for non-TTY tests. A terminal supplies its own size.
	if session != nil && session.MIDIDevice != "" {
		stop := startMIDI(ctx, session.MIDIDevice, p.Send)
		defer stop()
	}
	defer cancel()
	final, err := p.Run()
	if last, ok := final.(panel); ok {
		if amp != nil {
			amp.tuner = last.tunerSettings()
		}
		last.closeChooser()
		last.browser.interruptSwitch()
		if last.browser != nil {
			last.browser.closeTone3000()
		}
		last.mute(true)
	} else {
		controls.SetMuted(true)
	}
	return err
}

const meterInterval = 100 * time.Millisecond

type meterTick struct{}

func (p panel) Init() tea.Cmd {
	if p.browser != nil {
		p.browser.session.EnableAsyncSelection()
	}
	if p.watchAI() {
		return tea.Batch(nextMeterTick(), p.scanAIOnce())
	}
	return nextMeterTick()
}

func nextMeterTick() tea.Cmd {
	return tea.Tick(meterInterval, func(time.Time) tea.Msg { return meterTick{} })
}

func (p panel) small() bool { return p.width < 38 || p.height < 10 }

func (p *panel) mute(on bool) {
	p.closeGateLearn()
	if on {
		if p.practicing() {
			p.practice.stop()
		}
		p.resumeBeat = p.resumeBeat || p.clicking
		p.resetUntil = time.Time{}
		p.stopRecording()
		p.clicking = false
		if b := p.browser; b != nil && b.poll != nil {
			b.pending.fade.Mono.SetMuted(true)
		}
	}
	p.muteReason = ""
	p.muted = on
	p.controls.SetMuted(on)
	if on {
		p.reductionDB = 0
		p.controls.TakeGainReductionDB()
		p.clearFXPeaks()
	}
}

func (p *panel) clearPeaks() {
	p.controls.TakePeaks()
	p.reductionDB = 0
	p.controls.TakeGainReductionDB()
	p.clearFXPeaks()
	p.current, p.held = dsp.Peaks{}, dsp.Peaks{}
	p.heldOutputWithEffects, p.meterModeChanged = false, false
}

func (p *panel) muteFor(reason string) {
	p.mute(true)
	p.muteReason = reason
}

// Interruptions still stop recording and click when already muted.
func (p *panel) interruptMute(reason string) {
	if p.muted {
		reason = p.muteReason
	}
	p.muteFor(reason)
}

// A focus or size interruption can close a field between two typed
// characters. Discard the remaining keystrokes until an explicit dismissal.
func (p *panel) interruptInput() {
	if p.comparison != nil {
		p.comparison.confirmVote = false
	}
	if p.fxMenu != nil && p.fxMenu.input != nil || p.settings != nil && p.settings.capture || p.number != nil || p.palette != nil || p.practicing() && p.practice.typing || p.show != nil && p.show.naming != "" || p.inputNotice != "" || p.pendingInput != nil || p.helpSearch != nil || p.chooser != nil && p.chooser.editing != "" {
		p.inputNotice = "Text entry interrupted"
	}
}

func (p panel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if p.quitting {
		return p, nil
	}
	switch msg := msg.(type) {
	case showChecked:
		if p.show != nil && p.show.check == msg.check {
			p.show.check.results = msg.results
		}
		return p, nil
	case practiceResult:
		p.finishPractice(msg)
		return p, nil
	case toneReady:
		return p.finishTone(msg)
	case ampSaved:
		return p.finishAmpSave(msg)
	case keepResult:
		return p.finishKeep(msg)
	case scanResult:
		return p.finishScan(msg)
	case downloadResult:
		return p.finishDownloads(msg)
	case aiNotice:
		p.noticeAI(msg)
		return p, nil
	case aiResult:
		return p.finishAI(msg)
	case captureResult:
		return p.finishCapture(msg)
	case tea.PasteMsg:
		if p.inputNotice != "" || p.confirm != nil || !p.muted || p.blurred || p.small() || p.pendingInput != nil {
			return p, nil
		}
		if p.practicing() {
			if m := p.practice; m.typing {
				m.editText(msg)
			}
			return p, nil
		}
		if p.show != nil {
			if p.show.naming != "" {
				p.show.text, p.show.hint = p.show.input.editName(p.show.text, msg)
			}
			return p, nil
		}
		if m := p.fxMenu; m != nil {
			if m.input != nil {
				m.text = m.input.edit(m.text, msg, 96)
			}
			return p, nil
		}
		if p.settings != nil || p.number != nil {
			return p, nil
		}
		if p.palette != nil {
			p.palette.edit(msg)
			return p, nil
		}
		if p.help && p.helpSearch != nil {
			p.filterHelp(msg)
			return p, nil
		}
		if c := p.chooser; c != nil {
			if c.editing == "" {
				return p, nil
			}
			limit := 4096
			if c.saveRig {
				limit = 255
				c.status = ""
			}
			c.editText(msg, limit)
		} else if b := p.browser; b != nil && b.visible && !b.busy && b.exitAction == "" && b.clearHistoryTabs == nil {
			if b.helpSearch != nil {
				b.editHelpQuery(msg)
				return p, nil
			}
			if v := b.pack; v != nil && v.editing {
				v.text = v.input.edit(v.text, msg, library.QueryInputLimit)
				return p, nil
			}
			switch b.prompt {
			case "Filter", "Name", "Save As", "Pitch":
				b.editPrompt(msg)
			}
		}
	case midiEvent:
		p.resetUntil = time.Time{}
		return p.dispatchMIDI(msg)
	case midiLost:
		p.outputPedal = outputPedal{}
		p.midiUnavailable = true
		if p.browser != nil {
			for _, b := range p.browser.session.Show.Bindings {
				if p.holding(b) {
					p.setSwitch(b, false)
				}
			}
			p.ccDown, p.ccAccepted = [128]bool{}, [128]bool{}
		}
		if p.show != nil {
			p.show.learning = false
			p.show.learned = nil
			p.show.confirm = ""
			p.show.hint = "MIDI unavailable"
		}
		if p.browser != nil {
			p.browser.notice = "MIDI unavailable. Check --midi and restart"
		}
		return p, nil
	case similarResult:
		return p, p.browser.finishSimilar(msg)
	case rescanResult:
		if b := p.browser; b != nil && b == msg.owner && b.rescanning && b.scanID == msg.id {
			return p.finishRescan(msg)
		}
		return p, nil
	case packInfo:
		if p.browser != nil && p.browser.details == msg.details {
			msg.details.pages[0].fields[2].value = msg.status
			msg.details.width = 0
		}
		return p, nil
	case tone3000Result:
		return p.finishTone3000(msg)
	case libraryResult:
		return p.finishLibrary(msg)
	case *tunerTick:
		if msg != nil && msg == p.pendingPitch && msg.generation == p.generation {
			p.pendingPitch = nil
			if p.pollTuner() {
				p.updatePitch(p.latest())
				if !msg.last {
					next := p.nextTunerTick(true)
					return p, next
				}
			}
		}
		return p, nil
	case meterTick:
		if !p.gapDeadline.IsZero() && time.Now().After(p.gapDeadline) {
			p.gapDeadline = time.Time{}
		}
		if p.expiringNotice != "" && time.Now().After(p.noticeDeadline) {
			if p.saveNotice == p.expiringNotice {
				p.saveNotice = ""
			}
			p.expiringNotice = ""
		}
		if c := p.chooser; c != nil && (c.scanning || c.loading) {
			c.wait, _ = c.wait.Update(c.wait.Tick())
		}
		p.refreshRecording()
		if !p.take.Busy() && p.chooser != nil && p.chooser.status == recordingBlocked {
			p.chooser.status = ""
		}
		if !p.take.Busy() && p.saveNotice == recordingBlocked {
			p.saveNotice = ""
		}
		if b := p.browser; b != nil && b.visible && !b.busy && b.exitAction == "" && (b.showList() || b.prompt == "Filter") {
			if err := b.session.SelectionError(); err != nil {
				b.saveReturnPrompt = b.prompt
				b.prompt, b.status = "SelectionSaveError", err.Error()
			}
		}
		if b := p.browser; b != nil && b.poll != nil {
			if done, applied := b.poll(); done {
				result := b.pending
				b.poll = nil
				b.pending = libraryResult{}
				if applied {
					canceledPack := b.interrupted && result.packAction == "preview"
					p = p.adopt(result)
					if canceledPack {
						p.mute(true)
						model, cmd := p.returnPack()
						return model, tea.Batch(cmd, nextMeterTick())
					}
				} else if b.interrupted {
					p.mute(true)
					return p.finishCanceledFade()
				} else {
					return p.restart(result)
				}
			} else if f := b.pending.fade; f != nil && f.Mono != nil {
				// The next Rig may be filling its delay for several meter ticks.
				f.Mono.TakeFXPeaks()
			}
		}
		if p.demoTick != nil {
			p.demoTick()
		}
		var pitchTick tea.Cmd
		if p.tuning() {
			p.updatePitch(p.latest())
			if p.pollTuner() {
				pitchTick = p.nextTunerTick(false)
			} else {
				p.pendingPitch = nil
			}
		}
		p.current = p.controls.TakePeaks()
		p.reductionDB = p.controls.TakeGainReductionDB()
		if !p.showFXLevels() {
			p.clearFXPeaks()
		} else {
			p.fxPeaks = p.controls.TakeFXPeaks()
		}
		p.held.Input = max(p.held.Input, p.current.Input)
		p.held.RhythmLimited = p.held.RhythmLimited || p.current.RhythmLimited
		// Keep the hint with the peak, even after a bypass or tuner switch.
		if p.current.Output > p.held.Output {
			p.held.Output = p.current.Output
			// A peak spanning a mode change has no per-sample mode tag.
			p.heldOutputWithEffects = !p.meterModeChanged && p.hasEffects &&
				!p.tuning() && !p.controls.Bypassed() && p.comparison == nil
		}
		p.meterModeChanged = false
		// Reuse the meter tick so no long-lived timer retains the old Amp on restart.
		if p.watchAI() && p.aiTicks >= 0 {
			p.aiTicks++
			if p.aiTicks == 30 {
				p.aiTicks = -1
				return p, tea.Batch(nextMeterTick(), pitchTick, p.pollAI())
			}
		}
		if pitchTick != nil {
			return p, tea.Batch(nextMeterTick(), pitchTick)
		}
		return p, nextMeterTick()
	case tea.WindowSizeMsg:
		p.edits.interrupt()
		p.resetUntil = time.Time{}
		p.width, p.height = msg.Width, msg.Height
		if p.help && !p.small() {
			_, p.helpTop = p.helpPage(p.contentWidth(), "", "")
		}
		if p.small() {
			p.interruptInput()
			p.closeShow()
			p.rhythm = nil
			p.closeFXMenu()
			p.delayTaps.taps = nil
			p.settings = nil
			p.help, p.menuOpen, p.helpSearch, p.palette, p.number = false, false, nil, nil, nil
			p.rigSlots = nil
			p.pendingInput = nil
			p.interruptChooser()
			p.browser.closeTone3000()
			p.browser.interruptSwitch()
			p.editNotice = ""
			p.cancelToneLoad()
			p.interruptMute("Window too small")
			p.closePractice()
		}
	case tea.FocusMsg:
		p.blurred = false
	case tea.BlurMsg:
		p.closeGateLearn()
		p.outputPedal = outputPedal{}
		p.interruptInput()
		p.edits.interrupt()
		p.resetUntil = time.Time{}
		if p.take.Active || p.take.Preparing {
			p.recLostFocus = true
		}
		// Keep steady Amp playback running, but never record unattended.
		p.cancelToneLoad()
		if !p.practicing() && p.tone == nil && p.page == 0 && !p.tuning() && p.comparison == nil &&
			p.show == nil && p.chooser == nil && !p.menuOpen && p.settings == nil && p.palette == nil && p.number == nil && p.rigSlots == nil && p.browser.inactive() {
			p.stopRecording()
		} else {
			p.interruptMute("Focus lost")
			p.closePractice()
		}
		p.rhythm = nil
		p.closeFXMenu()
		p.delayTaps.taps = nil
		p.settings = nil
		p.help, p.menuOpen, p.helpSearch, p.palette, p.number = false, false, nil, nil, nil
		p.rigSlots = nil
		p.closeShow()
		p.browser.interruptSwitch()
		p.pendingInput = nil
		p.interruptChooser()
		p.browser.closeTone3000()
		p.blurred = true
	case tea.KeyPressMsg:
		// Enhanced terminals report the modifier before the actual chord.
		// It must not interrupt a second Alt+2 or a sequence of Shift+T taps.
		switch msg.Code {
		case tea.KeyLeftAlt, tea.KeyRightAlt, tea.KeyLeftShift, tea.KeyRightShift:
			return p, nil
		}
		p.clickHint, p.patternHint = false, false
		key := shortcut(msg)
		p.edits.onKey(key, msg.IsRepeat)
		if p.gateLearn != nil {
			return p.gateKey(msg)
		}
		if key != "T" && key != "shift+t" {
			p.delayTaps.taps = nil
		}
		if key != "0" {
			p.resetUntil = time.Time{}
		}
		if p.inputNotice != "" {
			switch key {
			case "ctrl+c":
				return p.quitAmp()
			case "m":
				p.muteFor("Manual")
			case "esc":
				if !msg.IsRepeat && !p.blurred && !p.small() {
					p.inputNotice = ""
				}
			}
			return p, nil
		}
		if key == "m" && p.browser != nil && p.browser.tone3000 != nil {
			p.mute(true)
			p.browser.closeTone3000()
			return p, nil
		}
		if key == "ctrl+c" && p.browser != nil {
			p.browser.closeSimilar()
			p.browser.closeTone3000()
		}
		if p.blurred && key == "m" {
			p.muteFor("Manual")
			return p, nil
		}
		if (p.small() || p.blurred) && key != "q" && key != "esc" && key != "ctrl+c" {
			return p, nil
		}
		if key == "ctrl+o" && p.markGap != nil {
			if !msg.IsRepeat {
				p.markGap()
				if p.saveNotice == "" || p.saveNotice == gapMarked {
					p.successNotice(gapMarked)
				} else {
					// Keep the existing error or save result and its expiry.
					p.gapDeadline = time.Now().Add(noticeDuration)
				}
			}
			return p, nil
		}
		// A held Esc must not quit after closing Help or leaving a child.
		// Library owns its own repeat and cancellation rules.
		if key == "esc" && msg.IsRepeat && (p.browser == nil || !p.browser.visible) {
			return p, nil
		}
		if c := p.comparison; c != nil && c.confirmVote {
			if msg.IsRepeat {
				return p, nil
			}
			switch key {
			case "y":
				c.saveVote()
				return p, nil
			case "q", "ctrl+c", "m":
				c.confirmVote = false
			case "esc", "n":
				c.confirmVote = false
				return p, nil
			default:
				return p, nil
			}
		}
		if p.tone != nil {
			return p.toneKey(msg)
		}
		if p.confirm != nil {
			return p.confirmKey(msg)
		}
		// A rejected live search must not turn the following text or Enter
		// into an apply, preview, or load request.
		if pending := p.pendingInput; pending != nil {
			switch key {
			case "ctrl+c":
				p.pendingInput = nil
			case "esc", "enter":
				if !msg.IsRepeat {
					p.pendingInput = nil
				}
				return p, nil
			case "m":
				p.pendingInput = nil
				p.muteFor("Text entry")
				return p.Update(*pending)
			default:
				return p, nil
			}
		}
		if p.practicing() {
			return p.practiceKey(msg)
		}
		if p.show != nil {
			return p.showKey(msg)
		}
		if p.settings != nil {
			return p.settingsKey(msg)
		}
		if p.fxMenu != nil {
			if key == "ctrl+c" || p.fxMenu.preview != nil && key == "q" {
				p.closeFXMenu()
				return p.requestQuit(key == "ctrl+c")
			}
			if !msg.IsRepeat || p.fxMenu.input != nil {
				p.fxPresetKey(msg)
			}
			return p, nil
		}
		if p.number != nil {
			return p.numberKey(msg)
		}
		if p.palette != nil {
			return p.paletteKey(msg)
		}
		if p.chooser == nil && p.rhythm == nil && p.rigSlots == nil && !p.menuOpen && p.canNavigate() {
			if p.page == 0 {
				if key == "ctrl+l" && !msg.IsRepeat && p.canPractice() && p.hasEffects && p.demoTick == nil {
					p.refreshRecording()
					if p.take.Busy() {
						p.saveNotice = recordingBlocked
						return p, nil
					}
					if p.controls.Bypassed() {
						p.saveNotice = "Turn off bypass for Gate learn"
						return p, nil
					}
					p.muteFor("Gate learn")
					p.gateLearn = p.controls.LearnGate()
					return p, nil
				}
				if key == "ctrl+g" && !msg.IsRepeat {
					p.openSettings()
					return p, nil
				}
				key = p.display.resolve(key)
			}
			if (key == "B" || key == "shift+b") && (p.page == 0 || p.page >= delayPage) && p.canEditFX() {
				if !msg.IsRepeat && !p.take.Busy() {
					if p.page == 0 {
						p.nextFX(1)
					}
					if p.fxView == fxPedalboard {
						p.fxView = fxNormal
					} else {
						p.fxView = fxPedalboard
					}
					p.editNotice = ""
				} else if p.take.Busy() {
					p.saveNotice = recordingBlocked
				}
				return p, nil
			}
			if p.fxView == fxPedalboard && p.page >= delayPage && p.pedalboardKey(key, msg.IsRepeat) {
				return p, nil
			}
			if key == "=" && !msg.IsRepeat {
				a := p.ampState()
				if p.numberTarget(&a).assign != nil {
					p.number = &numberEntry{}
				} else if p.syncedTime(a.edit.FX) {
					p.editNotice = "Tempo locked · Sync OFF to edit"
				}
				return p, nil
			}
			if p.page >= delayPage {
				switch key {
				case "home", "end":
					if !msg.IsRepeat {
						p.editNotice = p.fxLimit(key == "end")
					}
					return p, nil
				case "alt+left", "alt+right":
					delta := 1.0
					if key == "alt+left" {
						delta = -1
					}
					p.editNotice = p.applyNumber("", delta)
					return p, nil
				}
			}
			left, right := "left", "right"
			if p.stageMix.chain {
				left, right = "down", "up"
			}
			if key == "shift+"+left || key == "shift+"+right || !p.canPerform() && (key == "ctrl+"+left || key == "ctrl+"+right) {
				delta := 1.0
				if strings.HasPrefix(key, "shift+") {
					delta = 5
					if p.page == delayPage && p.field == 2 {
						delta = 50
					}
				}
				if strings.HasSuffix(key, left) {
					delta = -delta
				}
				hint := p.applyNumber("", delta)
				if p.page == 0 {
					p.saveNotice = hint
				} else {
					p.editNotice = hint
				}
				return p, nil
			}
		}
		if p.chooser == nil && p.rhythm == nil && p.rigSlots == nil && !p.menuOpen && p.page == 0 && p.canNavigate() && !msg.IsRepeat {
			switch key {
			case "ctrl+k":
				p.palette = &commandPalette{}
				return p, nil
			case "ctrl+f":
				if p.canSearchTones() {
					return p.searchTones()
				}
				// Absorb any following search text, including unmute and quit.
				p.inputNotice = "Search unavailable here"
				return p, nil
			case "ctrl+s":
				key = "s"
			}
		}
		if p.help && p.helpSearch != nil && key != "ctrl+c" {
			switch key {
			case "esc":
				if !msg.IsRepeat {
					p.helpSearch = nil
					p.helpTop = 0
				}
			case "up", "down", "pgup", "pgdown":
				_, p.helpTop = p.helpPage(p.contentWidth(), "", key)
			default:
				if p.muted {
					p.filterHelp(msg)
				} else if key == "m" {
					p.muteFor("Help search")
				}
			}
			return p, nil
		}
		// Overlay shortcuts can stop an existing take, never start one.
		if key == "v" && !msg.IsRepeat && (p.take.Active || p.take.Preparing) &&
			(p.help || p.menuOpen || p.chooser != nil && p.chooser.editing == "") {
			p.stopRecording()
			if p.chooser != nil && p.chooser.status == recordingBlocked {
				p.chooser.status = ""
			}
			return p, nil
		}
		if p.chooser != nil {
			return p.chooserKey(msg)
		}
		if p.rhythm != nil && key != "q" && key != "ctrl+c" {
			p.rhythmPanelKey(msg)
			return p, nil
		}
		if p.menuOpen && !msg.IsRepeat && p.page == 0 {
			switch key {
			case "enter", "f5", "f6", "f11", "ctrl+p":
				p.refreshRecording()
			}
			key = p.menuShortcut(key)
		}
		if key == "ctrl+p" && !msg.IsRepeat && p.canPractice() {
			if p.take.Busy() {
				p.saveNotice = recordingBlocked
				return p, nil
			}
			p.muteFor("Practice")
			if p.practice.song != p.practiceSong() && !p.practiceUnsaved() {
				p.practice = &practicePanel{player: p.practice.player}
			}
			p.practice.open = true
			return p, nil
		}
		if key == "f10" && !msg.IsRepeat && p.canOpenRhythm() {
			p.rhythm = &rhythmPanel{editDrums: p.drums, entryBPM: p.click.BPM}
			return p, nil
		}
		if p.noticeError() {
			if key == "esc" && !p.help && !p.menuOpen && p.page == 0 && p.rigSlots == nil && p.canNavigate() {
				p.saveNotice = ""
				return p, nil
			}
		} else {
			p.saveNotice = ""
		}
		if !msg.IsRepeat && p.canPerform() {
			switch key {
			case "f6":
				if p.take.Busy() {
					p.saveNotice = recordingBlocked
				} else {
					p.show = &showMenu{}
				}
				return p, nil
			case "f7", "f8", "f9":
				return p.recallScene(int(key[1] - '7')), nil
			case "ctrl+right":
				return p.stepSong(1)
			case "ctrl+left":
				return p.stepSong(-1)
			}
		}
		if key == "z" && !msg.IsRepeat && p.canCompareTone() {
			return p.startTone()
		}
		if key == "w" && !msg.IsRepeat && p.canEditAmp() && p.rigSlots == nil {
			return p.nextAI(false)
		}
		if (key == "s" || key == "S" || key == "shift+s") && !msg.IsRepeat && p.canSaveRig() {
			p.refreshRecording()
			if p.take.Busy() {
				p.saveNotice = "Stop recording and wait for save"
				return p, nil
			}
			p.openAmpSave(key == "s" && p.hasSavedRig())
			return p, nil
		}
		if key == "n" && !msg.IsRepeat && p.canSwapAmp() {
			if p.demoTick != nil {
				p.openDemoChoices(key)
				return p, nil
			}
			p.chooser = &chooser{stage: ampStage, namTargets: library.AmpTargets(p.switchBlocks()), wait: spinner.New()}
			cmd := p.scanChoices()
			return p, cmd
		}
		if key == "p" && !msg.IsRepeat && p.canChoosePedal() {
			_, targets := p.pedalTargets()
			p.chooser = &chooser{stage: pedalStage, namTargets: targets, wait: spinner.New()}
			cmd := p.scanChoices()
			return p, cmd
		}
		if key == "c" && !msg.IsRepeat && p.canChooseCab() {
			cmd := p.openChooser(true)
			return p, cmd
		}
		if p.hasTones() && p.rigSlots == nil && !msg.IsRepeat && p.canNavigate() {
			if (key == "A" || key == "shift+a") && !p.menuOpen && p.watchAI() {
				p.showAI()
				return p, p.scanAIOnce()
			}
			if key == "o" && !p.menuOpen || p.menuOpen && p.menuIndex == menuNAM && key == "enter" {
				cmd := p.openChooser(false)
				return p, cmd
			}
		}
		if p.browser.recallingRigSlot() {
			switch key {
			case "m", "esc", "q", "ctrl+c":
				p.browser.interruptSwitch()
				p.mute(true)
				if key == "m" || key == "esc" {
					return p, nil
				}
			default:
				return p, nil
			}
		}
		if p.rigSlots != nil {
			if key != "q" && key != "ctrl+c" {
				return p.rigSlotKey(msg)
			}
			p.rigSlots = nil
		}
		if p.menuOpen && key != "ctrl+c" && key != "m" && key != "q" {
			p.menuKey(key, msg.IsRepeat)
			return p, nil
		}
		if (key == "f1" || key == ":" && p.page == 0) && p.canNavigate() {
			if !msg.IsRepeat {
				p.menuOpen, p.menuIndex = true, p.page
				if p.page >= delayPage {
					p.menuIndex = 0
				}
				if p.hasTones() && p.rig == nil {
					p.menuIndex = menuNAM
				}
			}
			return p, nil
		}
		if p.canHelp() && key == "?" {
			if !msg.IsRepeat {
				p.help = !p.help
				p.helpTop = 0
			}
			return p, nil
		}
		if p.help {
			switch key {
			case "/":
				p.helpSearch = &helpFilter{}
				p.helpTop = 0
				return p, nil
			case "up", "down", "pgup", "pgdown", "home", "end", "left", "right":
				_, p.helpTop = p.helpPage(p.contentWidth(), "", key)
				return p, nil
			case "esc":
				if !msg.IsRepeat {
					p.help = false
				}
				return p, nil
			case "m", "q", "ctrl+c":
			default:
				return p, nil
			}
		}
		p.clearSwitchNotice()
		if key == "f12" && p.page == 0 && p.canNavigate() {
			if !msg.IsRepeat {
				p.setPlayView(!p.playingView())
				p.knob = 0
				p.stageMix = stageMixFocus{}
			}
			return p, nil
		}
		if p.playingView() && p.browser.inactive() && !msg.IsRepeat && (key == "f2" || key == "f3" || key == "f4") {
			return p.quickRig(int(key[1] - '2'))
		}
		if (key == rigSlotsKey || key == ":" && p.browser != nil && p.browser.visible) && !msg.IsRepeat && p.canOpenRigSlots() {
			p.openRigSlots()
			return p, nil
		}
		if c := p.comparison; c != nil {
			if !msg.IsRepeat && !c.Revealed {
				c.voteNotice = ""
			}
			switch key {
			case "f":
				if c.Blind && c.Loudness && !c.Revealed && !msg.IsRepeat {
					if !c.heardBoth() {
						c.waitingVote = true
					} else {
						p.mute(true)
						c.confirmVote = true
					}
				}
				return p, nil
			case "enter":
				if p.comparison.Blind && !msg.IsRepeat {
					p.comparison.Revealed = true
				}
				return p, nil
			case "c":
				if !msg.IsRepeat && !p.comparison.singleRig() {
					p.comparison.Second.Store(!p.comparison.Second.Load())
				}
				return p, nil
			case "u":
				if p.muted && !msg.IsRepeat {
					// A gain ramp interrupted by mute must not leak into the new take.
					p.controls.SetGains(0, p.output)
					p.comparison.Generation.Add(1)
				}
			case "q", "ctrl+c", "esc", "m", "r", "left", "right", "0":
			default:
				return p, nil
			}
		}
		if p.tuning() {
			switch key {
			case "s", "z", "l":
				if !msg.IsRepeat {
					p.tunerSettingKey(key)
				}
				return p, nil
			case "0", "1", "2", "3", "4", "5", "6":
				p.selectTarget(int(key[0] - '0'))
				return p, nil
			case "d":
				p.selectTarget(dropD)
				return p, nil
			case "a":
				if !msg.IsRepeat {
					p.toggleStep()
				}
				return p, nil
			case "tab":
				if next := p.nextUnchecked(); !msg.IsRepeat && next != 0 {
					p.selectTarget(next)
				}
				return p, nil
			case "backspace":
				if !msg.IsRepeat {
					p.confirmed = 0
					p.resetTunerHistory()
				}
				return p, nil
			case "f7", "f8", "f9":
				if !msg.IsRepeat {
					p.adjustReference(key)
				}
				return p, nil
			case "f6":
				if !msg.IsRepeat {
					p.selectTarget(guide)
				}
				return p, nil
			case "q", "ctrl+c", "esc", "r", "t", "m", "u":
				// Shared transport and safety controls below.
			default:
				return p, nil
			}
		} else {
			if p.browser != nil && key != "ctrl+c" && !p.browser.recallingRigSlot() {
				if key == "m" && p.browser.visible && (!p.muted || p.browser.switching || p.browser.rescanning || p.browser.pack != nil && !p.browser.pack.editing) {
					p.browser.interruptSwitch()
					p.mute(true)
					return p, nil
				}
				if p.browser.visible || key == "i" || key == "g" || p.browser.session.Return != nil && (key == "y" || key == "n") {
					return p.libraryKey(msg)
				}
				// Preview keeps Amp's knob and bypass controls, but blocks navigation.
				if p.browser.session.Return != nil && p.page == 0 && !p.blurred && !p.small() {
					switch {
					case key == "esc" && p.knob != 0:
						p.knob = 0
						return p, nil
					case key == p.bypassKey():
						key = "b"
					case key == "b":
						return p, nil
					}
				}
			}
			if (key == "ctrl+z" || key == "ctrl+y") && p.canNavigate() {
				if !msg.IsRepeat {
					p.applyHistory(key)
				}
				return p, nil
			}
			if p.canSwitchLiveFX() {
				switch key {
				case "alt+1", "alt+2", "alt+3":
					if !msg.IsRepeat {
						p.switchLiveFX(key)
					}
					return p, nil
				case "T", "shift+t":
					if !msg.IsRepeat {
						p.tapDelay(time.Now())
					}
					return p, nil
				}
			}
			if key == "j" && p.page == 0 && p.canNavigate() && p.canToneDown() {
				if !msg.IsRepeat && !p.controls.Bypassed() {
					p.cycleToneDown()
				}
				return p, nil
			}
			if (key == "6" || key == "7" || key == "8") && p.page == 0 && p.canNavigate() && (p.demoTick != nil || len(p.switchBlocks()) > 0) {
				if !msg.IsRepeat && !p.controls.Bypassed() {
					p.switchStage(int(key[0]-'0') - firstStageKey)
				}
				return p, nil
			}
			if p.page == 0 && p.canNavigate() && !p.controls.Bypassed() && len(p.mixStages()) > 0 {
				if p.stageMix.chain {
					switch key {
					case "enter", "space", " ", "delete", "[", "]", "left", "right", "up", "down":
						return p.chainKey(msg)
					}
				} else if key == "enter" && p.knob == 0 && !p.stageMix.active {
					return p.chainKey(msg)
				}
			}
			if p.stageMixKey(key, msg.IsRepeat) {
				return p, nil
			}
			if p.knobKey(key, msg.IsRepeat) {
				return p, nil
			}
			if p.page >= delayPage && p.canEditFX() {
				switch key {
				case "1", "2", "3":
					if !msg.IsRepeat {
						p.goPage(delayPage + int(key[0]-'1'))
					}
					return p, nil
				case "w":
					if !msg.IsRepeat {
						p.fxView = (p.fxView + 1) % 3
						p.editNotice = ""
					}
					return p, nil
				case "esc":
					if p.fxView != fxNormal {
						p.fxView = fxNormal
						return p, nil
					}
				case "a", "x":
					if !msg.IsRepeat {
						p.compareFX(key == "x")
					}
					return p, nil
				case "T", "shift+t":
					if p.page == delayPage && !msg.IsRepeat {
						p.tapDelay(time.Now())
					}
					return p, nil
				case "f":
					if !msg.IsRepeat {
						p.openFXPresets()
					}
					return p, nil
				case "space", " ":
					if !msg.IsRepeat {
						p.toggleFX()
					}
					return p, nil
				case "shift+f5":
					if !msg.IsRepeat {
						p.nextFX(-1)
					}
					return p, nil
				}
			}
			if (key == "f5" || key == "e" && p.page >= delayPage) && p.canEditFX() {
				if !msg.IsRepeat {
					p.nextFX(1)
				}
				return p, nil
			}
			if p.rig != nil && key == "e" {
				if !msg.IsRepeat {
					p.goPage((p.page + 1) % len(pageNames))
				}
				return p, nil
			}
			if (p.rig != nil || p.page >= delayPage) && p.editKey(key) {
				return p, nil
			}
		}
		if key == "esc" && p.canGoBack() {
			if p.tuning() {
				p.switchTuner()
			} else {
				p.goPage(0)
			}
			return p, nil
		}
		if key == "esc" && p.page == 0 && p.comparison == nil && p.canHelp() {
			if p.knob != 0 {
				p.knob = 0
			} else {
				p.setPlayView(false)
			}
			return p, nil
		}
		switch key {
		case "q", "ctrl+c", "esc":
			return p.requestQuit(key == "ctrl+c")
		case "r":
			p.clearPeaks()
			p.peaksClearedUntil = time.Now().Add(1500 * time.Millisecond)
		case "t":
			if p.latest != nil && !msg.IsRepeat {
				p.switchTuner()
			}
		case "c", "p":
			if p.demoTick != nil && !msg.IsRepeat {
				if key == "p" && p.demoNoAmp {
					p.saveNotice = p.hint("n Add amp first")
					return p, nil
				}
				p.openDemoChoices(key)
			}
		case "v", "V", "shift+v", "alt+v":
			if !msg.IsRepeat {
				p.toggleTake(key == "V" || key == "shift+v", key == "alt+v")
			}
		case "k", "d", "D", "shift+d", "[", "]", "{", "}", "shift+[", "shift+]", ",", ".":
			if p.latest != nil {
				p.rhythmKey(key, msg.IsRepeat)
			}
		case "a":
			if p.hasGainMemory() && !msg.IsRepeat {
				before := p.ampState()
				p.swapMemory()
				p.remember(before)
			}
		case "b":
			if p.hasEffects && !msg.IsRepeat {
				p.knob = 0
				p.stageMix = stageMixFocus{}
				p.controls.SetBypass(!p.controls.Bypassed())
				p.clearFXPeaks()
				p.meterModeChanged = true
			}
		case "m":
			p.muteFor("Manual")
		case "u":
			if !msg.IsRepeat {
				p.mute(false)
			}
		case "tab", "shift+tab":
			p.outputSelected = !p.outputSelected
		case "up":
			p.outputSelected = false
		case "down":
			p.outputSelected = true
		case "left", "right", "0":
			// A held chromatic-mode key can repeat after leaving the tuner.
			if key == "0" && msg.IsRepeat {
				return p, nil
			}
			before := p.ampState()
			gain := &p.input
			if p.outputSelected {
				gain = &p.output
			}
			switch key {
			case "left":
				*gain = max(dsp.MinGainDB, *gain-1)
			case "right":
				*gain = min(dsp.MaxGainDB, *gain+1)
			case "0":
				target := "INPUT"
				if p.outputSelected {
					target = "OUTPUT"
				}
				if !p.confirmGainReset(target, *gain) {
					return p, nil
				}
				*gain = 0
			}
			p.publishGains()
			if p.comparison == nil {
				p.remember(before)
			}
		}
	}
	return p, nil
}

func (p *panel) confirmGainReset(target string, db int) bool {
	if !p.muted && db < 0 {
		now := time.Now()
		if target != p.resetTarget || !now.Before(p.resetUntil) {
			p.resetTarget, p.resetFrom = target, db
			p.resetUntil = now.Add(2 * time.Second)
			return false
		}
	}
	p.resetUntil = time.Time{}
	return true
}

func (p panel) hasGainMemory() bool {
	return p.hasEffects || p.demoTick != nil
}

func (p *panel) publishGains() { p.setGains(p.input, p.output) }

func (p *panel) setGains(in, out int) {
	// The silent demo processes only one sample per meter tick.
	if p.demoTick != nil {
		p.controls.SetGains(in, out)
	} else {
		p.controls.SetGainTarget(in, out)
	}
}

func (p *panel) swapMemory() {
	v := p.stageSettings()
	changed := false
	for i, b := range v.Blocks {
		if g := b.AmpGain.Swapped(); g != b.AmpGain {
			v.Blocks[i].AmpGain = g
			changed = true
		}
	}
	if changed && p.demoTick == nil {
		if err := p.controls.UpdateEffectsAndGains(v, p.otherInput, p.otherOutput); err != nil {
			p.failureNotice(effectNotice(err, "Gain A/B unchanged"))
			return
		}
	} else {
		if p.demoTick != nil {
			p.demoStages = v.Blocks
		}
		p.setGains(p.otherInput, p.otherOutput)
	}

	p.input, p.otherInput = p.otherInput, p.input
	p.output, p.otherOutput = p.otherOutput, p.output
	p.memoryB = !p.memoryB
}

func gainRow(label string, db int, selected bool, width int) string {
	return gainScale(label, db, selected, width-4, fmt.Sprintf("%+3d dB", db))
}

func (p panel) ampGainRow(label string, db, other int, selected bool, width int) string {
	if !p.hasGainMemory() {
		return gainRow(label, db, selected, width)
	}
	// Keep A and B in fixed columns as the active pair changes.
	var values string
	if p.memoryB {
		values = fmt.Sprintf(" A %+3d dB  [B %+3d dB]", other, db)
	} else {
		values = fmt.Sprintf("[A %+3d dB]  B %+3d dB ", db, other)
	}
	return gainScale(label, db, selected, width, values)
}

func gainScale(label string, db int, selected bool, width int, values string) string {
	// Place unity at the same position on both scales.
	n := max(1, width-12-len(values))
	pos := (db - dsp.MinGainDB) * (n - 1) / (dsp.MaxGainDB - dsp.MinGainDB)
	bar := strings.Repeat("━", pos) + "●" + strings.Repeat("─", n-1-pos)
	row := fmt.Sprintf("  %-6s  %s  %s", label, bar, values)
	if selected {
		return focus.Render("›" + row[1:])
	}
	return row
}

const wideBody = 95 // 100 terminal cells minus the frame, margins and last column.

func (p panel) wideDashboard() bool {
	return p.page == 0 && !p.playingView() && p.width >= wideBody+5 && p.height >= 28 && p.canNavigate()
}

func (p panel) contentWidth() int {
	// Keep the last terminal column clear. Preserve the minimum editor width
	// and the two-pane breakpoint even when only a left rail fits.
	if p.largeTuner() {
		return min(115, p.width-5)
	}
	wide := p.chooser != nil || p.browser != nil && p.browser.pack != nil && p.browser.details == nil
	if b := p.browser; p.rigSlots == nil && b != nil && b.visible && b.showList() && !p.tuning() && p.comparison == nil {
		wide = true
	}
	if wide && p.width >= minPaneWidth+2 {
		return min(139, max(minPaneWidth, p.width-5))
	}
	if p.width >= minPaneWidth+2 && (p.help || p.tone == nil && p.confirm == nil && p.inputNotice == "" &&
		p.pendingInput == nil && p.show == nil && !p.practicing() && p.rhythm == nil && p.rigSlots == nil &&
		!p.menuOpen && !p.tuning() && p.comparison == nil && (p.browser == nil || !p.browser.visible)) {
		limit := 115
		if p.page == 0 && !p.help && p.palette == nil {
			switch p.display.densityName() {
			case "compact":
				limit = 75
			case "roomy":
				limit = 135
			}
		}
		return min(limit, max(minPaneWidth, p.width-5))
	}
	return max(0, min(68, p.width-2))
}

func (p panel) renderView() tea.View {
	v := tea.NewView("")
	v.AltScreen = true
	v.ReportFocus = true
	if p.recorder != nil || p.latest != nil || p.hasGainMemory() || p.comparison != nil {
		v.KeyboardEnhancements.ReportEventTypes = true
		v.KeyboardEnhancements.ReportAllKeysAsEscapeCodes = true
	}
	if p.height <= 0 || p.width <= 0 {
		return v
	}
	if p.small() {
		hint := "Muted • Resize to 38×10  q Quit"
		if p.tone != nil || p.ampUnsaved() || p.practiceUnsaved() {
			hint = "Muted • Unsaved • Resize to 38×10"
		}
		v.SetContent(ansi.Truncate(hint, max(0, p.width), ""))
		return v
	}
	w := p.contentWidth()
	state := "\x1b[1;32m●  Live\x1b[0m"
	if p.demoTick != nil {
		state = "\x1b[1;32m●  DEMO\x1b[0m"
	}
	if p.muted {
		state = "\x1b[1;33m■  Muted\x1b[0m"
	}
	if p.inputNotice != "" {
		lines := []string{p.inputNotice + "  " + state}
		lines = append(lines, p.recordingLines(w)...)
		lines = p.appendWarning(lines)
		v.SetContent(p.layout(append(lines, "m Mute  Esc Back")))
		return v
	}
	if p.tone != nil {
		v.SetContent(p.layout(p.toneLines(w, state)))
		return v
	}
	if p.confirm != nil {
		v.SetContent(p.layout(p.confirmLines(w, state)))
		return v
	}
	if p.pendingInput != nil && p.chooser == nil {
		v.SetContent(p.layout([]string{p.warningTitle("Library  "+state, w), "m Mute before typing", "Enter / Esc Cancel"}))
		return v
	}
	if p.chooser != nil {
		v.SetContent(p.layout(p.chooserLines(w, state)))
		return v
	}
	if p.gateLearn != nil {
		v.SetContent(p.layout(p.gateLines()))
		return v
	}
	if p.practicing() {
		v.SetContent(p.layout(p.practiceLines(w, state)))
		return v
	}
	if p.show != nil {
		v.SetContent(p.layout(p.showLines(state)))
		return v
	}
	if p.rhythm != nil {
		v.SetContent(p.layout(p.rhythmLines(w, state)))
		return v
	}
	if p.settings != nil {
		v.SetContent(p.layout(p.settingsLines(w, state)))
		return v
	}
	if p.fxMenu != nil {
		v.SetContent(p.layout(p.fxPresetLines(w)))
		return v
	}
	if p.number != nil {
		v.SetContent(p.layout(p.numberLines(w, state)))
		return v
	}
	if p.palette != nil {
		v.SetContent(p.layout(p.paletteLines(w, state)))
		return v
	}
	if p.menuOpen && p.canNavigate() {
		v.SetContent(p.layout(p.menuLines(w, state)))
		return v
	}
	if p.help && p.canHelp() {
		v.SetContent(p.layout(p.helpLines(w, state)))
		return v
	}
	if p.tuning() {
		v.SetContent(p.layout(p.tunerLines(w, state)))
		return v
	}
	if p.rigSlots != nil {
		v.SetContent(p.layout(p.rigSlotLines(state)))
		return v
	}
	v.SetContent(p.layout(p.ampLines(w, state)))
	return v
}

func (p panel) muteKey() string {
	if p.muted {
		return "m Mute u Unmute"
	}
	return "m Mute"
}

func (p panel) libraryWarnings(lines []string, w int) []string {
	if !p.muted {
		lines[0] = p.warningTitle(lines[0], w)
	}
	return lines
}

func (p panel) ampLines(w int, state string) []string {
	if b := p.browser; b != nil && b.similar != nil {
		return b.similarLines(p.height)
	}
	if b := p.browser; b != nil && b.tone3000 != nil {
		return p.libraryWarnings(b.tone3000.lines(), w)
	}
	if b := p.browser; b != nil && b.visible && b.pack != nil && b.details == nil && b.exitAction == "" {
		return p.libraryWarnings(p.packLines(), w)
	}
	if b := p.browser; b != nil && (b.visible || b.recallingRigSlot()) && b.switching && b.exitAction == "" && !p.quitting {
		return p.libraryWarnings(p.switchLines(w), w)
	}
	if p.comparison != nil {
		return p.comparisonLines(w, state)
	}
	if p.browser != nil && p.browser.visible {
		lines := p.browser.lines(w, p.height, p.muted)
		b := p.browser
		// Opening the Library ends a take. Keep its result visible even
		// when the minimum-height browser has no spare rows.
		if p.recorder != nil {
			var notice string
			switch {
			case p.take.Saving:
				notice = "  Saving WAV"
			case p.take.Err != nil:
				notice = "  WAV error"
			case p.take.Path != "":
				notice = "  WAV saved"
			}
			if notice != "" {
				if !p.muted && p.levelWarning().short() != "" && w < 48 {
					lines[0] = "Live m Mute"
				}
				lines[0] = ansi.Truncate(lines[0], w-len(notice)-2, "…") + notice
			}
		}
		lines = p.libraryWarnings(lines, w)
		if b.showList() && !b.busy {
			hint := "  ? Keys"
			if len(b.ids) > 0 {
				hint = "  a Info" + hint
				if ansi.StringWidth(lines[0]+hint) > w {
					hint = " a Info ?"
				}
			}
			if ansi.StringWidth(lines[0]+hint) > w {
				hint = " ?"
			}
			extraKeys := "  F2 Paths  F8 Flow  F6 Folder Variants"
			if len(b.ids) > 0 && b.entry().Kind == "nam" && ansi.StringWidth(lines[0]+hint+extraKeys+"  F9 Similar") <= w {
				extraKeys += "  F9 Similar"
			}
			for _, extra := range []string{extraKeys, "  F2 Paths F8 Flow", "  F2 Paths", " F8 Flow"} {
				if ansi.StringWidth(lines[0]+hint+extra) <= w {
					hint += extra
					break
				}
			}
			lines[0] += hint
		}

		if b.notice != "" {
			lines[1] = b.notice
		}
		return lines
	}
	if p.page == 0 && p.display.densityName() == "compact" {
		p.height = min(24, p.height)
	}
	return p.playingLines(w, state)
}

func (p panel) tuning() bool { return p.generation%2 != 0 }

// Leave custom intervals and harmonizer mixes to the Library editor.
func (p panel) canToneDown() bool {
	if p.demoTick != nil || (p.rig == nil && len(p.switchBlocks()) == 0) {
		return false
	}
	pitch := p.controls.Settings().Pitch
	return pitch.Mix == 0 || pitch.Semitones == 0 || pitch.Mix == 1 && (pitch.Semitones == -1 || pitch.Semitones == -2)
}

func (p *panel) cycleToneDown() {
	before := p.ampState()
	v := before.edit
	switch v.Pitch {
	case dsp.Pitch{Semitones: -1, Mix: 1}:
		v.Pitch = dsp.Pitch{Semitones: -2, Mix: 1}
	case dsp.Pitch{Semitones: -2, Mix: 1}:
		v.Pitch = dsp.Pitch{}
		if p.baseline != nil {
			if saved := p.baseline.edit.Pitch; saved.Mix == 0 || saved.Semitones == 0 {
				v.Pitch = saved
			}
		}
	default:
		v.Pitch = dsp.Pitch{Semitones: -1, Mix: 1}
	}
	if err := p.controls.UpdateEffects(v); err != nil {
		p.failureNotice(err.Error())
	} else {
		p.remember(before)
	}
}
