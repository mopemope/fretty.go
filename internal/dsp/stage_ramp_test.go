package dsp

import (
	"math"
	"slices"
	"testing"
)

func TestStageRamp(t *testing.T) {
	// A 0.5 tap makes input, output and dry blend independently observable.
	rig := Rig{Blocks: []Block{cabWave(t, "cab", "cab", []float32{.5})}}
	render := func(step int) []float32 {
		m, err := rig.Prepare()
		if err != nil {
			t.Fatal(err)
		}
		m.SetMuted(false)
		x := make([]float32, 1+3*fadeSamples)
		for i := range x {
			x[i] = .5
		}
		if !m.Process(x[:1], x[:1]) || x[0] != .25 {
			t.Fatal("prime")
		}
		e := m.Settings()
		b := &e.Blocks[0]
		for k := range 3 {
			switch k {
			case 0:
				b.OutDB = -12
			case 1:
				b.InDB = -6
			case 2:
				b.Mix = 0
			}
			if err := m.UpdateEffects(e); err != nil {
				t.Fatal(err)
			}
			start := 1 + k*fadeSamples
			for i := start; i < start+fadeSamples; i += step {
				block := x[i:min(i+step, start+fadeSamples)]
				if !m.Process(block, block) {
					t.Fatal("process")
				}
			}
		}
		return x
	}
	ref := render(512)
	for _, step := range []int{1, 17, 128} {
		if !slices.Equal(ref, render(step)) {
			t.Fatal("split", step)
		}
	}
	for k := range 3 {
		start := 1 + k*fadeSamples
		t.Logf("edit %d first step %.8f", k, ref[start]-ref[start-1])
		for i, v := range ref[start : start+fadeSamples] {
			f := float64(i+1) / fadeSamples
			want := []float64{.25 * linear(-12*f), .25 * linear(-12-6*f), .5 * linear(-12) * (f + (1-f)*.5*linear(-6))}[k]
			// Allow rounding in the float32 coefficients, multiplications and sum.
			if math.Abs(float64(v)-want) > 1e-6 {
				t.Errorf("edit %d frame %d: got %g want %g", k, i, v, want)
				break
			}
		}
	}
}

func TestStageMixUnmuteBeforeCallback(t *testing.T) {
	// Opposite wet and dry signals make these binary fractions exact.
	rig := Rig{Blocks: []Block{cabWave(t, "cab", "cab", []float32{-1})}}
	for _, frames := range []int{64, 0} {
		m, err := rig.Prepare()
		if err != nil {
			t.Fatal(err)
		}
		m.SetMuted(false)
		var src, dst [fadeSamples]float32
		for i := range src {
			src[i] = .5
		}
		if !m.Process(dst[:], src[:]) || dst[0] != -.5 {
			t.Fatal("prime")
		}
		e := m.Settings()
		for _, mix := range []float32{0, .25, 1} {
			m.SetMuted(true)
			e.Blocks[0].Mix = mix
			if err := m.UpdateLiveEffects(e); err != nil {
				t.Fatal(err)
			}
			if frames > 0 && !m.Process(dst[:frames], nil) {
				t.Fatal("muted block")
			}
			m.SetMuted(false)
			// A different live edit must preserve the pending Mix change.
			e.Gate.Threshold--
			if err := m.UpdateEffects(e); err != nil {
				t.Fatal(err)
			}
			if !m.Process(dst[:], src[:]) {
				t.Fatal("resume")
			}
			for i, got := range dst {
				if want := .5 - mix; got != want {
					t.Fatalf("%d muted frames, mix %g, sample %d: got %g want %g", frames, mix, i, got, want)
				}
			}
		}
		e.Blocks[0].Mix = 0
		if err := m.UpdateLiveEffects(e); err != nil {
			t.Fatal(err)
		}
		if !m.Process(dst[:], src[:]) || dst[0] <= -.5 || dst[0] >= 0 || dst[fadeSamples-1] != .5 {
			t.Fatal("live Mix edit did not ramp", dst[0], dst[fadeSamples-1])
		}
	}
}

func TestStageMixMuteAfterLiveEdit(t *testing.T) {
	m, err := (Rig{Blocks: []Block{cabWave(t, "cab", "cab", []float32{-1})}}).Prepare()
	if err != nil {
		t.Fatal(err)
	}
	m.SetMuted(false)
	var x [64]float32
	x[0] = .5
	if !m.Process(x[:], x[:]) || x[0] != -.5 {
		t.Fatal("prime")
	}
	e := m.Settings()
	e.Blocks[0].Mix = 0
	if err := m.UpdateLiveEffects(e); err != nil {
		t.Fatal(err)
	}
	// Mute before the live target reaches the callback. A muted block
	// must settle it even if the ramp never started.
	m.SetMuted(true)
	for range 2 {
		if ok, muted := m.ProcessBlock(x[:], nil); !ok || !muted || x != [64]float32{} {
			t.Fatal("muted block")
		}
	}
	m.SetMuted(false)
	x[0] = .5
	if !m.Process(x[:], x[:]) || x[0] != .5 {
		t.Fatalf("first sample %g want .5", x[0])
	}
}

