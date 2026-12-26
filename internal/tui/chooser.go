package tui

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/mopemope/fretty/internal/config"
	"github.com/mopemope/fretty/internal/dsp"
	"github.com/mopemope/fretty/internal/library"
)

const recordingBlocked = "Stop recording and wait for save"

// AmpPort belongs to one stopped-switch loop. Only the terminal event loop
// publishes Next. Workers receive immutable arguments and return messages.
type AmpPort struct {
	tuner                 library.TunerPreferences
	tones                 toneHistory
	resume, rollback      *ampBaseline
	toneNext              *toneCompare
	toneRollback          *toneCompare
	RestartNAM            func() (*dsp.Mono, error)
	tone3000Fixture       *tone3000Fixture
	tone3000Retry         time.Time
	Audio                 config.Audio
	Audition              Audition
	Dir, Disabled, Notice string
	DownloadDir           string
	StartAI               bool
	seenAI                []string
	aiRevision            uint64
	// AI is the staged proposal set of the last AI load. Every other load clears it.
	AI                        *AIProposal
	IRDir, ModelFile, CabFile string
	RigDir, PresetDir         string
	Blocks                    []dsp.Block
	FullScale                 *float64
	PrepareCab                func(string, string) (*dsp.Mono, error)
	Prepare                   func(config.Preset, string) (*dsp.Mono, error)
	Next                      *AmpRestart
	cache                     library.NAMCache
}

type AmpRestart struct {
	Notice      string
	PreviousRig config.Preset
	PreviousAI  *AIProposal
	Audition    Audition
	Preset      config.Preset
	Mono        *dsp.Mono
}

type namChoice struct{ path, hash string }

var localNAM = namChoice{path: "Open local .nam…"}
var localCab = namChoice{path: "Open local .wav…"}
var removePedal = namChoice{path: "Remove Pedal NAM"}
var removeCab = namChoice{path: "Remove Cab IR"}
var dryNAM = namChoice{path: "Use dry input"}

type searchableNAM struct {
	choice namChoice
	label  string
}

func newSearchableNAM(e library.Entry) searchableNAM {
	label := filepath.Base(filepath.Dir(e.Path)) + "/" + filepath.Base(e.Path)
	fields := []string{label, e.Kind, e.Name, e.Author, e.Make, e.Model, e.Gear}
	return searchableNAM{namChoice{e.Path, e.Hash}, strings.ToLower(strings.Join(fields, " "))}
}

type namStage string

const (
	pedalStage namStage = "Pedal"
	ampStage   namStage = "Amp"
)

type chooser struct {
	history                              *toneHistory
	playing                              string
	pathHint                             string
	changes                              saveChanges
	changeTop                            int
	afterSave                            *editPrompt
	bypass                               *stagePicker
	stage                                namStage
	namTargets                           []int
	namRow, removeAt                     int
	addPedal, afterAmp, replaceOnly      bool
	saveRig, overwrite                   bool
	cabIndex                             int
	get                                  *tone3000View
	keep                                 *keepForm
	details                              *entryDetails
	info                                 map[namChoice]library.Entry
	cancel                               context.CancelFunc
	rank                                 map[namChoice]toneRank
	entries                              []searchableNAM
	visible                              []namChoice
	selected, beforeSearch               namChoice
	matches                              int
	query, editing, text, status, folder string
	input                                fieldInput
	list                                 rows[namChoice]
	wait                                 spinner.Model
	tab                                  int
	dl                                   downloadList
	ai                                   *AIProposal
	aiErr                                string
	aiBatch                              string
	aiSlot                               int // one-based stage_slot
	aiSets                               aiSets
	aiScanned, aiScanning                bool
	aiID                                 uint64
	rig, scanned, cab, hasCab, hasRigs   bool
	cache                                library.NAMCache
	scanning, loading                    bool
	id                                   uint64
}
type scanResult struct {
	info    map[namChoice]library.Entry
	id      uint64
	owner   *chooser
	entries []searchableNAM
	cache   library.NAMCache
	folder  string
}
type captureResult struct {
	manual bool
	owner  *chooser
	id     uint64
	next   AmpRestart
	ai     *AIProposal
	err    error
}

func (p *panel) openChooser(cab bool) tea.Cmd {
	p.menuOpen = false
	if p.demoTick != nil && !cab {
		p.openDemoChoices("o")
		return nil
	}
	p.chooser = &chooser{cab: cab, hasCab: p.amp != nil && p.amp.CabFile != "", rig: p.browser != nil, wait: spinner.New()}
	if !cab {
		c := p.chooser
		c.history = p.tones
		if p.amp != nil {
			c.history = &p.amp.tones
			c.playing = p.amp.ModelFile
		}
		if p.rig != nil {
			c.playing = p.rigSource.RigPath
		}
		if c.history != nil {
			c.query, c.selected = c.history.query, c.history.selected
		}
	}
	if cab && p.rig != nil {
		p.chooser.cabIndex = p.nextCab(-1, 1)
		p.chooser.hasCab = p.chooser.cabIndex >= 0
	}
	if p.amp != nil && p.amp.Disabled != "" {
		return nil
	}
	return p.scanChoices()
}

// A confirmed disk write owns the save dialog until its result arrives.
func (p *panel) interruptChooser() {
	p.confirm = nil
	if p.chooser != nil {
		p.chooser.afterSave = nil
	}
	if c := p.chooser; c == nil || !c.saveRig || !c.loading {
		p.cancelChooser()
	}
}

const loadCanceled = "Load canceled · previous tone kept"

func (p *panel) cancelChooser() {
	if c := p.chooser; c != nil {
		if c.saveRig {
			p.saveNotice = "Save canceled"
		} else if c.loading {
			p.saveNotice = loadCanceled
		}
	}
	p.closeChooser()
}

func (p *panel) closeChooser() {
	if c := p.chooser; c != nil {
		c.rememberTone()
		if c.cancel != nil {
			c.cancel()
		}
		c.closeGet()
	}
	p.chooser = nil
}

