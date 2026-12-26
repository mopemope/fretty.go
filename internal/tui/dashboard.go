package tui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/mopemope/fretty/internal/dsp"
)

var (
	accent       = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.ANSIColor(6))
	strong       = lipgloss.NewStyle().Bold(true)
	titleStripes = strong.Foreground(brass).Render("╱╱") +
		strong.Foreground(coral).Render("╱╱") +
		strong.Foreground(violet).Render("╱╱")
)

func (p panel) interrupted() bool {
	return p.muteReason == "Focus lost" || p.muteReason == "Window too small"
}

// Keep the key and interval together even when the footer is full.
func (p panel) toneDownLabel(space int) string {
	step := "Off"
	if pitch := p.controls.Settings().Pitch; pitch.Mix == 1 {
		switch pitch.Semitones {
		case -1:
			step = "Half"
		case -2:
			step = "Full"
		}
	}
	if p.page != 0 || !p.canNavigate() {
		if step == "Off" {
			return ""
		}
		return " ↓" + step
	}
	label := p.hint("  j Tone Down  ") + step
	if step != "Off" {
		label += " step"
	}
	if len(label) <= space {
		return label
	}
	return p.hint(" j↓") + step
}

func (p panel) playingFrame(w int, state string) (header, footer, reset, reason string) {
	title := "FRETTY  Amp"
	if p.page != 0 {
		title = p.screenName()
		if p.fxView != fxPedalboard {
			title += " e Next"
		}
	}
	mode := ""
	if p.hasEffects {
		mode = "NAM"
		if p.rig != nil {
			mode = "RIG"
		}
		if p.controls.Bypassed() {
			mode = "Dry BYPASS"
		}
	}
	footer = "m Mute q Quit"
	if p.playingView() {
		title = "PLAY"
		if p.canHelp() {
			footer += " Esc Back"
		}
		if p.canRecord() && !p.take.Busy() && !p.muted && p.height <= 12 {
			footer += " v Record"
		}
	}
	if p.canGoBack() {
		footer += " Esc Back"
	}
	if p.canNavigate() && !p.playingView() {
		footer += " F1 Go to"
	}
	if p.canNavigate() && p.page == 0 && !p.playingView() && p.knob == 0 && !p.stageMix.active && p.height <= 12 {
		if ansi.StringWidth(footer+" F12 Play ? Help") <= w {
			footer += " F12 Play"
		} else {
			footer += " F12"
		}
	}
	if w >= 72 && p.canNavigate() && p.page == 0 {
		if p.playingView() {
			footer += " F12 Amp  F1 Go to"
		}
		footer += " / :"
		if w >= wideBody {
			footer += "  Ctrl+K Commands"
		}
		if p.wideDashboard() {
			footer += "  F12 Play"
		}
	}
	if p.canHelp() && ansi.StringWidth(footer+" ?") <= w {
		if ansi.StringWidth(footer+" ? Help") <= w {
			footer += " ? Help"
		} else {
			footer += " ?"
		}
	}
	reset = "r Clear peaks"
	if ansi.StringWidth(footer+" "+reset) <= w {
		footer += " " + reset
		reset = ""
	}
	if p.muted {
		if ansi.StringWidth(footer+" u Unmute") <= w {
			footer = strings.Replace(footer, "m Mute", "m Mute u Unmute", 1)
		} else if p.canHelp() && (p.page != 0 || p.playingView() && p.ampUnsaved()) {
			footer = "m Mute u Unmute q Quit Esc Back ?"
			if p.playingView() {
				footer = "m Mute u Unmute q Quit Esc ? Help"
			}
			reset = "r Clear peaks"
			if ansi.StringWidth(footer+" "+reset) <= w {
				footer += " " + reset
				reset = ""
			}
		} else {
			state += " u Unmute"
		}
	}
	const marker = " * Unsaved"
	unsaved := p.ampUnsaved()
	// Reserve the full transport state, including u Unmute on short rows.
	limit := w - ansi.StringWidth(state) - 1
	if p.hasEffects && !p.controls.Bypassed() && p.canToneDown() {
		space := limit - ansi.StringWidth(title+" "+mode)
		if unsaved {
			space -= len(marker)
		}
		mode += p.toneDownLabel(space)
	}
	if mode != "" {
		if ansi.StringWidth(title+" "+mode+" "+state) > w {
			if p.page == 0 {
				title = "FRETTY"
			} else {
				title = p.screenName()
			}
		}
		title += " " + mode
	}
	if unsaved {
		if ansi.StringWidth(title+marker) > limit {
			title = p.screenName()
			if p.page == 0 && mode != "" {
				title = mode
				if p.playingView() {
					title = "PLAY " + mode
					if ansi.StringWidth(title+" Unsaved") > limit {
						title = "PLAY " + strings.TrimSuffix(mode, p.hint(" j↓Off"))
					}
				}
			} else if mode == "Dry BYPASS" {
				title = p.pageName() + " " + mode
			}
		}
		if ansi.StringWidth(title+marker) <= limit {
			title += marker
		} else {
			title += " Unsaved"
		}
	}
	if p.muted && p.saveNotice == "" && p.muteReason != "" {
		if ansi.StringWidth(title+" "+state+" · "+p.muteReason) <= w {
			state += " · " + p.muteReason
		} else if p.interrupted() {
			reason = "Muted · " + p.muteReason
		}
	}
	if !p.muted && p.page == 0 && p.canSaveRig() && !p.take.Busy() && ansi.StringWidth(title+" Save mutes  "+state) <= w {
		state = "Save mutes  " + state
	}
	gap := max(0, w-ansi.StringWidth(title)-ansi.StringWidth(state))
	// Use only the existing gap so status and shortcuts never move.
	var space string
	switch {
	case gap >= 10:
		space = " " + titleStripes + border.Render(strings.Repeat("─", gap-8)) + " "
	case gap >= 5:
		space = border.Render(" " + strings.Repeat("─", gap-2) + " ")
	default:
		space = strings.Repeat(" ", gap)
	}
	header = badgeStyle.Background(mint).Render(title) + space + state

	return
}

