package dsp

// Both channels start each block with the same ramps. Only the left
// (or single branch) render advances the persistent state.
type stageRamp struct {
	in, out, drive, wetTrim gainRamp
	mutedMixID              uint64
	mix, target             float32
	remaining               int

	bypass    bool
	dry, hold int // bypass position in samples, and wet path refill time
}

func (r *stageRamp) set(a *blockParams, mix float32, live, deferLiveMix bool) {
	ramp := live && !a.settleGains
	if !ramp || r.drive.target != a.drive {
		r.drive.set(a.drive, ramp)
	}
	if !ramp || r.wetTrim.target != a.wetTrim {
		r.wetTrim.set(a.wetTrim, ramp)
	}
	if !ramp || r.in.target != a.in {
		r.in.set(a.in, ramp)
	}
	if !ramp || r.out.target != a.out {
		r.out.set(a.out, ramp)
	}
	if !live && !deferLiveMix {
		r.mix, r.target, r.remaining = mix, mix, 0
	} else if r.mutedMixID != a.mutedMixID {
		r.mix, r.target, r.remaining = a.mutedMix, a.mutedMix, 0
	}
	r.mutedMixID = a.mutedMixID
	if deferLiveMix {
		// Settle only the target already seen by the stage.
		r.mix, r.remaining = r.target, 0
	} else if r.target != mix {
		r.target, r.remaining = mix, fadeSamples
	}
}

// Stop feeding the wet path at the exact sample that reaches full dry.
// A reversal keeps the current position and all still-active histories.
func (s *stage) wetFrames(n int, b *BlockEdit, fade bool) int {
	r := &s.ramp
	r.bypass = b.Bypass
	if b.Bypass {
		r.hold = 0
		if !fade || !s.active {
			r.dry = fadeSamples
		}
		return min(n, fadeSamples-r.dry)
	}
	if !fade {
		r.dry, r.hold = 0, 0
	} else if !s.active && r.dry == fadeSamples {
		// Keep dry at unity until the first wet signal can reach the fade.
		if b.Mix != 0 {
			r.hold = s.cabWait
		}
		if s.resampler != nil {
			r.hold = namDelay
		}
	}
	return n
}

func (r *stageRamp) needsDry() bool {
	return r.target != 1 || r.remaining != 0 || r.bypass || r.dry > 0
}

func (r *stageRamp) nextDry() float32 {
	if r.bypass {
		r.dry++
	} else if r.hold > 0 {
		r.hold--
	} else if r.dry > 0 {
		r.dry--
	} else {
		return 0
	}
	return float32(r.dry) / fadeSamples
}

func (r *stageRamp) nextMix() float32 {
	if r.remaining > 0 {
		r.mix += (r.target - r.mix) / float32(r.remaining)
		r.remaining--
		if r.remaining == 0 {
			r.mix = r.target
		}
	}
	return r.mix
}

func (r *gainRamp) scale(x []float32, correction float32) bool {
	if r.remaining == 0 {
		return scale(x, r.target*correction)
	}
	for i := range x {
		x[i] *= r.next() * correction
		if !finite(x[i]) {
			return false
		}
	}
	return true
}