func (p panel) scanChoices() tea.Cmd {
	c := p.chooser
	var dir string
	cache := c.cache
	if c.cab {
		dir = p.amp.IRDir
	} else if c.rig {
		dir, _ = p.browser.session.NAMFolder()
	} else {
		dir, cache = p.amp.Dir, p.amp.cache
	}
	if c.scanning {
		return nil
	}
	parent := p.scanCtx
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	c.cancel = cancel
	c.scanning = true
	c.id++
	id := c.id
	cab := c.cab
	includeRigs := !cab && !c.rig && c.stage == ""
	var rigDir string
	var dirs config.AssetDirs
	if includeRigs {
		rigDir = p.amp.RigDir
		dirs = config.AssetDirs{ModelDir: dir, IRDir: p.amp.IRDir}
	}
	setting, empty := "model_dir", "No usable NAM files"
	if cab {
		setting, empty = "ir_dir", "No compatible Cab WAVs"
	}
	c.status = "Scanning…"
	return func() tea.Msg {
		defer cancel()
		if ctx.Err() != nil {
			return nil
		}
		result := scanResult{info: make(map[namChoice]library.Entry), owner: c, id: id, cache: cache}
		var catalog *library.Catalog
		var err error
		switch {
		case dir == "":
			result.folder = setting + " unset"
		case cab:
			catalog, err = library.ScanCabIR(ctx, dir)
		default:
			catalog, result.cache, err = cache.Scan(ctx, dir)
		}
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			result.folder = setting + " unavailable: " + cleanLabel(err.Error())
		} else if catalog != nil {
			for _, e := range catalog.Entries {
				if ctx.Err() != nil {
					return nil
				}
				e.ReadCredit()
				result.add(e)
			}
			if len(result.entries) == 0 {
				result.folder = empty
				if cab {
					for _, skip := range catalog.Exclusions {
						if strings.HasPrefix(skip.Reason, "IR ") {
							result.folder = skip.Reason
							break
						}
					}
				}
			}
		}
		if includeRigs {
			rigs, err := library.ScanSavedRigs(ctx, rigDir, dirs)
			if ctx.Err() != nil {
				return nil
			}
			if err != nil {
				result.folder = "Rig folder unavailable: " + cleanLabel(err.Error())
			} else if len(rigs.Entries) > 0 {
				if dir == "" || result.folder == empty {
					result.folder = ""
				}
				for _, e := range rigs.Entries {
					result.add(e)
				}
			}
		}
		return result
	}
}

func (r *scanResult) add(e library.Entry) {
	item := newSearchableNAM(e)
	r.info[item.choice] = e
	r.entries = append(r.entries, item)
}

type toneRank struct {
	number    int
	duplicate bool
}

func (c *chooser) rankChoices() {
	// Keep ranks stable while searching and paging within this scan.
	c.rank = make(map[namChoice]toneRank, len(c.entries))
	first := make(map[string]namChoice, len(c.entries))
	for i, e := range c.entries {
		prefix, name, parent := c.toneParts(e.choice)
		label := prefix + name + " · " + parent
		other, duplicate := first[label]
		if duplicate {
			r := c.rank[other]
			r.duplicate = true
			c.rank[other] = r
		} else {
			first[label] = e.choice
		}
		c.rank[e.choice] = toneRank{number: i + 1, duplicate: duplicate}
	}
}

func (c *chooser) filter() {
	c.visible = slices.Grow(c.visible[:0], len(c.entries)+2)
	query := c.query
	if c.editing == "Search" {
		query = c.text
	}
	words := strings.Fields(strings.ToLower(query))
	exclude := make([]bool, len(words))
	for i, word := range words {
		if len(word) > 1 && word[0] == '!' {
			// A lone ! is literal. Double the prefix to search for !word.
			exclude[i] = word[1] != '!'
			words[i] = word[1:]
		}
	}
entries:
	for _, e := range c.entries {
		for i, word := range words {
			if strings.Contains(e.label, word) == exclude[i] {
				continue entries
			}
		}
		c.visible = append(c.visible, e.choice)
	}
	c.orderTones()
	c.matches = len(c.visible)
	if c.editing != "Search" {
		c.appendActions()
	}
	if !slices.Contains(c.visible, c.selected) {
		c.selected = namChoice{}
	}
}

func (c *chooser) appendActions() {
	if c.cab {
		c.visible = append(c.visible, localCab)
		if c.hasCab {
			c.visible = append(c.visible, removeCab)
		}
	} else if c.stage != "" {
		c.visible = append(c.visible, localNAM)
		if c.stage == pedalStage && len(c.namTargets) > 0 && !c.addPedal {
			c.visible = append(c.visible, removePedal)
		}
	} else if !c.rig {
		c.visible = append(c.visible, localNAM, dryNAM)
	}
}

func (c *chooser) editText(msg tea.Msg, limit int) {
	text := c.input.edit(c.text, msg, limit)
	if text == c.text {
		return
	}
	c.text = text
	if c.editing == "Path" {
		c.pathHint, c.status = "", ""
	}
	if c.editing == "Search" {
		c.filter()
		if c.selected.path == "" && c.matches > 0 {
			c.selected = c.visible[0]
		}
	}
}

func (c *chooser) finishSearch(apply bool) {
	if apply {
		c.query, c.status = strings.TrimSpace(c.text), ""
	} else {
		c.selected = c.beforeSearch
	}
	c.editing = ""
	c.filter()
	c.list.reset(c.visible)
}

func (p panel) finishScan(msg scanResult) (tea.Model, tea.Cmd) {
	c := p.chooser
	if c != nil && c == msg.owner && c.scanning && c.id == msg.id {
		initial := !c.scanned
		c.scanned = true
		c.scanning = false
		c.cancel = nil
		if c.rig {
			c.cache = msg.cache
		} else if !c.cab {
			p.amp.cache = msg.cache
		}
		c.info = msg.info
		c.hasRigs = slices.ContainsFunc(msg.entries, func(item searchableNAM) bool { return msg.info[item.choice].Kind == "rig" })
		c.visible = nil
		c.entries, c.folder, c.status = msg.entries, msg.folder, ""
		c.rankChoices()
		restored := initial && c.selected.hash != "" && c.editing == ""
		if initial && c.editing == "Search" {
			// Capture what would have been selected had scanning finished before "/".
			c.editing = ""
			c.filter()
			if len(c.visible) > 0 {
				c.beforeSearch = c.visible[0]
				if c.selected.hash != "" {
					c.beforeSearch = c.selected
				}
			}
			c.editing = "Search"
		}
		c.filter()
		c.list.reset(c.visible)
		if restored && c.selected.path == "" {
			c.status = "Selection changed · ↑↓ to select"
		} else if initial && c.selected.path == "" && len(c.visible) > 0 && (c.matches > 0 || c.history == nil || c.history.order == 0 && c.query == "") {
			c.selected = c.visible[0]
		} else if !initial && c.selected.path == "" {
			c.status = "Selection changed · ↑↓ to select"
		}
	}
	return p, nil
}