func (p panel) gainMemory() string {
	if p.memoryB {
		return "GAIN B"
	}
	return "GAIN A"
}

func (p panel) bypassKey() string {
	if p.page != 0 {
		return "b"
	}
	key := p.display.bound("b")
	if p.browser != nil && p.browser.session.Return != nil && (key == "y" || key == "n") {
		return "b" // Keep and Revert take priority during Library preview.
	}
	return key
}
func (p panel) bypassAction() string {
	if !p.controls.Bypassed() {
		return p.bypassKey() + " Bypass"
	}
	return p.bypassHint()
}

func (p panel) bypassHint() string {
	if p.rig != nil {
		return p.bypassKey() + " Resume Rig"
	}
	return p.bypassKey() + " Resume NAM"
}

// The scrollable Help view always includes the full status, even when
// a long model name or a narrow terminal leaves no space on Amp.
func (p panel) soundStatus() (trim, cab string) {
	if !p.hasEffects || p.demoTick != nil || p.controls.Bypassed() {
		return "", ""
	}
	if label := p.controls.InputTrimLabel(); label != "" {
		trim = "IN 1 " + label
	} else if p.rig != nil && len(p.rig.Blocks) > 0 && (p.rig.Blocks[0].Kind != "nam" || p.rig.Blocks[0].Branch != "") {
		trim = "Auto off · no serial NAM first"
	}
	if p.rig != nil {
		cab = p.rig.CabinetLabel(p.controls.Settings())
	} else if p.amp != nil && len(p.amp.Blocks) > 0 {
		cab = (dsp.Rig{Blocks: p.amp.Blocks}).CabinetLabel(p.controls.Settings())
	} else if p.rigSource.ModelFile != "" {
		cab = "NAM cab unknown"
	}
	return trim, cab
}

// Use the held peak so silence between notes doesn't reset the guide.
func (p panel) dryGuide() string {
	if !p.muted || p.latest == nil || p.hasEffects || p.demoTick != nil || p.clipHint() != "" {
		return ""
	}
	switch inputLevel(p.held.Input) {
	case "Hot":
		return "PRE hot · check interface gain"
	case "OK":
		return "PRE detected · u Unmute"
	default:
		return "Check PRE while muted"
	}
}

