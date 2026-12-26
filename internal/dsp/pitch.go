package dsp

import (
	"errors"
	"math"
)

// Pitch belongs to the loaded rig. A zero Mix or zero Semitones is transparent.
type Pitch struct {
	Semitones int     `json:"semitones"`
	Mix       float32 `json:"mix"`
}

func (p Pitch) Validate() error {
	if p.Semitones < -24 || p.Semitones > 24 || !finite(p.Mix) || p.Mix < 0 || p.Mix > 1 {
		return errors.New("Set pitch semitones between -24 and 24 and mix between 0 and 1")
	}
	return nil
}

const (
	pitchHistory = 8192
	pitchMask    = pitchHistory - 1
	pitchTaps    = 32
	pitchSearch  = 1152
	// At -2 each hop adds less than 28 samples. Include the last
	// overlap in the bound, even across interval changes.
	downHop       = 256
	downStart     = 56
	downMaxTravel = 584  // one low E period plus interpolation margin
	chordProbe    = 384  // begin tracking before the first forward jump
	downPeriod    = 1746 // four A2 periods
	downFade      = 40   // finish before the pick reaches the first sinc tap
	downRest      = 2400 // 50 ms, longer than both heads plus filter support
)

// Two overlapping grains advance at the requested rate. Each grain lasts
// 2*hop samples. Only their starting positions depend on the waveform.
type shifter struct {
	history                  *[pitchHistory]float32
	scratch                  *peakScratch
	down                     bool
	onset                    downState
	kernel                   [256][pitchTaps]float32
	pos, age, hop            int
	mix                      float32
	drift, start, old, fresh float64
}

func (p Pitch) prepare() *shifter {
	if p.Semitones == 0 || p.Mix == 0 {
		return nil
	}
	ratio := math.Exp2(float64(p.Semitones) / 12)
	s := &shifter{history: new([pitchHistory]float32), down: p.Semitones == -1 || p.Semitones == -2, mix: p.Mix, drift: 1 - ratio}
	// Bound delay travel to 3072 samples. Allow a longer crossfade near unity.
	s.hop = min(1536, int(1536/math.Abs(s.drift)))
	travel := float64(s.hop) * s.drift
	s.start = 256 + max(0, -2*travel)
	s.old, s.fresh = s.start+travel, s.start

	if s.down {
		s.scratch = new(peakScratch)
		s.start, s.old, s.fresh, s.hop = downStart, downStart, downStart, downHop
	}

	// Precompute windowed sinc interpolation with a lower cutoff for upward shifts.
	cutoff := min(1., .85/ratio)
	for i := range s.kernel {
		var sum float64
		for j := range s.kernel[i] {
			x := float64(j-pitchTaps/2+1) - float64(i)/256
			v := cutoff
			if x != 0 {
				v = math.Sin(math.Pi*cutoff*x) / (math.Pi * x)
			}
			v *= .5 + .5*math.Cos(2*math.Pi*x/pitchTaps)
			s.kernel[i][j] = float32(v)
			sum += v
		}
		for j := range s.kernel[i] {
			s.kernel[i][j] /= float32(sum)
		}
	}
	return s
}

func (s *shifter) read(delay float64) float32 {
	phase := int(delay*256 + .5)
	base := s.pos - (phase >> 8) + pitchTaps/2 - 1
	var y float64
	for j, k := range &s.kernel[phase&255] {
		y += float64(k) * float64(s.history[(base-j)&pitchMask])
	}
	return float32(y)
}

// Seek a similar waveform at the start of the overlap. Compare a sparse grid,
// then refine near its minimum. Work is bounded independently of input.
func (s *shifter) match() float64 {
	if s.down {
		return s.matchDown()
	}
	best, loss := 0, math.Inf(1)
	a, b := s.pos-int(s.old+.5), s.pos-int(s.start+.5)
	errorAt := func(k int, ceiling float64) float64 {
		var err float64
		for j := -720; j < 240; j += 8 {
			d := float64(s.history[(a+j)&pitchMask]) - float64(s.history[(b+j-k)&pitchMask])
			err += d * d
			// Remaining squared differences cannot improve this candidate.
			if err >= ceiling {
				break
			}
		}
		return err
	}
	scan := func(lo, hi, step int) {
		for k := lo; k <= hi; k += step {
			err := errorAt(k, loss)
			if err < loss {
				best, loss = k, err
				if loss == 0 {
					return
				}
			}
		}
	}
	scan(0, pitchSearch, 4)
	scan(max(0, best-3), min(pitchSearch, best+3), 1)
	return s.start + float64(best)
}