func pathFailure(err error) string {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "File not found · Edit path"
	case errors.Is(err, fs.ErrPermission):
		return "Permission denied · Check access"
	case strings.Contains(strings.ToLower(err.Error()), "changed"):
		return "File changed · Check and retry"
	default:
		return "Load failed · Check file format"
	}
}

func (p panel) finishCapture(msg captureResult) (tea.Model, tea.Cmd) {
	c := p.chooser
	if c == nil || c != msg.owner || !c.loading || c.id != msg.id || p.blurred || p.small() {
		return p, nil
	}
	if msg.ai != nil && (msg.ai.Batch != c.aiBatch || msg.ai.Slot+1 != c.aiSlot) {
		return p, nil
	}
	c.loading = false
	p.refreshRecording()
	if p.take.Busy() || msg.err != nil {
		p.failureNotice("Load failed · previous tone kept")
	}
	if p.take.Busy() {
		c.status = recordingBlocked
		return p, nil
	}
	if msg.err != nil {
		if msg.err == errExpired || msg.err == errAIChanged {
			c.ai, c.aiErr, c.status = nil, msg.err.Error(), ""
			return p, nil
		}
		c.status = cleanLabel(msg.err.Error())
		if msg.manual {
			c.editing, c.pathHint = "Path", pathFailure(msg.err)
			return p, nil
		}
		if c.tab == tabMine && c.selected.hash != "" {
			c.status = "F5 Rescan · " + c.status
		}
		return p, nil
	}
	c.status = ""
	return p.guardPractice("Load tone", func(p panel) (tea.Model, tea.Cmd) {
		return p.acceptCapture(msg)
	})
}

func (p panel) acceptCapture(msg captureResult) (tea.Model, tea.Cmd) {
	c := p.chooser
	if p.rig != nil {
		msg.next.PreviousRig = p.rigSource
	}
	msg.next.PreviousRig.GainMemory = p.savedGainMemory()
	// A stage edit continues this sound. A full load starts a new one.
	// Either can fail during open, before the next panel is attached.
	p.amp.resume, p.amp.rollback = nil, p.baseline
	if c.stage != "" || c.cab || c.removeAt > 0 {
		msg.next.Preset.GainMemory = p.savedGainMemory()
		p.amp.resume = p.baseline
	}
	msg.next.Notice = c.loadNotice(msg.next.Preset)
	msg.next.PreviousAI = p.amp.AI
	if c.history != nil && c.tab == tabMine && !msg.manual && c.selected.hash != "" {
		c.history.pending = c.selected
	}
	p.amp.Next = &msg.next
	p.amp.AI = msg.ai
	p.quitting = true
	return p, tea.Quit
}

func (c *chooser) loadNotice(q config.Preset) string {
	switch {
	case c.removeAt > 0:
		return "Stage removed"
	case c.cab:
		return "Cab updated"
	case c.stage == pedalStage:
		return "Pedal chain updated"
	case c.stage == ampStage:
		return "Amp updated"
	case q.Rig != nil:
		return "Loaded Rig · " + cleanLabel(q.Name)
	case q.ModelFile != "":
		return "Loaded NAM · " + cleanLabel(filepath.Base(q.ModelFile))
	default:
		return "Loaded dry input"
	}
}