func (p panel) ampControls(w int, reset string) (model, summary string, loads, keys []string) {
	var load string
	label := "MODEL   "
	if p.hasEffects && p.height < 18 {
		label = p.gainMemory() + "  MODEL "
	}
	if backend := p.controls.NAMBackend(); backend != "" {
		label += "[" + p.controls.QualityLabel() + " " + backend + "] "
	}
	model = label + p.name
	if p.amp != nil && !p.hasEffects {
		model = "Dry · BYPASS"
		if guide := p.dryGuide(); guide != "" && !p.playingView() && !p.wideDashboard() {
			model = "Dry · " + guide
		}
	}
	if p.hasTones() && p.canNavigate() {
		load = shortHelp(binding("o", "Tones"))
		if p.amp != nil && p.amp.Audition.Hash != "" {
			load += " → k Keep in My Tones"
		}
		if p.canChooseCab() {
			if ansi.StringWidth(load+"  c Cab IR") > w {
				load = "o Tones → k Keep"
			}
			load += "  c Cab IR"
			if p.amp.CabFile != "" && w < 54 {
				load += " ●"
			}
		}
	}
	if p.canOpenRigSlots() {
		load = strings.TrimSpace("F11 Rigs  " + load)
	}
	if p.demoTick != nil {
		d := demoRigs[p.demoIndex]
		load = "o Tones  c Cab IR"
		model = "DEMO (silent)  " + d.amp + " / " + p.demoSource
		if p.demoSource == "" {
			if p.demoCab != "" {
				load += " · " + p.demoCab
			}
			model = "DEMO (silent)  " + d.amp + ".nam"
			if !p.demoNAM {
				model += " / RIG"
			}
		}
	}
	if p.demoNoAmp {
		model = "DEMO (silent)  No amp · " + p.demoSource
		if len(p.demoBlocks()) == 0 {
			model = "DEMO (silent)  Dry"
		}
	}
	swap := p.canSwapAmp()
	pedal := p.demoTick != nil || p.canChoosePedal()
	if swap {
		load = "o Tones  p Pedal  n Amp  c Cab IR"
		if p.demoNoAmp || p.rig != nil && !pedal {
			load = "o Tones  n Add amp  c Cab IR"
		}
	} else if pedal {
		load += "  p Pedal"
	}
	if p.canSaveRig() && !p.take.Busy() {
		save := "  s Save Rig"
		if p.hasSavedRig() {
			save = "  s Save  Shift+S Save As"
		}
		if !swap && ansi.StringWidth(load+save) > w {
			load = "o Tones  c Cab IR"
			if pedal {
				load += "  p Pedal"
			}
		}
		if ansi.StringWidth(load+save) > w {
			save = "  s Save"
		}
		if swap && ansi.StringWidth(load+save) > w {
			load = "o Tones p Pedal n Amp c Cab"
			save = " s Save"
		}
		load += save
	}
	mixAvailable := !p.stageMix.active && p.hasKnobs() && len(p.mixStages()) > 0
	if mixAvailable && ansi.StringWidth(load+"  x Mix") <= w {
		load += "  x Mix"
	}
	if p.hasNextAI() && !p.take.Busy() {
		if ansi.StringWidth(load+"  w Next AI") <= w {
			load += "  w Next AI"
		} else {
			load = "o Tones  w Next AI  s Save Rig"
			if p.hasSavedRig() {
				load = "o Tones  w Next AI  Shift+S Save As"
			}
		}
	}
	if p.amp != nil && p.amp.Disabled != "" {
		load = p.tonesLabel()
	}
	if load != "" && w >= 52 && ansi.StringWidth(load)+8 <= w {
		load = "LOAD    " + load
	}
	loads = packKeys(w, append([]string{p.hint(load)}, p.libraryActions()...)...)
	keys = p.playActions()
	// Share the last Library row with editing controls on short terminals.
	if p.height == 10 && len(loads) > 1 && len(keys) > 0 {
		last := len(loads) - 1
		packed := packKeys(w, append(loads[last:], keys...)...)
		loads[last] = packed[0]
		keys = packed[1:]
	}
	if p.stageMix.chain {
		keys = []string{"←→ Stage  Tab IN/OUT/MIX  ↑↓ Adjust  Esc Done", "Space On/Off  Enter Replace  Del Remove"}
		if w < 52 {
			keys = []string{"←→ Stage ↑↓ Edit Tab Field Esc Done", "Space On/Off  Enter Replace"}
		} else if p.chainPedalSelected() {
			keys[1] += "  [ ] Move"
		}
	} else if p.stageMix.active {
		hint := "↑↓ Stage  Tab Field  ←→ Adjust  0 Reset  x Done"
		if w < ansi.StringWidth(hint) {
			hint = "↑↓ Stage Tab Field ←→ Adjust x Done"
		}
		keys = append([]string{hint}, keys...)
	} else {
		resetLabel := "Reset → 0 dB"
		if p.knob != 0 {
			resetLabel = "Reset"
		}
		keys = append(keys, shortHelp(binding("↑↓ Tab", "Select"), binding("←→", "1 dB"), binding("0", resetLabel)), reset)
	}
	if p.demoTick != nil && !p.stageMix.chain {
		keys = append(keys, "a Gain A/B")
	} else if p.hasEffects && !p.stageMix.chain {
		if p.controls.Bypassed() {
			keys = append([]string{p.bypassHint()}, keys...)
			keys = append(keys, "a Gain A/B")
		} else {
			keys = append(keys, shortHelp(binding(p.bypassKey(), "Bypass"), binding("a", "Gain A/B")))
		}
	}
	if p.hasKnobs() && !p.stageMix.active {
		switch {
		case p.knob != 0:
			keys = append([]string{"↑↓ Gains  Esc Done", p.knobHint()}, keys...)
		case mixAvailable && p.height <= 12:
			keys = append([]string{"Enter Chain", p.knobHint()}, keys...)
		default:
			if mixAvailable {
				keys = append([]string{"Enter Chain"}, keys...)
			}
			keys = append(keys, p.knobHint())
		}
		if p.knob == gainKnob {
			keys = append([]string{p.gainHint()}, keys...)
		} else if p.knob == 1 {
			keys = append(keys, "Enter Gate "+on(!p.knobs().enabled))
		} else {
			keys = append(keys, "1→Enter Gate on/off")
		}
	}
	if p.canNavigate() && !p.stageMix.active && p.knob == 0 {
		keys = append(keys, "F12 Play")
	}
	keys = packKeys(w, p.hints(keys)...)
	summary = "Input → Dry → Output"
	if p.demoTick != nil {
		summary = "Preview only · Meters use dry signal"
	}
	if p.hasEffects && !p.controls.Bypassed() {
		summary = "Input → NAM → Output"
		if p.amp != nil && p.amp.CabFile != "" {
			summary = "Input → NAM → Cab IR → Output"
		}
		if p.rig != nil {
			summary = "Input → Rig → Output"
		}
	}
	return
}