// Find a period in past input, independently of current playback lag.
func (s *shifter) matchDown() float64 {
	travel := s.old - s.start
	// Try a short period first (including an open high E). A new head
	// must advance at least 119.5 samples, more than one hop of drift.
	if travel < 176 || travel < float64(s.onset.wait) {
		return s.old
	}
	s.onset.wait = 0
	best, loss := 0, math.Inf(1)
	// Keep the same 32 ms comparison at the first jump and on sustain.
	// Changing its length can select a different cycle of a chord.
	const span = 1536
	var energy float64
	for j := 0; j < span; j += 12 {
		v := float64(s.history[(s.pos-j)&pitchMask])
		energy += v * v
	}
	errorAt := func(lag int, ceiling float64) float64 {
		var err float64
		for j := 0; j < span; j += 12 {
			d := float64(s.history[(s.pos-j)&pitchMask]) - float64(s.history[(s.pos-j-lag)&pitchMask])
			err += d * d
			if err >= ceiling {
				break
			}
		}
		return err
	}
	scan := func(lo, hi, step int) {
		for k := lo; k <= hi; k += step {
			if err := errorAt(k, loss); err < loss {
				best, loss = k, err
				if loss == 0 {
					return
				}
			}
		}
	}
	limit := int(travel - 1)
	scan(120, limit, 4)
	scan(max(120, best-3), min(limit, best+3), 1)
	if loss > energy*.01 {
		if travel < chordProbe {
			s.onset.wait = chordProbe
			return s.old
		}
		// Only a jump that fits in the current delay is playable. Search
		// farther back for analysis alone, ruling out a simple low note first.
		short, shortLoss := best, loss
		if limit < downMaxTravel {
			scan(limit+1, downMaxTravel, 4)
			scan(max(120, best-3), min(downMaxTravel, best+3), 1)
		}
		c := &s.onset.chord
		if loss <= energy*.01 || s.onset.fade != 0 || s.onset.quiet >= downHop || s.onset.weak >= downHop/2 {
			c.stop()
		} else if c.period != 0 {
			// Recheck the locked period directly. A wider exit threshold
			// avoids switching the correction on and off during a sustain.
			if errorAt(int(c.period), energy*.2) > energy*.2 {
				c.stop()
			}
		} else if c.count != 0 && !c.provisional {
			// A second jump during the final fade can leave overlapping
			// harmonics for the replacement bank to resolve.
			if c.hold == downHop && c.release == downHop {
				c.unfold = true
			}
			s.trackPeaks(short, false)
		} else {
			scan(downMaxTravel+1, downPeriod, 4)
			scan(max(downMaxTravel+1, best-3), min(downPeriod, best+3), 1)
			if loss < energy*.1 && best > downMaxTravel {
				c.follow(best, s.drift)
				if travel >= downMaxTravel && !s.onset.scanned && s.onset.frames >= firstWindow && s.onset.frames < peakWindow {
					s.primePeriod(best)
				}
			} else {
				// Only bridge a rejected fit if the best playable splice
				// costs more energy than the signal itself. A short skip
				// can force a second splice before the full scan.
				poor := shortLoss > 1.25*energy || (2*short < downMaxTravel && shortLoss > energy)
				s.trackPeaks(short, poor)
			}
		}
		best, loss = short, shortLoss
		if travel < downMaxTravel && (c.count == 0 || c.provisional || c.age < 4*downHop) {
			s.onset.wait = downMaxTravel
			return s.old
		}
	} else {
		s.onset.chord.stop()
	}
	l, r := errorAt(best-1, math.Inf(1)), errorAt(best+1, math.Inf(1))
	var fraction float64
	if curvature := l + r - 2*loss; curvature > 0 {
		fraction = max(-.5, min(.5, .5*(l-r)/curvature))
	}
	return max(s.start, s.old-float64(best)-fraction)
}

type downState struct {
	scanned                   bool
	chord                     chordBank
	quiet, wait, fade, frames int
	slope, delay              float64
	weak                      int
	level                     float64
}

// A new pick can arrive while a chord is still ringing. Compare the
// incoming slope with a decaying peak, then fade to a short read position
// before the transient arrives. Do not retrigger on the following samples.
func (s *shifter) trackPick(v float32) {
	d := &s.onset
	d.frames = min(peakWindow, d.frames+1)
	delta := math.Abs(float64(v) - float64(s.history[(s.pos-1)&pitchMask]))
	if v < .0001 && v > -.0001 {
		d.quiet = min(downRest, d.quiet+1)
		if d.quiet == downHop {
			d.frames = 0
			d.scanned = false
			d.chord.stop()
		}
	} else {
		if d.quiet == downRest {
			s.age, s.old, s.fresh = 0, s.start, s.start
			d.wait, d.fade = 0, 0
			d.chord.period, d.chord.count, d.frames = 0, 0, 0
			d.scanned = false
		} else if d.fade == 0 && delta > max(.002, 4*d.slope) && s.old > s.start+downFade {
			d.fade, d.delay = downFade, s.start
		}
		d.quiet = 0
	}
	d.slope = max(delta, d.slope*.999)

	// Muting the strings may leave noise above the absolute rest
	// threshold. Release just the chord correction after half a hop
	// at least 24 dB below the decaying peak. Keep both heads running.
	level := math.Abs(float64(v))
	d.level = max(.0001, level, d.level*.999)
	if 16*level < d.level {
		d.weak = min(downHop, d.weak+1)
		if d.weak == downHop/2 {
			d.chord.stop()
		}
	} else {
		d.weak = 0
	}
}