func (p panel) chooserKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	c := p.chooser
	key := shortcut(msg)
	if key == "ctrl+c" || key == "q" && c.editing == "" && !c.saveRig {
		return p.requestQuit(key == "ctrl+c")
	}
	if key == "/" && c.editing == "" && !c.loading && !c.saveRig && (c.tab != tabMine || c.details != nil || c.bypass != nil ||
		c.removeAt != 0 || c.keep != nil || p.demoTick != nil || p.amp != nil && p.amp.Disabled != "") {
		p.inputNotice = "Search unavailable here"
		return p, nil
	}
	if c.saveRig {
		return p.saveRigKey(msg)
	}
	if c.get != nil {
		return p.getKey(msg)
	}
	if c.details != nil {
		if key == "esc" {
			c.details = nil
		} else if key == "m" {
			p.muteFor("Manual")
		} else {
			c.details.move(key, p.contentWidth(), p.height-len(p.chooserAlerts(p.contentWidth())))
		}
		return p, nil
	}
	if c.keep != nil {
		if key == "esc" || key == "m" && c.editing == "" {
			if c.cancel != nil {
				c.cancel()
			}
			c.editing, c.text, c.status, c.keep = "", "", "", nil
			return p, nil
		}
		return p.keepKey(msg)
	}
	if key == "esc" {
		if c.editing == "Search" {
			c.finishSearch(false)
			return p, nil
		}
		if c.editing != "" {
			c.editing, c.text, c.pathHint, c.status, c.input = "", "", "", "", fieldInput{}
			return p, nil
		}
		p.cancelChooser()
		return p, nil
	}
	if key == "m" && c.editing == "" {
		p.muteFor("Manual")
		if c.scanning {
			c.cancel()
			c.cancel = nil
			c.scanning = false
			c.status = "Scan canceled · F5 Rescan"
		}
		if c.loading {
			c.loading = false
			c.status = "Canceled"
			p.saveNotice = loadCanceled
		}
		return p, nil
	}
	if c.loading || p.amp != nil && p.amp.Disabled != "" || msg.IsRepeat && key == "enter" {
		return p, nil
	}
	if c.removeAt > 0 {
		if key == "y" && !msg.IsRepeat {
			p.refreshRecording()
			if p.take.Busy() {
				return p, nil
			}
			if len(p.switchBlocks()) == 1 && p.ampUnsaved() {
				return p.askEdits("Switch to dry", panel.removeBlock)
			}
			return p.removeBlock()
		}
		return p, nil
	}
	if c.bypass != nil {
		p.pickerKey(msg)
		return p, nil
	}
	if c.stage == pedalStage && c.editing == "" && !c.replaceOnly {
		switch key {
		case "1", "2":
			if !msg.IsRepeat {
				p.setPedalAdd(true)
				c.afterAmp = key == "2"
			}
			return p, nil
		case "+":
			if !msg.IsRepeat && len(c.namTargets) > 0 {
				p.setPedalAdd(!c.addPedal)
			}
			return p, nil
		case "[", "]":
			if !c.scanning && !msg.IsRepeat && !c.addPedal && len(c.namTargets) > 0 {
				step := 1
				if key == "[" {
					step = -1
				}
				return p.movePedal(c, step)
			}
			return p, nil
		}
	}
	if c.editing == "" {
		switch key {
		case "tab", "right", "shift+tab", "left":
			step := 1
			if key == "left" || key == "shift+tab" {
				step = -1
			}
			if c.stage != "" {
				if c.scanning {
					return p, nil
				}
				if c.addPedal {
					p.setPedalAdd(false)
				} else if n := len(c.namTargets); n > 1 {
					c.namRow = (c.namRow + n + step) % n
				}
				if c.stage == pedalStage && len(c.namTargets) > 0 {
					c.status = ""
					if p.demoTick != nil {
						c.selected = namChoice{path: p.demoPedals[c.namRow] + ".nam"}
					}
				}
				return p, nil
			}
			if p.demoTick != nil {
				return p, nil
			}
			if c.cab {
				if p.rig != nil {
					c.cabIndex = p.nextCab(c.cabIndex, step)
				}
				return p, nil
			}
			c.tab = (c.tab + step + len(toneTabs)) % len(toneTabs)
			if c.tab == tabMine && !c.scanned && !c.scanning && p.demoTick == nil {
				return p, p.scanChoices()
			}
			return p, tea.Batch(p.scanDownloadsOnce(), p.scanAIOnce())
		case "f5":
			if p.demoTick != nil {
				return p, nil
			}
			if c.tab == tabGet && !c.rig {
				return p, p.scanDownloads()
			}
			if c.tab == tabAI && !c.rig {
				c.aiScanned, c.aiScanning = false, false
				c.aiSets = aiSets{}
				return p, p.scanAIOnce()
			}
			c.tab = tabMine
			return p, p.scanChoices()
		}
	}
	if p.demoTick != nil {
		last := (c.selected == removeCab || c.selected == removePedal) && len(p.demoBlocks()) == 1
		if key == "enter" && (last || !c.cab && c.stage == "") && p.ampUnsaved() {
			action := "Load " + cleanLabel(c.selected.path)
			if last {
				action = "Switch to dry"
			}
			return p.askEdits(action, func(p panel) (tea.Model, tea.Cmd) { p.demoChoiceKey(msg); return p, nil })
		}
		p.demoChoiceKey(msg)
		return p, nil
	}
	// Search owns typed characters even when a scan finishes mid-query.
	if c.scanning && c.tab == tabMine && c.editing != "Search" && key != "/" {
		return p, nil
	}
	if key == "enter" && c.editing != "Search" {
		p.refreshRecording()
		if p.take.Busy() {
			c.status = recordingBlocked
			return p, nil
		}
	}
	if c.tab == tabAI && !c.rig {
		return p.aiKey(msg)
	}
	if c.tab == tabGet && !c.rig && !c.scanning && p.amp.tone3000Fixture == nil {
		if c.dl.scanning {
			return p, nil
		}
		if m, cmd, ok := p.downloadKey(msg); ok {
			return m, cmd
		}
	}
	if c.tab == tabGet && !c.rig && !c.scanning && !msg.IsRepeat && p.amp.tone3000Fixture != nil && (key == "1" || key == "2" || key == "3") {
		p.refreshRecording()
		if p.take.Busy() {
			return p, nil
		}
		if !p.muted {
			p.pendingInput = &msg
			return p, nil
		}
		c.get = &tone3000View{
			parent: p.scanCtx, source: p.amp.tone3000Fixture, selected: -1,
			retry: p.amp.tone3000Retry, preference: preferences[key[0]-'1'],
		}
		return p, c.get.authorize()
	}
	if c.tab == tabGet && key == "enter" && !c.rig && !c.scanning {
		c.tab, c.selected = tabMine, localNAM
	}
	if c.tab != tabMine {
		if c.tab == tabEdit && key == "enter" && c.rig {
			p.closeChooser()
			p.openLibrary(false)
		}
		return p, nil
	}
	choice := c.selected
	if c.editing == "Search" {
		switch key {
		case "enter":
			c.finishSearch(true)
		case "ctrl+u":
			c.input = fieldInput{}
			c.text = ""
			c.filter()
			if c.matches > 0 {
				c.selected = c.visible[0]
			}
		case "up", "down", "pgup", "pgdown":
			if c.matches > 0 {
				i := slices.Index(c.visible, c.selected)
				if i < 0 {
					i = 0
				} else {
					i = scrollTop(key, i, p.choicePageSize(), c.matches-1)
				}
				c.selected = c.visible[i]
			}
		default:
			c.editText(msg, 4096)
		}
		return p, nil
	}
	if c.editing != "" {
		switch key {
		case "enter":
			if c.text == "" {
				return p, nil
			}
			return p.loadCapture(c.text, "")
		default:
			c.editText(msg, 4096)
		}
		return p, nil
	}
	switch key {
	case "f", "s":
		if c.history != nil && !msg.IsRepeat {
			c.changeOrder(key)
		}
	case "r":
		if c.hasRigs {
			for _, choice := range c.visible {
				if c.info[choice].Kind == "rig" {
					c.selected, c.status = choice, ""
					break
				}
			}
		}
	case "up", "down", "home", "end", "pgup", "pgdown":
		if len(c.visible) > 0 {
			i := c.list.move(msg, slices.Index(c.visible, c.selected), p.choicePageSize())
			c.selected = c.visible[i]
			c.status = ""
		}
	case "a":
		if e, ok := c.info[choice]; ok && !p.take.Busy() {
			c.details = chooserEntryDetails(c.info, e)
			if e.Kind == "rig" {
				c.details.pages[0].heading = "Selected Rig"
			} else if c.cab {
				c.details.pages[0].heading = "Selected Cab IR"
			} else {
				c.details.pages[0].heading = "Selected NAM Capture · " + assetRole(e)
			}
			c.details.pages[0].fields[0] = detailField{"Path", e.Path}
		}
	case "k":
		if c.cab || c.stage != "" || c.rig || p.amp.Audition.Hash == "" || msg.IsRepeat || p.take.Busy() {
			return p, nil
		}
		if !p.muted {
			p.pendingInput = &msg
			return p, nil
		}
		return p, p.beginKeep()
	case "/":
		if !p.muted {
			p.pendingInput = &msg
			return p, nil
		}
		c.beforeSearch = c.selected
		c.editing, c.text, c.input = "Search", c.query, fieldInput{}
		c.filter()
	case "enter":
		if choice == localNAM || choice == localCab {
			if !p.muted {
				p.pendingInput = &msg
				return p, nil
			}
			c.editing, c.text, c.status, c.input = "Path", "", "", fieldInput{}
			return p, nil
		}
	}
	if key != "enter" || choice.path == "" {
		return p, nil
	}
	if c.rig {
		return p.openRigTone(choice)
	}
	if choice == dryNAM || choice == removeCab || choice == removePedal {
		return p.loadCapture("", "")
	}
	return p.loadCapture(choice.path, choice.hash)
}

