package tui

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/mopemope/fretty/internal/dsp"
)

func effectNotice(err error, fallback string) string {
	if err == dsp.ErrAutoNAMLive {
		return err.Error()
	}
	return fallback
}

type editor struct {
	rig                      *dsp.Rig
	editNotice               string
	page, block, field, band int
}

func (p *panel) goPage(page int) {
	if page == p.page {
		return
	}
	if p.page == 0 {
		p.stopRecording()
	}
	p.stageMix = stageMixFocus{}
	if p.page >= delayPage {
		p.fxFields[p.page-delayPage] = p.field
	}
	p.page, p.field = page, 0
	if page >= delayPage {
		p.field = p.fxFields[page-delayPage]
	} else {
		p.fxFields = [len(fxNames)]int{}
	}
	p.fxView = fxNormal
	p.editNotice = ""
}

func cutBand(b dsp.Band) bool {
	return b.Kind == "low_cut" || b.Kind == "high_cut"
}

func (p *panel) editKey(key string) bool {
	e := &p.editor
	if e.page == 0 {
		return false
	}
	switch key {
	case "a":
		e.editNotice = "Gain A/B on Amp"
		if p.canGoBack() {
			e.editNotice += " · Esc Back"
		}
		return true
	case "0":
		if e.page >= delayPage {
			if f := e.editNumber(&dsp.Edit{}); f.assign != nil && !e.syncedTime(p.stageSettings().FX) {
				e.editNotice = p.applyNumber(strconv.FormatFloat(f.value, 'f', -1, 64), 0)
			} else {
				e.editNotice = "Select an adjustable number"
			}
			return true
		}
		e.editNotice = "Reset gain in Playing"
		return true
	case "j", "l":
		if e.page >= delayPage {
			return true
		}
		n := len(e.rig.Blocks)
		e.block = (e.block + n + map[string]int{"j": -1, "l": 1}[key]) % n
	case "up", "down", "tab", "shift+tab":
		n := e.fieldCount()
		d := 1
		if key == "up" || key == "shift+tab" {
			d = -1
		}
		e.field = (e.field + n + d) % n
	case "left", "right":
		v := p.stageSettings()
		if e.syncedTime(v.FX) {
			e.editNotice = ""
			return true
		}
		if e.page == 3 && e.field == 4 && cutBand(v.Blocks[e.block].EQ.Bands[e.band]) {
			e.editNotice = ""
			return true
		}
		defer p.remember(p.ampState())
		d := 1
		if key == "left" {
			d = -1
		}
		e.parameter(&v, d)
		// Out-of-range steps leave the currently published snapshot unchanged.
		if p.demoTick != nil {
			if v.FX.Validate() != nil {
				e.editNotice = "Out of range, unchanged"
				return true
			}
			p.demoFX = v.FX
		} else if err := p.controls.UpdateLiveEffects(v); err != nil {
			e.editNotice = effectNotice(err, "Out of range, unchanged")
			return true
		}
	default:
		return false
	}
	e.editNotice = ""
	return true
}

func on(x bool) string {
	if x {
		return "ON"
	}
	return "OFF"
}

// The selected field uses the same mapping for display and adjustment.
func (e *editor) parameter(v *dsp.Edit, d int) string {
	if e.page >= delayPage {
		return e.fxParameter(&v.FX, d)
	}
	b, g, m := &v.Blocks[e.block], &v.Gate, &v.Master
	adjust := func(name string, p *int, unit string) string {
		*p += d
		return fmt.Sprintf("%s  %d %s", name, *p, unit)
	}
	toggle := func(name string, p *bool) string {
		if d != 0 {
			*p = d > 0
		}
		return name + "  " + on(*p)
	}
	switch e.page {
	case 1:
		switch e.field {
		case 0:
			return toggle("Bypass", &b.Bypass)
		case 1:
			return adjust("In", &b.InDB, "dB")
		case 2:
			return adjust("Out", &b.OutDB, "dB")
		default:
			if d != 0 {
				b.Mix = float32(math.Round(float64(b.Mix)*100)+float64(d)) / 100
			}
			return fmt.Sprintf("Mix  %.1f%%", b.Mix*100)
		}
	case 2:
		switch e.field {
		case 0:
			return toggle("Gate", &g.Enabled)
		case 1:
			return adjust("Threshold", &g.Threshold, "dB")
		case 2:
			return adjust("Hold", &g.Hold, "ms")
		case 3:
			return adjust("Release", &g.Release, "ms")
		default:
			return adjust("Range", &g.Range, "dB")
		}
	case 3:
		band := &b.EQ.Bands[e.band]
		switch e.field {
		case 0:
			if d < 0 {
				b.EQ.Position = "pre"
			} else if d > 0 {
				b.EQ.Position = "post"
			}
			return "Position  " + strings.ToUpper(b.EQ.Position)
		case 1:
			e.band = (e.band + 6 + d) % 6
			return fmt.Sprintf("Band %d  %s", e.band+1, b.EQ.Bands[e.band].Kind)
		case 2:
			return toggle("Band", &band.Enabled)
		case 3:
			band.Hz += float64(10 * d)
			return fmt.Sprintf("Frequency  %.1f Hz", band.Hz)
		case 4:
			if cutBand(*band) {
				return "Gain  — (cut filter)"
			}
			band.DB += float64(d)
			return fmt.Sprintf("Gain  %+.1f dB", band.DB)
		default:
			band.Q += float64(d) * .1
			return fmt.Sprintf("Q  %.2f", band.Q)
		}
	default:
		switch e.field {
		case 0:
			return toggle("DC block", &m.DC)
		case 1:
			return adjust("Bass", &m.Bass, "dB")
		case 2:
			return adjust("Middle", &m.Middle, "dB")
		default:
			return adjust("Treble", &m.Treble, "dB")
		}
	}
}