func TestStageMixRetargetBeforeCallback(t *testing.T) {
	rig := identityRig(t, "left", "right")
	cab := cabWave(t, "cab", "cab", []float32{-1})
	cab.Branch = "post"
	rig.Blocks = append(rig.Blocks, cab)
	var src [fadeSamples]float32
	for i := range src {
		src[i] = .5
	}
	render := func(prime bool, mutedFrames, step int, interrupted bool) [fadeSamples]float32 {
		t.Helper()
		m, err := rig.Prepare()
		if err != nil {
			t.Fatal(err)
		}
		var l, r [fadeSamples]float32
		if prime {
			m.SetMuted(false)
			if !m.Process(l[:1], src[:1]) || l[0] != -.5 {
				t.Fatal("prime")
			}
		}
		setMix := func(mix float32) {
			e := m.Settings()
			e.Blocks[2].Mix = mix
			if err := m.UpdateLiveEffects(e); err != nil {
				t.Fatal(err)
			}
		}
		m.SetMuted(true)
		setMix(.75)
		setMix(0)
		if mutedFrames > 0 && !m.Process(l[:mutedFrames], nil) {
			t.Fatal("muted block")
		}
		play := m.blockPlayback()
		m.SetMuted(false)
		setMix(.25)
		if interrupted {
			// The callback captured mute before the live edit, but now sees
			// the newer plan. Neither channel may start the ramp in silence.
			if ok, muted := m.processStereo(l[:], r[:], src[:], 0, play); !ok || !muted || l != [fadeSamples]float32{} || r != l {
				t.Fatal("interrupted block was not silent")
			}
		}
		for i := 0; i < len(src); i += step {
			end := min(len(src), i+step)
			if ok, muted := m.ProcessStereoGeneration(l[i:end], r[i:end], src[i:end], 0); !ok || muted {
				t.Fatal("resume")
			}
		}
		if l != r {
			t.Fatal("stereo Mix mismatch")
		}
		return l
	}
	ref := render(true, 64, fadeSamples, false)
	rapid := render(true, 0, 17, false)
	fresh := render(false, 0, 17, false)
	for _, frames := range []int{0, 64} {
		if interrupted := render(true, frames, 17, true); interrupted != ref {
			t.Fatalf("%d muted frames before interrupted block: first sample %g want %g", frames, interrupted[0], ref[0])
		}
	}
	for i, got := range rapid {
		// Same float32 rounding allowance as TestStageRamp. Both schedules
		// must match exactly. A fresh stage starts at its current setting.
		want := .5 - .25*float64(i+1)/fadeSamples
		if math.Abs(float64(got)-want) > 1e-6 || got != ref[i] || fresh[i] != .25 {
			t.Fatalf("frame %d: rapid %g, muted block %g, want %g; fresh %g want .25", i, got, ref[i], want, fresh[i])
		}
	}
}

func TestStageRampStereo(t *testing.T) {
	for _, merged := range []bool{false, true} {
		s := stage{input: 1, correction: 1, merged: merged, ir: newFIR([]float32{.5}), second: &irChannel{ir: newFIR([]float32{.5})}}
		c := chain{stages: []stage{s}, splitAt: 0}
		var p plan
		var l, r [64]float32
		run := func(gain, mix float32) {
			p.params[0].in, p.params[0].out, p.Blocks[0].Mix = gain, gain, mix
			for i := range l {
				l[i] = .5
			}
			if !c.process(l[:], r[:], &p) || l != r {
				t.Fatal("channel mismatch", merged)
			}
		}
		run(1, 0)
		run(.5, 1)
		if l[0] >= .5 || l[0] < .49 {
			t.Fatal("missing dry path", l[0])
		}
		// Reverse mid-fade. Both channels must start from the current value.
		last := l[63]
		run(1, 0)
		if l[0] <= last || l[0]-last > .005 {
			t.Fatal("jump", last, l[0])
		}
		if n := testing.AllocsPerRun(100, func() { run(.5, 1); run(1, 0) }); n != 0 {
			t.Fatal("allocations", n)
		}
		c.muted = true
		run(.5, 1)
		if l[0] != .0625 {
			t.Fatal("mute did not settle", l[0])
		}
	}
}