func (p *panel) beginCapture() captureResult {
	c := p.chooser
	p.muteFor("Load")
	p.saveNotice = ""
	c.id++
	c.loading, c.status = true, "Preparing…  Esc Cancel"
	in, out := p.controls.GainTargets()
	return captureResult{owner: c, id: c.id, next: AmpRestart{Preset: config.Preset{InputDB: in, OutputDB: out}}}
}

func (p panel) prepareCapture(path, hash string) (tea.Model, tea.Cmd) {
	c := p.chooser
	result := p.beginCapture()
	result.manual = c.editing == "Path"
	c.editing = ""
	if e := c.info[namChoice{path, hash}]; e.Kind == "rig" {
		fullScale := p.amp.FullScale
		return p, func() tea.Msg {
			ready, err := e.PrepareRig(fullScale)
			if err != nil {
				result.err = err
				return result
			}
			result.next.Preset, result.next.Mono = ready.Preset, ready.Mono
			return result
		}
	}
	if c.cab || c.stage != "" {
		if p.rig != nil || c.stage != "" {
			q := p.ampSnapshot()
			prepare := library.PrepareCabEdit
			kind := "ir"
			bypass, index := p.controls.Bypassed(), c.cabIndex
			if c.stage != "" {
				kind, index = "nam", -1
				if c.stage == ampStage {
					prepare = library.PrepareAmpEdit
				} else {
					after := c.afterAmp
					prepare = func(q config.Preset, index int, e library.Entry) (*library.Ready, error) {
						return library.PreparePedalEdit(q, index, e, after)
					}
				}
				if len(c.namTargets) > 0 && !c.addPedal {
					index = c.namTargets[c.namRow]
				}
			}
			entry := c.info[namChoice{path, hash}]
			return p, func() tea.Msg {
				if path != "" && hash == "" {
					entry.Path, result.err = config.ExplicitModelPath(path)
					if result.err != nil {
						return result
					}
					entry.Kind = kind
				}
				ready, err := prepare(q, index, entry)
				if err != nil {
					result.err = err
					return result
				}
				ready.Mono.SetBypass(bypass)
				result.next.Preset, result.next.Mono = ready.Preset, ready.Mono
				return result
			}
		}
		result.next.Preset.ModelFile = p.amp.ModelFile
		result.next.Audition = p.amp.Audition
		prepare := p.amp.PrepareCab
		bypass := p.controls.Bypassed()
		return p, func() tea.Msg {
			if path != "" {
				path, result.err = config.ExplicitModelPath(path)
				if result.err != nil {
					return result
				}
			}
			result.next.Mono, result.err = prepare(path, hash)
			if result.err == nil {
				result.next.Mono.SetGains(result.next.Preset.InputDB, result.next.Preset.OutputDB)
				result.next.Mono.SetBypass(bypass)
			}
			return result
		}
	}
	prepare := p.amp.Prepare
	return p, func() tea.Msg {
		if path != "" {
			result.next.Preset.ModelFile, result.err = config.ExplicitModelPath(path)
			if result.err != nil {
				return result
			}
		}
		result.next.Mono, result.err = prepare(result.next.Preset, hash)
		if result.err == nil && path != "" && hash == "" {
			result.next.Audition = Audition{result.next.Preset.ModelFile, result.next.Mono.SessionNAMHash()}
		}
		return result
	}
}

// Hand off to the existing stage picker without applying a draft or replacing
// the running chain. Its credits and target IDs belong to the Library snapshot.
func (p panel) openRigTone(choice namChoice) (tea.Model, tea.Cmd) {
	b := p.browser
	packs := b.session.TonePacks("nam")
	for folder, pack := range packs {
		for row, e := range pack.Entries {
			if e.Path == choice.path && e.Hash == choice.hash {
				p.closeChooser()
				p.openLibrary(false)
				if b.prompt == "" {
					b.openPack(p.currentPreset())
					b.pack.kind, b.pack.packs, b.pack.folder, b.pack.row = "nam", packs, folder, row
					b.pack.filter("")
				}
				return p, nil
			}
		}
	}
	p.chooser.status = "Refresh Library first · i then F5"
	return p, nil
}

const (
	tabMine = 0
	tabAI   = 1
	tabGet  = 2
	tabEdit = 3
)