func branchLabel(branch string) string {
	switch branch {
	case "left":
		return "L"
	case "right":
		return "R"
	case "post":
		return "POST"
	default:
		return "All"
	}
}

var pageNames = [...]string{"Amp", "Rig", "Gate", "EQ", "Master"}

func (e editor) fieldCount() int {
	if e.page >= delayPage {
		return len(fxControls[e.page-delayPage])
	}
	return [...]int{0, 4, 5, 6, 4}[e.page]
}

// Draw from a copy so listing another field cannot change the edit target.
func (p panel) editRows(w, available int) []string {
	bpm := p.controls.DelayTempo()
	if w < wideBody || p.baseline == nil || p.chainChanged || available <= p.fieldCount() {
		return p.fieldRows(w, available, p.stageSettings(), bpm)
	}
	width := (w - 3) / 2
	current := append([]string{section("CURRENT", width)}, p.fieldRows(width, available-1, p.stageSettings(), bpm)...)
	base := append([]string{section("BASELINE", width)}, p.fieldRows(width, available-1, p.baseline.edit, bpm)...)
	return joinPanes(current, base, width, width)
}

func (e editor) fieldRows(w, available int, v dsp.Edit, bpm int) []string {
	field := func() string {
		if e.page >= delayPage {
			return e.fxDisplay(v.FX, bpm)
		}
		return e.parameter(&v, 0)
	}
	n := e.fieldCount()
	if available < n {
		position := fmt.Sprintf("  %d/%d", e.field+1, n)
		return []string{accent.Render(ansi.Truncate("› "+field(), w-len(position), "…") + position)}
	}
	selected := e.field
	rows := make([]string, n)
	for i := range rows {
		e.field = i
		value := field()
		if e.page >= delayPage && w >= 36 {
			if scale, ok := e.fxScale(v.FX); ok {
				n := min(30, w-22)
				pos := int(math.Round(scale * (float64(n) - 1)))
				value = fmt.Sprintf("%-20s", value) + strings.Repeat("━", pos) + "●" + strings.Repeat("─", n-pos-1)
			}
		}
		rows[i] = "  " + value
		if i == selected {
			rows[i] = accent.Render("› " + value)
		}
	}
	return rows
}

func (p panel) renderEdit(w int) (stage, summary, detail, keys string) {
	e := p.editor
	v := p.stageSettings()
	page := e.pageName()

	keys = "↑↓ Select   ←→ Change"
	if e.page == 1 || e.page == 3 {
		block := e.rig.Blocks[e.block]
		b := v.Blocks[e.block]
		stage = ansi.Truncate(fmt.Sprintf("%s Stage %d/%d %s %s %s", page, e.block+1, len(e.rig.Blocks), branchLabel(block.Branch), on(!b.Bypass), strconv.Quote(block.ID)), w, "…")
		summary = fmt.Sprintf("IN %+d OUT %+d Mix %.0f%% %s", b.InDB, b.OutDB, 100*b.Mix, strings.ToUpper(b.EQ.Position))
		keys = "j/l Stage   " + keys
		if e.page == 3 {
			band := b.EQ.Bands[e.band]
			if e.field == 4 && cutBand(band) {
				keys = "j/l Stage   ↑↓ Select"
			}
			detail = fmt.Sprintf("Band %d %s %s", e.band+1, band.Kind, on(band.Enabled))
		} else {
			adj := p.controls.Correction(e.block)
			detail = fmt.Sprintf("Trim IN %+.1f OUT %+.1f dB", adj.Input, adj.Output)
		}
	} else if e.page < delayPage {
		stage = page + " All"
		if e.page == 2 && e.field == 2 && v.Gate.Hold < 3 {
			detail = "Low notes break up? Try Hold 3–5 ms"
		}
	} else {
		stage = p.fxComparisonLine(w, v.FX)
		const switches = "F5 Next  1–3 FX  Space On/Off  "
		short, full := "↑↓", "↑↓ Select"
		numbers := ""
		if !e.syncedTime(v.FX) {
			short += " ←→"
			full += "  ←→ Change"
			const hint = "  = Value  0 Default"
			if _, ok := e.fxScale(v.FX); ok && ansi.StringWidth(switches+short+hint) <= w {
				numbers = hint
			}
		}
		keys = switches + full + numbers
		if ansi.StringWidth(keys) > w {
			keys = switches + short + numbers
		}
		if ansi.StringWidth(keys+"  Shift+B Board") <= w {
			keys += "  Shift+B Board"
		}
		detail = e.fxHint(v.FX)
	}
	if e.editNotice != "" {
		detail = e.editNotice
		if e.page == 3 {
			detail = fmt.Sprintf("Band %d  %s", e.band+1, e.editNotice)
		}
	}
	return
}