func (p panel) playingView() bool {
	return p.playView && p.page == 0 && p.knob == 0 && !p.stageMix.active
}

// Keep the transport footer intact. Use the shortcut heading for the
// adjustment axis, which is reversed between Chain and Mix.
func (p panel) keysHeading() string {
	switch {
	case p.page != 0:
		return "KEYS"
	case p.stageMix.active:
		axis := "←→"
		if p.stageMix.chain {
			axis = "↑↓"
		}
		stages := p.mixStages()
		if p.stageMix.row >= len(stages) {
			return "KEYS"
		}
		stage := stages[p.stageMix.row]
		return fmt.Sprintf("KEYS   %s %d %s · %s", axis, stage.index+1, switchNames[stage.kind], stageFields[p.stageMix.field])
	case p.knob == gainKnob:
		return "KEYS   ←→ GAIN"
	case p.knob != 0:
		return "KEYS   ←→ " + knobNames[p.knob-1]
	case p.outputSelected:
		return "KEYS   ←→ OUTPUT"
	default:
		return "KEYS   ←→ INPUT"
	}
}

func (p panel) playingLines(w int, state string) []string {
	if p.edits.notice != "" && time.Now().Before(p.edits.until) {
		if p.page == 0 {
			p.saveNotice = p.edits.notice
		} else {
			p.editNotice = p.edits.notice
		}
	}
	header, footer, reset, reason := p.playingFrame(w, state)
	if p.page >= delayPage && p.fxView != fxNormal && p.canNavigate() && !p.take.Busy() {
		return p.fxFocusRows(w, header, footer, reason)
	}
	play := p.playingView()
	gainFocus := p.knob == 0 && !p.stageMix.active
	input := p.ampGainRow("INPUT", p.input, p.otherInput, !p.outputSelected && gainFocus, w)
	output := p.ampGainRow("OUTPUT", p.output, p.otherOutput, p.outputSelected && gainFocus, w)
	clip := p.clipHint()
	required := p.recordingLines(w)
	if p.take.Pair && p.take.Err != nil && p.canHelp() && len(required) == 1 {
		if ansi.StringWidth(required[0]+"  ? Details") <= w {
			required[0] += "  ? Details"
		} else {
			required[0] += "  ?"
		}
	}
	if p.demoTick != nil && p.page >= delayPage {
		required = append(required, "Demo meters ignore FX")
	}
	var model, summary, switchDetail string
	var loads, keys []string
	if p.page != 0 {
		var editKeys string
		model, summary, output, editKeys = p.renderEdit(w)
		keys = []string{editKeys, reset}
		if p.page == 1 || p.page == 3 {
			required = append([]string{model}, required...)
			model = ""
			if p.height == 10 && clip != "" && len(required) == 4 {
				// Keep the stage, file and directory without the separate Saved label.
				required = append(required[:1], required[2:]...)
			}
		}
	} else {
		model, summary, loads, keys = p.ampControls(w, reset)
		if play {
			loads = nil
			keys = packKeys(w, append(p.playActions(), "↑↓ Gain  ←→ 1 dB", reset)...)
			if p.hasEffects {
				keys = append(keys, p.bypassAction()+"  a Gain A/B")
				if p.browser != nil && p.browser.session.MIDIDevice != "" && p.browser.inactive() {
					if hint := p.midiHint(); hint != "" {
						keys = append(keys, hint)
					} else {
						keys = append(keys, "CC85 Drums  86 Click  87 Record")
					}
				}
			}
			summary = ""
		}
		if !p.resetUntil.IsZero() && time.Now().Before(p.resetUntil) {
			hint := fmt.Sprintf("Press 0 again: %s %+d → 0 dB", p.resetTarget, p.resetFrom)
			if ansi.StringWidth(hint) > w {
				hint = "Press 0 again: " + p.resetTarget + " → 0 dB"
			}
			required = append(required, hint)
		}
		if p.browser != nil && p.browser.session.MIDIDevice != "" && p.browser.session.ShowError != nil {
			required = append(required, p.midiHint())
		}
		if p.pendingAI != "" && p.saveNotice == "" {
			required = append(required, "AI ready · Shift+A")
		}
		if p.saveNotice != "" {
			required = append(required, p.noticeRow())
		}
		if p.knob != 0 && p.editNotice != "" {
			required = append(required, p.editNotice)
		}

		if p.browser != nil && p.browser.restartLabel != "" {
			model = ""
		}
	}
	if b := p.browser; b != nil {
		if b.session.Return != nil {
			required = append(required, "Preview   y Keep / n Revert")
			if b.status != "" {
				switchDetail = fmt.Sprintf("%q", b.status)
			}
		}
		if b.notice != "" {
			required = append(required, b.notice)
			if b.status != "" {
				switchDetail = fmt.Sprintf("%q", b.status)
			}
		}
		if b.restartLabel != "" {
			switchDetail = b.restartLabel
		}
	}
	if play && w >= wideBody && p.height >= 28 && p.canNavigate() {
		return p.performance(w, header, footer, model, reason, switchDetail, required, packKeys(w, append(p.sessionActions(), "↑↓ Gain  ←→ 1 dB", reset)...))
	}
	if w >= wideBody && p.wideDashboard() {
		return p.wideAmp(w, header, footer, model, reason, switchDetail, required)
	}
	if clip == "" && p.page == 0 && time.Now().Before(p.peaksClearedUntil) && p.height >= 14+len(required) {
		required = append(required, "Peaks cleared")
	}
	if clip != "" {
		if p.page == 1 || p.page == 3 {
			clip = "j/l  " + clip
		}
		if p.page == 0 && reset != "" && ansi.StringWidth(clip+"  r Clear") <= w {
			clip += "  r Clear"
		}
		required = append(required, clip)
	}

	// Reserve the header, both gain/meter pairs and transport before hints.
	room := p.height - 6 - len(required)
	// Reserve a visible focus indicator even when the terminal shrinks.
	focused := p.hasKnobs() && (p.knob != 0 || p.stageMix.active)
	reserve := 0
	if focused {
		reserve = 1
		if p.stageMix.active && room >= 3 {
			reserve = 2
		}
		room -= reserve
	}
	take := func(row string) string {
		if row == "" || room <= 0 {
			return ""
		}
		room--
		return row
	}
	// Give the active sound priority over editing shortcuts on short screens.
	priorityModel := play || p.take.Active || p.take.Preparing
	if p.page == 0 && !focused && p.demoTick == nil && model != "" && !p.controls.Bypassed() && p.height < 16 {
		count, enabled := p.stageCounts()
		var off []string
		for k, name := range switchNames {
			if count[k] > 0 && enabled[k] == 0 {
				off = append(off, name+" OFF")
			}
		}
		if len(off) > 0 {
			model = strings.Join(off, " ") + " · " + model
			priorityModel = true
		}
	}
	if priorityModel && room <= 3 && p.page == 0 && !focused {
		loads = nil
	}
	// Prioritize active beats and key feedback. Idle hints leave room for the model and Tones.
	var rhythm []string
	showClick := func() {
		for i, line := range p.clickLines(w) {
			if i > 0 && room == 1 && priorityModel && model != "" {
				break
			}
			if row := take(line); row != "" {
				rhythm = append(rhythm, accent.Render(row))
			}
		}
	}
	if p.latest != nil && (p.clicking || p.clickHint || p.resumeBeat && p.page == 0 || play) {
		showClick()
	}
	if row := take(reason); row != "" {
		required = append(required, row)
	}
	if row := take(switchDetail); row != "" {
		required = append(required, row)
	}
	if p.page == 0 && p.saveNotice == "" && !p.take.Busy() && !p.stageMix.active && room > 1 {
		if trial := take(p.aiTrial()); trial != "" {
			required = append(required, trial)
		}
	}
	if p.stageMix.active && room < 5 || p.stageMix.chain && room < 8 {
		loads = nil
		model = ""
	}
	var top []string
	for i, row := range loads {
		if i > 0 && model != "" && room <= 1 {
			break
		}
		if hint := take(row); hint != "" {
			top = append(top, accent.Render(hint))
		}
	}
	if p.page == 0 && room > 1 && p.canPerform() {
		if status := take(p.songStatus()); status != "" {
			top = append(top, accent.Render(status))
		}
	}
	if play && room > 1 {
		if slots := take(p.playSlots(w)); slots != "" {
			top = append(top, accent.Render(slots))
		}
	}
	if play && w >= 72 && p.canPerform() && room > 4 {
		for _, row := range p.playShow(w) {
			if room > 4 {
				top = append(top, take(row))
			}
		}
	}
	if p.page == 0 && !play && model != "" {
		trim, cab := p.soundStatus()
		for _, label := range []string{trim, cab} {
			if label != "" && ansi.StringWidth(model+" · "+label) <= w {
				model += " · " + label
			}
		}
	}
	model = take(model)
	// Keep the first shortcut row ahead of idle click details and stage status.
	var shortcuts []string
	if room > 0 && len(keys) > 0 && p.page == 0 &&
		(p.stageMix.active || p.knob != 0 || p.controls.Bypassed() || p.demoTick == nil && len(p.switchBlocks()) > 0) {
		shortcuts = append(shortcuts, take(keys[0]))
		keys = keys[1:]
	}
	var switches string
	if room > 0 && p.page == 0 && !p.controls.Bypassed() && !p.stageMix.chain {
		switches = p.stageSummary()
	}
	if switches != "" {
		if p.demoTick != nil {
			summary = "Demo · Dry meters"
		}
		if ansi.StringWidth(summary+"    "+switches) > w {
			summary = ""
		} else {
			summary += "    "
		}
		summary = take(summary + accent.Render(switches))
	}
	if p.latest != nil && !p.clicking && !p.clickHint && !p.resumeBeat && !play && p.page == 0 && !p.stageMix.active {
		showClick()
	}
	for _, key := range keys {
		if row := take(key); row != "" {
			shortcuts = append(shortcuts, row)
		}
	}
	if p.stageMix.chain {
		summary = ""
	}
	if switches == "" {
		summary = take(summary)
	}
	room += reserve
	// Fit the dials and signal path before spending spare rows on headings.
	if p.stageMix.active {
		reserve = min(room, len(p.mixStages())+1)
		if p.stageMix.chain && room >= 7 {
			reserve = min(reserve, room-5)
		}
		if room-reserve >= 5 && w >= 54 {
			reserve += 5
			if p.rig != nil && room > reserve {
				reserve++
			}
		}
	} else if !play && p.hasKnobs() && w >= 54 && room >= 5 {
		reserve = 5
		if room >= 10 {
			reserve = 10
		}
		if p.rig != nil && room >= 11 {
			reserve = 11
		}
	}
	spare := room - reserve
	if p.page == compressorPage {
		// Keep gain reduction ahead of optional headings in compact FX views.
		spare--
	}
	lines := []string{header}
	showFX := !play && p.page == 0 && !p.stageMix.active && p.hasFXSource() && !p.controls.Bypassed()
	if showFX && spare < 3 && model != "" {
		f := p.stageSettings().FX
		led := func(active bool) string {
			if active {
				return "●"
			}
			return "○"
		}
		status := "  DLY" + led(f.Delay.Enabled) + " CMP" + led(f.Compressor.Enabled) + " CHO" + led(f.Chorus.Enabled)
		if ansi.StringWidth(model+status) <= w {
			model += status
		} else if summary != "" && ansi.StringWidth(summary+status) <= w {
			summary += status
		}
	}
	if spare >= 3 && p.page < delayPage {
		label := "SOUND"
		if showFX {
			label += "   " + fxStatus(p.stageSettings().FX)
		}
		lines = append(lines, section(label, w))
		room--
	}
	stripHeading := spare >= 4 && p.hasKnobs() && reserve > 0
	if stripHeading {
		room--
	}
	lines = append(lines, top...)
	if model != "" {
		lines = append(lines, strong.Render(ansi.Truncate(model, w, "…")))
	}
	if summary != "" {
		lines = append(lines, summary)
	}
	compare := p.canNavigate() && p.canCompareTone() && p.ampUnsaved() && !p.take.Busy() && !p.controls.Bypassed()
	if spare < 2 && compare {
		// A full rack can displace the KEYS heading. Use free space on existing rows.
		hints := []string{"z Tone A/B"}
		if len(p.edits.undo) > 0 {
			hints = append(hints, "Ctrl+Z Undo")
		}
		for _, hint := range hints {
			for i := len(shortcuts) - 1; i >= 0; i-- {
				if row := shortcuts[i] + "  " + hint; ansi.StringWidth(row) <= w {
					shortcuts[i] = row
					break
				}
			}
		}
	}
	if spare >= 2 {
		heading := p.keysHeading()
		if p.canNavigate() {
			if compare && ansi.StringWidth(heading+"   z Tone A/B")+3 <= w {
				heading += "   z Tone A/B"
			}
			const undo, redo = "   Ctrl+Z Undo", "   Ctrl+Y Redo"
			if len(p.edits.undo) > 0 && ansi.StringWidth(heading+undo)+3 <= w {
				heading += undo
			}
			if len(p.edits.redo) > 0 && ansi.StringWidth(heading+redo)+3 <= w {
				heading += redo
			}
		}
		shortcuts = append([]string{section(heading, w)}, shortcuts...)
		room--
	}
	var levels []string
	if spare >= 1 {
		label := "LEVELS"
		if p.page != 0 {
			label = "EDIT"
			if p.page >= delayPage {
				label += "  f Presets  w Graph"
				if p.page == delayPage {
					label += "   T Tap"
				}
			}
		} else if p.hasGainMemory() && p.height >= 18 {
			label += "   " + p.gainMemory() + "   a Switch A/B"
		}
		levels = append(levels, panelSection(label, w, p.page == 0 && gainFocus))
		room--
	}
	var strip []string
	if p.stageMix.active {
		rows := room
		if p.stageMix.chain && room >= 7 {
			rows -= 5
		}
		strip = p.stageMixLines(w, rows)
	} else if !play && p.hasKnobs() {
		switch {
		case w >= 54 && room >= 5:
			strip = p.knobStrip(w, true)
		case w >= 50 && room >= 2:
			strip = p.knobStrip(w, false)
		case p.knob == gainKnob:
			if i, multi := p.gainStage(); i >= 0 {
				g := p.stageSettings().Blocks[i].AmpGain
				label := "› 2 GAIN"
				if multi {
					label += fmt.Sprintf(" %d", i+1)
				}
				strip = []string{focus.Render(fmt.Sprintf("%s %+d dB · Trim %s", label, g.DB, on(g.Compensate)))}
			}
		case focused:
			i := p.knob - 1
			strip = []string{focus.Render(fmt.Sprintf("› %d %s  %s  ←→ 1 dB", p.knob, knobNames[i], p.knobs().value(knobIndex(p.knob))))}
		}
	}
	room -= len(strip)
	if !play && !p.stageMix.active && p.page == 0 && w >= minPaneWidth && room < 4 {
		if route := p.shortRoute(w); route != "" {
			if room > 0 {
				lines = append(lines, route)
				room--
			} else if spare >= 3 {
				label := "SOUND  " + route
				if showFX {
					label = "SOUND  " + fxStatus(p.stageSettings().FX) + "  " + route
				}
				lines[1] = section(label, w)
			}
		}
	}
	if !play && p.page == 0 && room >= 4 {
		rack := p.signalRack(w, room)
		lines = append(lines, rack...)
		room -= len(rack)
	}
	if stripHeading {
		label := p.knobHeading()
		if p.stageMix.active {
			label = "STAGES"
		}
		lines = append(lines, panelSection(label, w, focused))
	}
	lines = append(lines, strip...)
	if !play && room >= 3 && p.page == 0 && !focused {
		hint := "←→ Adjust input before effects"
		if p.outputSelected {
			hint = "←→ Adjust guitar output level"
		}
		if p.dryGuide() != "" && p.held.Input == 0 {
			hint = "Play softly with the output muted"
		} else if p.amp != nil && !p.hasEffects && p.canNavigate() && p.amp.Disabled == "" {
			hint = p.hint("o Tones → Choose a NAM → Enter")
		}
		levels = append(levels, hint)
		shortcuts = append([]string{""}, shortcuts...)
		room -= 2
	}
	if len(rhythm) > 0 && room > 0 {
		rhythm = append([]string{section("RHYTHM", w)}, rhythm...)
		room--
	}
	if play && room > 1 {
		// Keep the transport and meters together on tall terminals.
		room = 1
	}
	fields := []string{input}
	if p.page != 0 {
		if p.page >= delayPage {
			fields = p.fxRows(w, room+1)
			// On very short screens use the hint row. Never displace an edit warning.
			if (room < 1 || p.page == compressorPage && room < 2) && p.editNotice == "" {
				if line := p.fxLevelLine(p.stageSettings().FX, w); line != "" {
					output = line
				}
			}
		} else {
			fields = p.editRows(w, room+1)
		}
		room = min(1, room-len(fields)+1)
	}
	lines = append(lines, make([]string, max(0, room))...)
	lines = append(lines, required...)
	lines = append(lines, rhythm...)
	lines = append(lines, levels...)
	lines = append(lines, fields...)
	if p.page >= delayPage {
		lines = append(lines, accent.Render(output))
	}
	lines = append(lines, p.meterRow("PRE", p.current.Input, p.held.Input, w))
	if p.page < delayPage {
		lines = append(lines, output)
	}
	lines = append(lines, p.meterRow("POST", p.current.Output, p.held.Output, w))
	lines = append(lines, shortcuts...)
	return append(lines, strong.Render(footer))
}