var toneTabs = [...]string{"My Tones", "AI", "Get NAM", "Edit Rig"}

func (c *chooser) toneParts(choice namChoice) (prefix, name, parent string) {
	parent = cleanLabel(filepath.Base(filepath.Dir(choice.path)))
	name = cleanLabel(filepath.Base(choice.path))
	if c.hasRigs {
		prefix = "NAM   "
		if e := c.info[choice]; e.Kind == "rig" {
			prefix, name = "RIG   ", cleanLabel(e.Name)
		}
	}
	return prefix, name, parent
}

func (c *chooser) toneLabel(choice namChoice, w int) string {
	if choice.hash == "" {
		return choice.path
	}
	prefix, name, parent := c.toneParts(choice)
	if c.history != nil {
		if c.history.order == 3 {
			prefix = fmt.Sprintf("%d× ", c.history.Usage[choice.identity()]) + prefix
		}
		if c.history.Favorites[choice.identity()] {
			prefix = "★ " + prefix
		}
		if choice.path == c.playing {
			prefix = "▶ " + prefix
		}
	}
	badge := strings.TrimSpace(rateBadge(c.info[choice]))
	if badge != "" && ansi.StringWidth(badge)+12 < w {
		return rankedLabel(prefix, name, " · "+parent, c.rank[choice], w-1-ansi.StringWidth(badge)) + " " + badge
	}
	return rankedLabel(prefix, name, " · "+parent, c.rank[choice], w)
}

func rankedLabel(prefix, name, suffix string, rank toneRank, w int) string {
	if full := prefix + name + suffix; !rank.duplicate && ansi.StringWidth(full) <= w {
		return full
	}
	// Keep variants at the end of a long name visible. A scan rank
	// distinguishes even identical suffixes in similarly named folders.
	if rank.number > 0 {
		prefix += fmt.Sprintf("#%d ", rank.number)
	}
	room := w - ansi.StringWidth(prefix)
	if n := ansi.StringWidth(name); n > room {
		head := ansi.Truncate(name, room/3, "")
		name = head + ansi.TruncateLeft(name, n-room+ansi.StringWidth(head)+2, "…")
	}
	return prefix + name
}

func (p panel) replacesCab() bool {
	c := p.chooser
	return c.editing != "Search" && c.hasCab && !c.cab && c.stage == "" && p.height >= 11
}

func (p panel) showsKeep() bool {
	c := p.chooser
	return c.editing != "Search" && !c.cab && c.stage == "" && !c.rig && p.amp.Audition.Hash != "" && !c.scanning && !c.loading && !p.take.Busy()
}

func (p panel) choicePageSize() int {
	// Title and loaded tone, then the same optional rows as the list view.
	rows := 2 + len(p.chooserAlerts(p.contentWidth()))
	if p.replacesCab() {
		rows++
	}
	c := p.chooser
	switch {
	case c.editing == "Search":
		rows = max(3, rows)
	case c.cab || c.pedalHint() != "":
		rows += 2
	default:
		rows++
	}
	if p.showsKeep() {
		rows++
	}
	return max(1, p.height-rows-3) // status and two key rows
}