func (s *shifter) process(x []float32) bool {
	for i, v := range x {
		if s.down {
			s.trackPick(v)
		}
		s.history[s.pos] = v
		if s.age == s.hop {
			s.age = 0
			s.old = s.fresh
			s.fresh = s.match()
			if s.down {
				s.onset.chord.jump(s.old - s.fresh)
			}
		}
		w := float32(s.age) / float32(s.hop)
		w = w * w * (3 - 2*w)
		wet := s.read(s.old)
		if !s.down || s.old != s.fresh {
			wet = wet*(1-w) + s.read(s.fresh)*w
		}
		if s.onset.chord.count != 0 {
			wet = s.onset.chord.sample(wet, w)
		}
		if d := &s.onset; d.fade > 0 {
			d.fade--
			weight := float32(d.fade) / downFade
			weight = weight * weight * (3 - 2*weight)
			wet = wet*weight + s.read(d.delay)*(1-weight)
			if d.fade == 0 {
				s.age, s.old, s.fresh, d.wait = 0, d.delay, d.delay, 0
				d.chord, d.frames = chordBank{}, 0
				d.scanned = false
			}
			d.delay += s.drift
		}
		x[i] = v*(1-s.mix) + wet*s.mix
		if !finite(x[i]) {
			return false
		}
		s.pos = (s.pos + 1) & pitchMask
		s.age++
		s.old += s.drift
		s.fresh += s.drift
	}
	return true
}

func (c *chain) resetPitch() {
	if c.pitch != nil {
		clear(c.pitch.history[:])
		if c.pitch.down {
			c.pitch.old, c.pitch.fresh, c.pitch.age, c.pitch.onset = c.pitch.start, c.pitch.start, 0, downState{}
		}
	}
	c.pitch, c.pitchStarted = nil, false
}

// Cross through dry when enabling or disabling. Only one shifter runs at a time.
// A fresh stream (including a gapless candidate) starts fully wet.
func (c *chain) applyPitch(x []float32, next *shifter) bool {
	if c.muted {
		c.resetPitch()
		return true
	}
	if !c.pitchStarted {
		c.pitchStarted, c.pitch, c.pitchFade, c.pitchWait = true, next, fadeSamples, 0
	}
	if c.pitch != nil && next != nil && c.pitch != next && c.pitch.down && next.down && c.pitch.mix == 1 && next.mix == 1 {
		// Change speed in place without passing through concert pitch.
		prev := c.pitch
		next.history, next.pos, next.age, next.onset = prev.history, prev.pos, prev.age, prev.onset
		next.old, next.fresh = prev.old, prev.fresh
		next.onset.chord.retune(next.drift)
		c.pitch = next
	}
	for len(x) > 0 {
		if c.pitch != next && (c.pitch == nil || c.pitchFade == 0) {
			c.pitch, c.pitchFade, c.pitchWait = next, 0, 0
			if next != nil {
				// A new grain may start at the far end of the search.
				// Fill both reads and their sinc support before fading.
				c.pitchWait = max(next.hop, int(math.Ceil(next.start))+pitchSearch+pitchTaps/2)
				if next.down {
					c.pitchWait = 96 // 2 ms covers downStart, drift and the sinc tail
				}
			}
		}
		if c.pitch == nil {
			return true
		}
		if c.pitch == next && c.pitchFade == fadeSamples {
			return c.pitch.process(x)
		}
		n := len(x)
		if c.pitch != next {
			n = min(n, c.pitchFade)
		}
		dry := c.dry[:n]
		copy(dry, x)
		if !c.pitch.process(x[:n]) {
			return false
		}
		for i, v := range dry {
			switch {
			case c.pitch != next:
				c.pitchFade--
			case c.pitchWait > 0:
				c.pitchWait--
			default:
				c.pitchFade = min(fadeSamples, c.pitchFade+1)
			}
			w := float32(c.pitchFade) / fadeSamples
			x[i] = v*(1-w) + x[i]*w
		}
		x = x[n:]
	}
	return true
}