func TestLiveStageBypass(t *testing.T) {
	for _, mix := range []float32{0, .5, 1} {
		cab := cabWave(t, "cab", "cab", []float32{.5})
		cab.Mix, cab.OutDB = mix, -20
		lengths := []int{73, 91, fadeSamples + 7, fadeSamples + 9}
		render := func(step int) []float32 {
			m, err := (Rig{Blocks: []Block{cab}}).Prepare()
			if err != nil {
				t.Fatal(err)
			}
			m.SetMuted(false)
			x := []float32{.5}
			if !m.Process(x, x) {
				t.Fatal("prime")
			}
			e := m.Settings()
			// Reverse before reaching dry, then complete both directions.
			for _, n := range lengths {
				e.Blocks[0].Bypass = !e.Blocks[0].Bypass
				if err := m.UpdateLiveEffects(e); err != nil {
					t.Fatal(err)
				}
				start := len(x)
				for range n {
					x = append(x, .5)
				}
				for i := start; i < len(x); i += step {
					part := x[i:min(i+step, len(x))]
					if !m.Process(part, part) {
						t.Fatal("fault")
					}
				}
			}
			return x
		}
		ref := render(512)
		for _, step := range []int{1, 17, 128} {
			if !slices.Equal(ref, render(step)) {
				t.Fatal("split", step)
			}
		}
		wet := (.25*mix + .5*(1-mix)) * .1
		i, dry, direction := 0, 0, 1
		for _, n := range lengths {
			for range n {
				i++
				dry = min(fadeSamples, max(0, dry+direction))
				f := float32(dry) / fadeSamples
				// Allow float32 rounding of the gain and the two blends.
				if want := wet*(1-f) + .5*f; math.Abs(float64(ref[i]-want)) > 1e-7 {
					t.Fatalf("mix %g sample %d: got %g want %g", mix, i, ref[i], want)
				}
			}
			direction = -direction
		}
	}
}

func TestLiveStageBypassTail(t *testing.T) {
	// The impulse would arrive after the switch, during re-entry.
	taps := make([]float32, fadeSamples+16)
	taps[len(taps)-1] = 1
	rig := Rig{Blocks: []Block{cabWave(t, "cab", "cab", taps)}}
	for _, mute := range []bool{false, true} {
		m, err := rig.Prepare()
		if err != nil {
			t.Fatal(err)
		}
		m.SetMuted(false)
		var x [512]float32
		x[0] = 1
		if !m.Process(x[:1], x[:1]) {
			t.Fatal("prime")
		}
		e := m.Settings()
		e.Blocks[0].Bypass = true
		if err := m.UpdateLiveEffects(e); err != nil {
			t.Fatal(err)
		}
		if !m.Process(x[:1], []float32{.5}) || x[0] != .5/fadeSamples {
			t.Fatal("first step", x[0])
		}
		m.SetMuted(mute)
		n := fadeSamples - 1
		if mute {
			n = 1
		}
		if !m.Process(x[:n], nil) || x[0] != 0 {
			t.Fatal("unexpected output")
		}
		m.SetMuted(false)
		e.Blocks[0].Bypass = false
		if err := m.UpdateLiveEffects(e); err != nil {
			t.Fatal(err)
		}
		if !m.Process(x[:], nil) || x != [512]float32{} {
			t.Fatal("replayed tail", mute)
		}
	}
}

func TestLiveStageBypassMerge(t *testing.T) {
	// Opposite branches cancel in a mono post NAM. Bypass must restore
	// both delayed dry lanes, including the suffix after the fade ends.
	rig := identityRig(t, "left", "right", "post")
	rig.Mixer = &Mixer{Left: Lane{Pan: -100}, Right: Lane{Pan: 100, Invert: true}}
	for _, factor := range []int{1, 2, 4} {
		m, err := new(RigBuilder).PrepareFactor(rig, factor)
		if err != nil {
			t.Fatal(err)
		}
		m.SetMuted(false)
		var src, l, r [512]float32
		for i := range src {
			src[i] = .5
		}
		process := func() {
			if ok, muted := m.ProcessStereoGeneration(l[:], r[:], src[:], m.Generation()); !ok || muted {
				t.Fatal("process")
			}
		}
		process()
		var plans [2]*plan
		for k := range plans {
			e := m.Settings()
			e.Blocks[2].Bypass = k == 0
			if err := m.UpdateLiveEffects(e); err != nil {
				t.Fatal(err)
			}
			// An unrelated knob edit must preserve a pending switch.
			e.Gate.Threshold--
			if err := m.UpdateEffects(e); err != nil {
				t.Fatal(err)
			}
			plans[k] = m.effects.Load()
			process()
			for i := range l {
				dry := min(i+1, fadeSamples)
				if k == 1 {
					hold := 0
					if factor > 1 {
						hold = namDelay
					}
					dry = max(0, fadeSamples-max(0, i+1-hold))
				}
				// Same resampling tolerance as TestOversampleMix.
				want := .5 * float64(dry) / fadeSamples
				if math.Abs(float64(l[i])-want) > 1e-4 || r[i] != -l[i] {
					t.Fatalf("%dx switch %d sample %d: got %g %g want ±%g", factor, k, i, l[i], r[i], want)
				}
			}
		}
		if n := testing.AllocsPerRun(20, func() {
			for _, p := range plans {
				m.effects.Store(p)
				process()
			}
		}); n != 0 {
			t.Fatal("allocations", factor, n)
		}
	}
}