func (p panel) chooserLines(w int, state string) []string {
	c := p.chooser
	if c.removeAt > 0 {
		return p.removeLines(state)
	}
	if c.bypass != nil {
		return p.pickerLines(w, state)
	}
	if c.saveRig {
		return p.saveRigLines(w, state)
	}
	if p.demoTick != nil {
		return p.demoChoiceLines(w, state)
	}
	current := cleanLabel(p.name)
	if !p.hasEffects {
		current = "Dry"
	}
	title := "Tones  " + state
	if c.cab {
		title = "CAB IR  " + state
	} else if c.stage != "" {
		title = strings.ToUpper(string(c.stage)) + " NAM  " + state
	}
	if c.editing == "" && p.pendingInput == nil {
		title += "  m Mute"
	}
	if p.hasEffects && p.controls.Bypassed() {
		title += "  Bypass"
	}
	loaded := "Loaded: " + current
	if p.ampUnsaved() {
		loaded = "Loaded: * " + current
		if !c.cab && c.stage == "" && c.tab != tabEdit {
			if w >= 54 {
				suffix := " · " + unsavedLoadWarning
				loaded = ansi.Truncate(loaded, w-ansi.StringWidth(suffix), "…") + suffix
			} else {
				loaded = unsavedLoadWarning
			}
		}
	}
	lines := []string{title, loaded}
	searching := c.editing == "Search"
	if p.replacesCab() {
		lines = append(lines, "Replaces current Cab: "+p.cabName())
	}
	alerts := p.chooserAlerts(w)
	lines = append(lines, alerts...)
	if p.amp != nil && p.amp.Disabled != "" {
		return append(lines, "Switching unavailable", p.amp.Disabled, "Restart with fretty tui", "without these options", "Esc Back")
	}
	if p.pendingInput != nil {
		if p.take.Active || p.take.Preparing {
			return append(lines, "m stops REC to type", "Enter / Esc Cancel · Esc then v")
		}
		if c.tab == tabGet {
			return append(lines, "m Mute for Select", "Enter / Esc Cancel")
		}
		return append(lines, "m Mute before typing", "Enter / Esc Cancel")
	}
	if c.get != nil {
		return c.get.getLines(w, p.height)
	}
	if c.keep != nil {
		return c.keepLines(w, p.height)
	}
	if c.details != nil {
		details := (&browser{details: c.details}).detailLines(title, w, p.height-len(alerts))
		return append(append([]string{details[0]}, alerts...), details[1:]...)
	}
	tabs := toneTabs
	tabs[c.tab] = accent.Render("[" + tabs[c.tab] + "]")
	if searching {
		// Keep three header rows so the field and page size stay fixed.
		if len(lines) == 2 {
			lines = append(lines, "Match all words in any order")
		}
	} else if c.stage != "" {
		target := c.pedalPosition()
		if c.stage == ampStage {
			target = "Add amp"
		}
		if len(c.namTargets) > 0 && !c.addPedal {
			i := c.namTargets[c.namRow]
			name := cleanLabel(filepath.Base(p.switchBlocks()[i].File))
			if c.stage == pedalStage {
				amp, _ := p.pedalTargets()
				target = pedalLabel(i, amp, name)
			} else {
				target = fmt.Sprintf("%s #%d · %s", c.stage, i+1, name)
			}
			if len(c.namTargets) > 1 {
				target = "Tab · " + target
			}
		}
		lines = append(lines, target)
		if hint := c.pedalHint(); hint != "" {
			lines = append(lines, hint)
		}
	} else if c.cab {
		lines = append(lines, "Cab: "+p.cabName(), "Check NAM for a built-in cabinet")
	} else {
		lines = append(lines, strings.Join(tabs[:], " ")+"  Tab")
	}
	switch c.tab {
	case tabAI:
		if p.take.Busy() {
			return append(lines, "Stop recording and wait for save", "Esc Back")
		}
		return p.aiLines(lines, w)
	case tabGet:
		if p.take.Busy() {
			return append(lines, "https://www.tone3000.com", "Stop recording and wait for save", "Esc Back")
		}
		if c.rig {
			return append(lines, "https://www.tone3000.com", "Download one .nam · Check terms", "Try muted without copying", "Use fretty tui for local trials", "Esc Back")
		}
		if c.scanning {
			return append(lines, "https://www.tone3000.com", "Scanning…", "Esc Back")
		}
		if p.amp.tone3000Fixture != nil {
			return append(lines, "https://www.tone3000.com", "Download one .nam · Check terms", "Try muted without copying", "Fixture · Select in browser", "1 Clean  2 Crunch  3 High Gain", "Enter Open local .nam…  Esc Back")
		}
		return p.downloadLines(append(lines, "https://www.tone3000.com"), w)
	case tabEdit:
		if p.take.Busy() {
			return append(lines, p.blockedHint())
		}
		if p.take.Err == nil {
			lines = append(lines, "Example · Input → Gate → Head NAM", "→ Cab IR → EQ → Output")
		}
		if !c.rig {
			return append(lines, "No Rig Library in this session", "fretty tui --library", "Esc Back")
		}
		return append(lines, "Edit stages in Rig Library", "F8 Signal flow · Advanced editing", "Enter Open muted  Esc Back")
	}
	if c.editing == "Path" {
		if c.pathHint != "" {
			lines = append(lines, c.pathHint)
		} else if c.stage == ampStage {
			lines = append(lines, "Choose an amp .nam")
		} else if c.stage == pedalStage {
			lines = append(lines, "Choose a pedal .nam")
		} else if !c.cab {
			lines = append(lines, "Cabinet unknown · no IR added")
		} else {
			lines = append(lines, "48 kHz WAV · up to 4096 samples")
		}
		return append(lines, c.editing, c.input.view(c.text, w), "Enter Load muted  Esc Cancel")
	}
	status := "Cabinet unknown · no IR added"
	if c.stage == ampStage {
		status = "Keep pedal, Cab and settings · check built-in cab"
	} else if c.stage == pedalStage {
		status = "Select a pedal capture · all NAMs shown"
	} else if c.cab {
		status = "48 kHz WAV · up to 4096 samples"
	} else if e := c.info[c.selected]; e.Kind == "rig" {
		status = fmt.Sprintf("Rig · saved gains IN %+d OUT %+d dB", e.InputDB, e.OutputDB)
	} else if e, ok := c.info[c.selected]; ok {
		status = "NAM Capture · " + assetRole(e) + " · no IR added"
	}
	count := fmt.Sprintf("%d/%d", c.matches, len(c.entries))
	switch {
	case searching:
		if c.scanning {
			count = "Scanning..."
		}
		prefix := "Search " + count + "  "
		status = prefix + c.input.view(c.text, max(1, w-len(prefix)))
	case c.scanning || c.loading:
		status = c.wait.View() + " " + c.status
	case c.status != "":
		status = c.status
	case c.folder != "":
		status = c.folder
	case c.query == "" && c.info[c.selected].Kind == "nam" && c.info[c.selected].SampleRate != 48000:
		status = rateHint(c.info[c.selected])
	case c.query != "":
		status = "Search " + count + "  " + cleanLabel(c.query)
		if c.matches == 0 {
			status = "No matches · / Search  " + cleanLabel(c.query)
		}
	}
	if p.showsKeep() {
		lines = append(lines, "k Keep in My Tones · current NAM")
	}
	lines = append(lines, status)
	if !searching && c.scanned && c.tab == tabMine && c.stage == "" && !c.rig && !c.cab && c.folder == "model_dir unset" && c.status == "" && c.query == "" && len(c.entries) == 0 && !p.take.Busy() {
		tips := []string{"Find config: fretty config paths", `Above [audio]: model_dir = "models"`, "Create models beside the config", "Restart tui after changing config"}
		room := max(0, p.height-len(lines)-len(c.visible)-2)
		lines = append(lines, tips[:min(room, len(tips))]...)
	}
	n := min(p.choicePageSize(), len(c.visible), p.height-len(lines)-2)
	if n > 0 {
		width := w
		if w >= minPaneWidth {
			width = (w - 3) / 2
		}
		cursor := slices.Index(c.visible, c.selected)
		list := c.list
		if searching {
			// Only build rows for the current page while the filter is changing.
			start := max(0, cursor) / n * n
			list.reset(c.visible[start:min(start+n, c.matches)])
			cursor -= start
		}
		left := list.lines(cursor, width, n, c.toneLabel)
		if width < w && len(c.selected.hash) == 64 {
			e := c.info[c.selected]
			right := []string{"Selected NAM Capture", cleanLabel(filepath.Base(c.selected.path)), "Role " + assetRole(e), cleanLabel(filepath.Dir(c.selected.path)), "SHA256", c.selected.hash[:32], c.selected.hash[32:], "Author " + known(e.Author), "Source " + known(e.Source), "Terms " + known(e.License)}
			if e.Kind == "rig" {
				right = []string{"Selected Rig", cleanLabel(e.Name), cleanLabel(filepath.Base(e.Path)), cleanLabel(filepath.Dir(e.Path)), "Stages"}
				for i, b := range e.Stages {
					right = append(right, fmt.Sprintf("%d %-4s %s %s", i+1, branchLabel(b.Branch), strings.ToUpper(b.Kind), cleanLabel(filepath.Base(b.Path))))
				}
			} else if c.cab {
				right[0] = "Selected Cab IR"
				right[2] = "48 kHz WAV · mono or stereo"
			} else if e.Kind == "nam" {
				right[2] = rateHint(e) + " · " + right[2]
			}
			if p.amp != nil && w >= wideBody && p.height >= 20 {
				current := p.amp.ModelFile
				switch {
				case c.cab:
					current = p.amp.CabFile
					if c.cabIndex >= 0 && p.rig != nil && c.cabIndex < len(p.rig.Blocks) {
						current = p.rig.Blocks[c.cabIndex].File
					}
				case e.Kind == "rig":
					current = p.rigSource.RigPath
				case c.stage != "":
					current = ""
					if !c.addPedal && c.namRow >= 0 && c.namRow < len(c.namTargets) {
						if i := c.namTargets[c.namRow]; i >= 0 && i < len(p.switchBlocks()) {
							current = p.switchBlocks()[i].File
						}
					}
				}
				if current != "" {
					label := "Current: " + cleanLabel(filepath.Base(current))
					if current == e.Path {
						label = "Same file as loaded"
					}
					right = slices.Insert(right, 3, label)
				}
			}
			if rows := min(p.height-len(lines)-2, len(right)); len(left) < rows {
				left = append(left, make([]string, rows-len(left))...)
			}
			left = joinPanes(left, right, width, w-width-3)
		}
		lines = append(lines, left...)
	}
	if searching {
		if !c.scanning && c.matches == 0 {
			lines = append(lines, "No matches")
		}
		lines = append(lines, make([]string, max(0, p.height-len(lines)-2))...)
		help := "↑↓ Select  PgUp/PgDn  Ctrl+U Clear"
		if w >= 52 {
			help += "  !word Exclude"
		}
		return append(lines, help, strong.Render("Enter Apply filter  Esc Cancel"))
	}
	if c.loading || c.scanning {
		return append(lines, "Esc Cancel")
	}
	action := "Load muted"
	switch {
	case c.rig:
		action = "Choose stage"
	case c.selected == removeCab || c.selected == removePedal:
		action = "Remove muted"
	case (c.selected == localNAM || c.selected == localCab) && !p.muted:
		action = ""
	case c.selected == localNAM || c.selected == localCab:
		action = "Type path"
	case c.stage == ampStage && len(c.namTargets) == 0:
		action = "Add muted"
	case c.stage == ampStage || c.stage == pedalStage && !c.addPedal && len(c.namTargets) > 0:
		action = "Replace muted"
	}
	back := binding("Esc", "Back")
	footer := shortHelp(back)
	if action == "" {
		footer = shortHelp(binding("m", "Mute before typing"), back)
	} else if c.selected.path != "" {
		footer = shortHelp(binding("Enter", action), back)
	}
	if p.take.Busy() {
		footer = p.blockedHint()
	}
	if room := p.height - len(lines) - 2; room > 0 {
		lines = append(lines, make([]string, room-1)...)
		lines = append(lines, section("KEYS", w))
	}
	info := ""
	if _, ok := c.info[c.selected]; ok && !p.take.Busy() {
		info = "  a Info"
	}
	rigs := ""
	if c.hasRigs {
		rigs = "  r Rigs"
	}
	help := "↑↓ Select" + rigs + "  / Search  F5 Rescan" + info
	if ansi.StringWidth(help) > w {
		help = "↑↓" + rigs + " / Search  F5 Scan" + info
	}
	if !c.cab && !c.rig && c.stage == "" && c.tab == tabMine && c.query == "" && len(c.entries) == 0 && c.scanned && !p.take.Busy() {
		help = "↑↓  Tab twice → Get NAM  F5 Rescan"
	}
	if c.history != nil && len(c.entries) > 0 {
		extra := "  f ★  s " + toneOrders[c.history.order]
		if ansi.StringWidth(help+extra) <= w {
			help += extra
		}
	}
	lines = append(lines, help)
	return append(lines, strong.Render(footer))
}

