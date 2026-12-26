package dsp

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
)

type Block struct {
	// Preserve proposal path and metadata restrictions across saves and recovery.
	ToneAsset bool     `json:"tone_asset,omitzero"`
	SHA256    string   `json:"sha256,omitempty"`
	Author    string   `json:"author,omitempty"`
	Source    string   `json:"source,omitempty"`
	License   string   `json:"license,omitempty"`
	Tags      []string `json:"tags,omitempty"`

	AmpGain        AmpGain `json:"amp_gain,omitzero"`
	EQ             EQ      `json:"eq,omitzero"`
	Normalize      bool    `json:"normalize"`
	Calibrate      bool    `json:"calibrate,omitzero"`
	SendCalibrated bool    `json:"send_calibrated,omitzero"`
	ID             string  `json:"id"`
	Branch         string  `json:"branch,omitempty"`
	Kind           string  `json:"kind"`
	Role           string  `json:"role"`
	File           string  `json:"file"`
	Size           string  `json:"size,omitempty"`
	InDB           int     `json:"in_db"`
	OutDB          int     `json:"out_db"`
	Mix            float32 `json:"mix"`
	Bypass         bool    `json:"bypass"`
}

func (b Block) IsAmp() bool {
	if b.Kind != "nam" {
		return false
	}
	switch b.Role {
	case "", "unknown", "amp_head", "amp_cab", "preamp", "power_amp":
		return true
	}
	return false
}

func (b Block) ValidAmpGain() bool {
	return b.AmpGain == (AmpGain{}) || b.IsAmp() && b.AmpGain.Valid()
}

type Rig struct {
	FX        FX       `json:"fx,omitzero"`
	Pitch     Pitch    `json:"pitch,omitzero"`
	Mixer     *Mixer   `json:"mixer,omitempty"`
	Gate      Gate     `json:"gate"`
	Master    Master   `json:"master"`
	FullScale *float64 `json:"-"`
	Blocks    []Block  `json:"blocks"`
}

// SplitIndex returns the shared prefix length. Within each branch the
// original block order and edit indices are preserved.
func (r Rig) SplitIndex() (int, error) {
	split := len(r.Blocks)
	var left, right, merged bool
	for i, b := range r.Blocks {
		switch b.Branch {
		case "":
			if left || right {
				return 0, fmt.Errorf("%q: set branch to post for a shared stage after a split", b.ID)
			}
			continue
		case "left", "right":
			if merged {
				return 0, fmt.Errorf("%q: cannot split again after merging", b.ID)
			}
			left = left || b.Branch == "left"
			right = right || b.Branch == "right"
		case "post":
			if !left || !right {
				return 0, fmt.Errorf("%q: both left and right are required before post", b.ID)
			}
			merged = true
		default:
			return 0, fmt.Errorf("%q: set branch to left, right or post", b.ID)
		}
		split = min(split, i)
	}
	if left != right {
		return 0, fmt.Errorf("A split requires both left and right branches")
	}
	if r.Mixer != nil {
		if !left {
			return 0, fmt.Errorf("Mixer requires a split Rig")
		}
		if err := r.Mixer.validate(); err != nil {
			return 0, err
		}
	}
	return split, nil
}

// Every output receiving a calibrated send must have a downstream NAM.
func (r Rig) hasReceiver(index int) bool {
	branch := r.Blocks[index].Branch
	var left, right bool
	for _, later := range r.Blocks[index+1:] {
		if later.Kind != "nam" {
			continue
		}
		if later.Branch == branch || later.Branch == "post" {
			return true
		}
		left = left || later.Branch == "left"
		right = right || later.Branch == "right"
	}
	return branch == "" && left && right
}

type stage struct {
	ramp    stageRamp
	cabWait int
	merged  bool
	second  *irChannel
	right   bool
	active  bool

	model      namProcessor
	resampler  resampledNAM
	ir         *fir
	pre, post  equalizer
	correction float32
	input      float32
}

// Each IR after the merge needs independent right-channel history.
type irChannel struct {
	ir        *fir
	pre, post equalizer
}

type rightChannel struct {
	master  equalizer
	scratch [512]float32 // right output for mono-only callers
}