func (p panel) canEditAmp() bool {
	return p.amp != nil && p.amp.Disabled == "" && p.page == 0 && !p.menuOpen && p.canNavigate()
}

func (p panel) canChooseCab() bool {
	return p.canEditAmp() && (p.rig != nil || p.amp.PrepareCab != nil && p.amp.ModelFile != "")
}

func (p panel) nextCab(after, step int) int {
	blocks := p.rig.Blocks
	if after < 0 {
		step = 1
	}
	for n := range blocks {
		i := (after + len(blocks) + step*(1+n)) % len(blocks)
		b := blocks[i]
		if switchKind(b) == cabSwitch {
			return i
		}
	}
	return -1
}

func (p panel) cabName() string {
	if p.rig != nil {
		i := p.chooser.cabIndex
		if i < 0 {
			return "None"
		}
		name := cleanLabel(filepath.Base(p.rig.Blocks[i].File))
		if p.nextCab(i, 1) != i {
			return fmt.Sprintf("Tab · #%d %s", i+1, name)
		}
		return name
	}
	if p.amp.CabFile == "" {
		return "None"
	}
	return cleanLabel(filepath.Base(p.amp.CabFile))
}

func (p panel) pedalTargets() (int, []int) {
	if p.rig != nil {
		return library.PedalTargets(p.rig.Blocks)
	}
	return library.PedalTargets(p.amp.Blocks)
}

func (p panel) canChoosePedal() bool {
	if !p.canEditAmp() {
		return false
	}
	amp, _ := p.pedalTargets()
	return amp >= 0
}

func (p panel) hasAmpEditor() bool {
	if p.demoTick != nil {
		return !p.demoNAM
	}
	return p.amp != nil && p.amp.Disabled == "" && (p.rig != nil || len(library.AmpTargets(p.amp.Blocks)) > 0)
}

func (p panel) canSwapAmp() bool {
	return p.page == 0 && !p.menuOpen && p.canNavigate() && p.hasAmpEditor()
}