type chain struct {
	fx                   fxState
	tempo                int
	practice             PracticeTempo
	dryFX                bool
	bypassDelay          laneState
	muted                bool
	pitch                *shifter
	pitchStarted         bool
	pitchFade, pitchWait int
	mixer                *branchMixer
	right                rightChannel
	stereoPost           bool
	stereoIR             bool
	splitAt              int
	gate                 gateSwitch
	master               equalizer
	stages               []stage
	dry                  [512]float32
}

// DirectAssetPath rejects symbolic links in the file or its parent directories.
func DirectAssetPath(path string) bool {
	resolved, err := filepath.EvalSymlinks(path)
	return err == nil && resolved == filepath.Clean(path)
}

// ReadAsset checks the same bytes that will be decoded, including bypassed stages.
func (b Block) ReadAsset() ([]byte, string, error) {
	if b.ToneAsset && b.SHA256 == "" {
		return nil, "", errors.New("Missing proposal asset SHA256")
	}
	if b.ToneAsset && !DirectAssetPath(b.File) {
		return nil, "", errors.New("Cannot verify proposal asset path")
	}
	var data []byte
	var err error
	switch b.Kind {
	case "nam":
		data, err = readNAM(b.File)
	case "ir":
		data, err = readAsset(b.File, 1<<20, fmt.Errorf("IR exceeds 1 MiB"))
	default:
		return nil, "", fmt.Errorf("Set kind to nam or ir")
	}
	if err != nil {
		return nil, "", err
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	if b.SHA256 != "" && !strings.EqualFold(b.SHA256, digest) {
		return nil, "", fmt.Errorf("Changed (SHA256 mismatch): %q", b.File)
	}
	return data, digest, nil
}

// ReadBlockAsset uses the same zero-based index as the editor. Put the
// location and cause before unbounded IDs and paths for narrow displays.
func (r Rig) ReadBlockAsset(i int) ([]byte, string, error) {
	if i < 0 || i >= len(r.Blocks) {
		return nil, "", fmt.Errorf("Stage index out of range: %d", i)
	}
	b := r.Blocks[i]
	data, hash, err := b.ReadAsset()
	if err != nil {
		var pathErr *fs.PathError
		switch {
		case errors.Is(err, fs.ErrNotExist):
			err = fmt.Errorf("Not found %q: %w", filepath.Base(b.File), err)
		case errors.Is(err, fs.ErrPermission):
			err = fmt.Errorf("Permission denied: %w", err)
		case errors.As(err, &pathErr):
			err = fmt.Errorf("Load failed (%v): %w", pathErr.Err, err)
		}
		if b.Kind != "nam" && b.Kind != "ir" {
			return nil, "", fmt.Errorf("Stage %d %w (ID %q)", i+1, err, b.ID)
		}
		return nil, "", fmt.Errorf("Stage %d %s %w (ID %q)", i+1, strings.ToUpper(b.Kind), err, b.ID)
	}
	return data, hash, nil
}

func (r Rig) Prepare() (*Mono, error) { return new(RigBuilder).Prepare(r) }

// Prepare2x builds a private candidate. Playback requires a separate budget check.
func (r Rig) Prepare2x() (*Mono, error) { return new(RigBuilder).Prepare2x(r) }

// PrepareFactor builds a candidate off the audio thread. Measure before playback.
func (builder *RigBuilder) PrepareFactor(r Rig, factor int) (*Mono, error) {
	if factor != 1 && factor != 2 && factor != 4 {
		return nil, fmt.Errorf("unsupported NAM factor %d", factor)
	}
	return builder.prepare(r, factor)
}

func (builder *RigBuilder) prepare(r Rig, factor int) (*Mono, error) {
	var left, right int
	if len(r.Blocks) < 1 || len(r.Blocks) > 8 {
		return nil, fmt.Errorf("Specify 1 to 8 blocks")
	}
	split, err := r.SplitIndex()
	if err != nil {
		return nil, err
	}
	if err := r.Pitch.Validate(); err != nil {
		return nil, err
	}
	c := &chain{splitAt: split}
	var probe *chain
	if r.Mixer != nil && r.Mixer.ShouldAlign() {
		probe = &chain{}
	}
	remaining := partitionBudget
	seen := map[string]bool{}
	e := Edit{FX: r.FX, Pitch: r.Pitch, Gate: r.Gate, Master: r.Master}
	if e.Gate == (Gate{}) {
		e.Gate = DefaultGate()
	}

	mono := &Mono{chain: c, dryGain: 1}
	for index, b := range r.Blocks {
		if b.ID == "" || seen[b.ID] {
			return nil, fmt.Errorf("Block ID %q is empty or duplicated", b.ID)
		}
		seen[b.ID] = true
		if b.EQ == (EQ{}) {
			b.EQ = DefaultEQ()
		}
		if !b.ValidAmpGain() {
			return nil, fmt.Errorf("Invalid amp gain on stage %d", index+1)
		}
		e.Blocks[index] = BlockEdit{b.AmpGain, b.InDB, b.OutDB, b.Mix, b.Bypass, b.EQ}
		s := stage{right: b.Branch == "right", merged: b.Branch == "post"}
		var info NAMInfo
		data, hash, err := r.ReadBlockAsset(index)
		if err != nil {
			return nil, err
		}
		var src *namSource
		size := b.Size
		switch b.Kind {
		case "nam":
			if size == "" {
				size = "default"
			}
			src, err = builder.source(data, hash)
			if err != nil {
				return nil, fmt.Errorf("%q: %w", b.ID, err)
			}
			m, err := src.build(size)
			if err != nil {
				return nil, fmt.Errorf("%q: %w", b.ID, err)
			}
			s.model = m.model
			info = m.info
			if mono.backend == "" {
				mono.backend = info.Backend
			} else if mono.backend != info.Backend {
				mono.backend = "Mixed"
			}
			// Only the first serial NAM sees the interface reference. Do not
			// reinterpret a manual stage trim or an explicit correction.
			if index == 0 && b.Branch == "" && !b.Calibrate {
				mono.autoReference = info.InputLevelDBu
			}
			if len(r.Blocks) == 1 {
				mono.info = info
			}
		case "ir":
			if b.Size != "" {
				return nil, fmt.Errorf("%q: remove size from the IR stage", b.ID)
			}
			limit := b.irLimit()
			build := newFIR
			taps, err := decodeWave(data, limit)
			if err != nil {
				return nil, fmt.Errorf("%q: %w", b.ID, err)
			}
			if limit == maxRoomTaps {
				// Finish after reserving all required room histories.
				build = func(t []float32) *fir { return &fir{taps: t} }
				channels := len(taps)
				if s.merged {
					channels = 2
				}
				remaining -= channels * partitionBytes(len(taps[0]))
				if remaining < 0 {
					return nil, fmt.Errorf("%q: Room / Reverb IR exceeds the 8 MiB Rig memory limit", b.ID)
				}
			}
			if b.IsCabIR() {
				s.cabWait = cabWait(taps)
			}
			s.ir = build(taps[0])
			if s.merged {
				// One set of mono taps may be shared, never the FIR history.
				s.second = &irChannel{ir: build(taps[len(taps)-1])}
			} else if len(taps) == 2 {
				if split < len(r.Blocks) {
					return nil, fmt.Errorf("%q: use a mono IR before the merge", b.ID)
				}
				if index != len(r.Blocks)-1 {
					return nil, fmt.Errorf("%q: move the stereo IR to the final stage", b.ID)
				}
				s.second = &irChannel{ir: build(taps[1])}
			}
			if len(taps) == 2 {
				c.stereoIR = true
			}
		default:
			return nil, fmt.Errorf("%q: set kind to nam or ir", b.ID)
		}
		if b.SendCalibrated && !r.hasReceiver(index) {
			return nil, fmt.Errorf("%q: each output path needs a downstream NAM", b.ID)
		}
		adj, err := b.correction(info, r.FullScale)
		if err != nil {
			return nil, fmt.Errorf("%q: %w", b.ID, err)
		}
		mono.corrections[index] = adj
		s.input, s.correction = float32(linear(adj.Input)), float32(linear(adj.Output))
		if probe != nil && index >= split && !s.merged {
			if !b.Bypass && b.Kind == "ir" && (b.Role == "room" || b.Role == "reverb") {
				probe = nil // The bounded probe cannot measure a long reverb tail.
			} else if err := probe.addProbeStage(s, src, size, b.Bypass); err != nil {
				return nil, fmt.Errorf("%q: Align: %w", b.ID, err)
			}
		}
		// Align measures asset lag at 1x. Account for the fixed delay separately.
		if factor > 1 && s.model != nil {
			models := make([]namProcessor, factor)
			models[0] = s.model
			for k := 1; k < factor; k++ {
				next, err := src.build(size)
				if err != nil {
					return nil, fmt.Errorf("%q: %w", b.ID, err)
				}
				if next.info.Backend != info.Backend {
					return nil, fmt.Errorf("%q: NAM backend changed across phases", b.ID)
				}
				models[k] = next.model
			}
			if factor == 2 {
				s.resampler = newDoubleNAM(models[0], models[1], s.merged)
			} else {
				s.resampler = newHighNAM(models, s.merged)
			}
			s.model = s.resampler
			if b.Branch != "right" {
				left += namDelay
			}
			if b.Branch != "left" {
				right += namDelay
			}
		}
		c.stages = append(c.stages, s)
	}
	p, err := e.compile(len(r.Blocks))
	if err != nil {
		return nil, err
	}
	if max(left, right) > 0 {
		mono.factor = factor
		mono.oversampleDelay = max(left, right)
		c.bypassDelay.delay = make([]float32, mono.oversampleDelay)
	}
	if r.Mixer != nil || left != right {
		mix := DefaultMixer()
		if r.Mixer != nil {
			mix = *r.Mixer
		}
		mix.Left.DelaySamples += max(0, right-left)
		mix.Right.DelaySamples += max(0, left-right)
		lag := 0
		if probe != nil {
			lag = probe.measureLag(p, split)
		}
		c.mixer = mix.prepare(lag)
	}
	remaining = c.partitionRooms(r.Blocks, remaining)
	c.partitionCabs(remaining)
	if first := r.Blocks[0]; first.Kind == "nam" && first.Branch == "" {
		p.trim = initialTrim(mono.autoReference, first.Calibrate)
	}
	p.prepareFX(nil)
	p.shift = r.Pitch.prepare()
	for i, b := range r.Blocks {
		p.amps[i] = b.IsAmp()
	}
	mono.effects.Store(p)
	return mono, nil
}

func (m *Mono) wet(x, right []float32, p *plan) bool {
	if m.chain == nil {
		m.model.Process(x, x)
		return true
	}
	m.chain.tempo = m.DelayTempo()
	m.chain.fx.peak = 0
	for len(x) > 0 {
		n := min(len(x), 512)
		var r []float32
		if right != nil {
			r, right = right[:n], right[n:]
		}
		if !m.chain.process(x[:n], r, p) {
			return false
		}
		x = x[n:]
		if t := &m.chain.practice; len(x) > 0 && t.ChangeAt > 0 {
			t.ChangeAt -= n
			if t.ChangeAt <= 0 {
				*t = PracticeTempo{BPM100: t.Next100}
			}
		}
	}
	if peak := m.chain.fx.peak; peak > 0 {
		m.publishReduction(peak)
	}
	return true
}

// Drop queued audio once per mute, even if the next block is audible.
// NAM continues to advance normally, with silence for actual muted frames.
func (c *chain) resetHistory(p *plan) {
	if b := c.mixer; b != nil {
		b.left.filled, b.right.filled = 0, 0
	}
	for i := range c.stages {
		c.stages[i].resetFilters()
	}
	c.master.muteMaster(p)
	c.right.master.muteMaster(p)
	c.resetOversampling()
	c.resetPitch()
	c.fx = fxState{}
}

func (c *chain) process(left, right []float32, p *plan) bool {
	c.gate.apply(left, c.dry[:len(left)], p.gate, p.Gate.Enabled)
	if !c.applyPitch(left, p.shift) {
		return false
	}
	d := p.FX.Delay
	taps := c.practice.taps(d, c.tempo)
	liveTaps := c.fx.live || c.fx.refill
	if c.muted || c.dryFX {
		// Full dry bypass discards echoes. On return, refill taps like
		// a live activation without changing compressor startup.
		c.fx = fxState{refill: c.dryFX && !c.muted}
	} else {
		levels := &c.fx.levels
		if p.FX.Compressor.Enabled {
			levels.Compressor.Input = blockPeak(levels.Compressor.Input, left)
		}
		c.fx.compress(left, p.FX.Compressor.Enabled, p.comp)
		if p.FX.Compressor.Enabled {
			levels.Compressor.Output = blockPeak(levels.Compressor.Output, left)
		}
		if !taps.metered(&c.fx.pre, left, p.buffers.pre, d, d.Enabled && d.Pre, liveTaps, &levels.Delay) {
			return false
		}
	}
	mixer := c.mixer
	for i := range c.stages {
		s, b, a := &c.stages[i], &p.Blocks[i], &p.params[i]
		if mixer != nil && s.merged {
			if !mixer.process(left, right) {
				return false
			}
			mixer = nil
		}
		if i == c.splitAt {
			copy(right, left)
		}
		x := left
		if s.right {
			x = right
		}
		n := s.wetFrames(len(x), b, a.fadeBypass && !c.muted)
		if s.resampler != nil {
			s.resampler.alignDry(x, right, c.dry[:len(x)], n)
		}
		if n > 0 {
			r := right
			if r != nil {
				r = r[:n]
			}
			if !s.processWet(x[:n], r, c.dry[:n], b, a, c.muted) {
				return false
			}
		}
		if b.Bypass && s.ramp.dry == fadeSamples {
			tail := x[n:]
			if s.second != nil && !s.merged {
				copy(right[n:], tail)
			}
			if !s.bypass(c.dry[:len(tail)]) {
				return false
			}
		}
	}
	if mixer != nil && !mixer.process(left, right) {
		return false
	}
	// Serial rigs stay mono through the final stage. Once either post
	// effect is prepared, maintain both histories even at Width zero so
	// live edits cannot lose an existing repeat or restart master EQ.
	if c.splitAt == len(c.stages) && !c.stereoIR && right != nil {
		if !c.stereoPost {
			if p.buffers.chorus[0] == nil && p.buffers.post[0] == nil {
				c.fx.live = !c.muted && !c.dryFX
				if !c.master.process(left, &p.master) {
					return false
				}
				copy(right, left)
				return true
			}
			c.right.master = c.master
			c.stereoPost = true
		}
		copy(right, left)
	}
	if !c.muted && !c.dryFX {
		for i, x := range [2][]float32{left, right} {
			if x == nil {
				break
			}
			levels := &c.fx.levels
			if p.FX.Chorus.Enabled {
				levels.Chorus.Input = blockPeak(levels.Chorus.Input, x)
			}
			c.fx.chorus[i].process(x, p.buffers.chorus[i], p.FX.Chorus, liveTaps, i == 1)
			if p.FX.Chorus.Enabled {
				levels.Chorus.Output = blockPeak(levels.Chorus.Output, x)
			}
			if !taps.metered(&c.fx.post[i], x, p.buffers.post[i], d, d.Enabled && !d.Pre, liveTaps, &levels.Delay) {
				return false
			}
		}
		c.fx.live = true
	}
	return c.master.process(left, &p.master) && (right == nil || c.right.master.process(right, &p.master))
}

func (s *stage) processWet(x, right, dry []float32, b *BlockEdit, a *blockParams, muted bool) bool {
	ramp := &s.ramp
	ramp.set(a, b.Mix, s.active && !muted)
	s.active = true
	if s.merged && s.second != nil {
		// Finish R before reusing the dry scratch for L.
		if ramp.needsDry() {
			copy(dry, right)
		}
		other := *ramp
		if !other.in.scale(right, s.input) || !s.second.pre.process(right, &a.pre) {
			return false
		}
		s.second.ir.process(right)
		if !finishStage(right, dry, nil, &s.second.post, a, &other, s.correction) {
			return false
		}
	}
	if s.resampler == nil && ramp.needsDry() {
		copy(dry, x)
	}
	var monoRight []float32
	if s.merged && s.model != nil {
		// Average once before mono processing. Keep R intact for dry Mix.
		monoRight = right
		if s.resampler == nil {
			for j, l := range x {
				x[j] = float32((float64(l) + float64(right[j])) * .5)
			}
		}
	}
	if !ramp.in.scale(x, s.input) || !s.pre.process(x, &a.pre) {
		return false
	}
	if s.second != nil && !s.merged {
		// Serial stereo cab: pre-EQ and dry signal are shared.
		copy(right, x)
		other := *ramp
		s.second.ir.process(right)
		if !finishStage(right, dry, nil, &s.second.post, a, &other, s.correction) {
			return false
		}
	}
	if s.ir != nil {
		s.ir.process(x)
	} else {
		// Leave automatic trim, pre-EQ history and the dry side of Mix alone.
		if !ramp.drive.scale(x, 1) {
			return false
		}
		s.model.Process(x, x)
		if !ramp.wetTrim.scale(x, 1) {
			return false
		}
	}
	return finishStage(x, dry, monoRight, &s.post, a, ramp, s.correction)
}

func finishStage(x, dry, monoRight []float32, post *equalizer, a *blockParams, ramp *stageRamp, correction float32) bool {
	if !scale(x, correction) || !post.process(x, &a.post) {
		return false
	}
	for j, v := range x {
		if !finite(v) {
			return false
		}
		mix, out, bypass := ramp.nextMix(), ramp.out.next(), ramp.nextDry()
		if monoRight != nil {
			monoRight[j] = stageOutput(v, monoRight[j], mix, out, bypass)
			if !finite(monoRight[j]) {
				return false
			}
		}
		x[j] = stageOutput(v, dry[j], mix, out, bypass)
		if !finite(x[j]) {
			return false
		}
	}
	return true
}

// Mix includes OUT even at zero wet. Bypass skips the entire stage.
func stageOutput(v, dry, mix, out, bypass float32) float32 {
	if mix != 1 {
		v = v*mix + dry*(1-mix)
	}
	v *= out
	if bypass != 0 {
		v = v*(1-bypass) + dry*bypass
	}
	return v
}

func scale(x []float32, gain float32) bool {
	if gain != 1 {
		for i := range x {
			x[i] *= gain
			if !finite(x[i]) {
				return false
			}
		}
	}
	return true
}
func (c *Controls) Correction(i int) Correction {
	adj := c.corrections[i]
	if i == 0 {
		if p := c.effects.Load(); p != nil && p.Blocks[0].InDB == 0 {
			adj.Input += p.autoDB
		}
	}
	return adj
}

// Clearing only the IR would let the upstream EQ ring back into it.
func (s *stage) resetFilters() {
	s.pre, s.post = equalizer{}, equalizer{}
	if s.ir != nil {
		s.ir.reset()
	}
	if s.second != nil {
		s.second.pre, s.second.post = equalizer{}, equalizer{}
		s.second.ir.reset()
	}
}

// Drop pending FIR and EQ tails when a block leaves the signal path.
// A previously active NAM must keep advancing with silence, even when
// muted. Rebuilding or resetting it in the callback would allocate.
func (s *stage) bypass(scratch []float32) bool {
	if s.active {
		s.active = false
		if d := s.resampler; d != nil {
			// Bypass still needs the continuously delayed dry signal.
			d.resetFilters()
		}
		s.resetFilters()
	}
	if s.model != nil && len(scratch) > 0 {
		clear(scratch)
		s.model.Process(scratch, scratch)
		for _, v := range scratch {
			if !finite(v) {
				return false
			}
		}
	}
	return true
}

// ApplyAutoNAM configures a prepared, stopped processor. Keep this independent
// of saved Rig edits and never apply a capture reference to the dry path.
func (m *Mono) ApplyAutoNAM(device *float64) float64 {
	ref := m.autoReference
	if ref == nil {
		return 0
	}
	p := *m.effects.Load()
	p.trim = trimNoDevice
	var db float64
	if device != nil {
		switch {
		case !(*device >= -40 && *device <= 40 && *ref >= -40 && *ref <= 40):
			p.trim = trimInvalid
		case max(0, *device-*ref)+max(0, m.corrections[0].Output) > 12:
			p.trim = trimLimit
		default:
			p.trim = trimAuto
			db = *device - *ref
		}
	}
	p.setAuto(db)
	m.effects.Store(&p)
	return m.Correction(0).Input
}
