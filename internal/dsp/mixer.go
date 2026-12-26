package dsp

import "fmt"

// MaxLaneDelay limits the manual delay on each branch, in samples.
const MaxLaneDelay = 4800

// Mixer is fixed when the Rig is prepared. Pan and Balance are percentages.
type Mixer struct {
	Spread    int  `json:"spread,omitzero"`
	AutoAlign bool `json:"auto_align,omitzero"`
	Left      Lane `json:"left"`
	Right     Lane `json:"right"`
	Balance   int  `json:"balance"`
}

type Lane struct {
	Pan          int  `json:"pan"`
	Solo         bool `json:"solo"`
	Invert       bool `json:"invert"`
	DelaySamples int  `json:"delay_samples"`
}

// DefaultMixer routes each branch to its own channel at unity gain.
func DefaultMixer() Mixer {
	return Mixer{Left: Lane{Pan: -100}, Right: Lane{Pan: 100}}
}

func (m Mixer) validate() error {
	if m.Spread < -100 || m.Spread > 100 {
		return fmt.Errorf("Set spread between -100 and 100")
	}
	if m.Balance < -100 || m.Balance > 100 {
		return fmt.Errorf("Set balance between -100 and 100")
	}
	for _, b := range []Lane{m.Left, m.Right} {
		if b.Pan < -100 || b.Pan > 100 || b.DelaySamples < 0 || b.DelaySamples > MaxLaneDelay {
			return fmt.Errorf("Set pan between -100 and 100 and delay_samples between 0 and 4800")
		}
	}
	return nil
}

type laneState struct {
	delay       []float32
	pos, filled int
	l, r        float32
}

type branchMixer struct {
	left, right laneState
	lag         int
}

func (m Mixer) gains(b Lane, otherSolo bool) (float32, float32) {
	if otherSolo && !b.Solo {
		return 0, 0
	}
	// Linear pan preserves the sum when folded to mono. Balance trims
	// the opposite output after panning; fold both into the matrix.
	gain := float32(1)
	if b.Invert {
		gain = -1
	}
	pan := float32(b.Pan*(100+m.Spread)) / 100
	l := gain * (100 - pan) / 200 * float32(100-max(0, m.Balance)) / 100
	r := gain * (100 + pan) / 200 * float32(100+min(0, m.Balance)) / 100
	return l, r
}

func (m Mixer) prepare(lag int) *branchMixer {
	m.Left.DelaySamples += max(0, lag)
	m.Right.DelaySamples += max(0, -lag)
	compile := func(b Lane, otherSolo bool) laneState {
		if otherSolo && !b.Solo {
			return laneState{}
		}
		l, r := m.gains(b, otherSolo)
		return laneState{delay: make([]float32, b.DelaySamples), l: l, r: r}
	}
	return &branchMixer{lag: lag, left: compile(m.Left, m.Right.Solo), right: compile(m.Right, m.Left.Solo)}
}

func (s *laneState) push(x float32) float32 {
	if len(s.delay) == 0 {
		return x
	}
	y := s.delay[s.pos]
	if s.filled < len(s.delay) {
		s.filled++
		y = 0
	}
	s.delay[s.pos] = x
	s.pos++
	if s.pos == len(s.delay) {
		s.pos = 0
	}
	return y
}

func (m *branchMixer) process(left, right []float32) bool {
	for i := range left {
		l, r := m.left.push(left[i]), m.right.push(right[i])
		left[i], right[i] = l*m.left.l+r*m.right.l, l*m.left.r+r*m.right.r
		if !finite(left[i]) || !finite(right[i]) {
			return false
		}
	}
	return true
}

// WarmupSamples is the input history to fill before fading into a fresh Rig.
// Count each branch together with its own delay, including auto alignment.
func (m *Mono) WarmupSamples() int {
	if m.chain == nil {
		return 0
	}
	n := 0
	var left, right int
	if p := m.effects.Load(); p != nil {
		if p.shift != nil {
			n = pitchHistory
		}
		n += p.FX.warmup(m.DelayTempo())
		for i := range m.chain.stages {
			s := &m.chain.stages[i]
			if s.cabWait == 0 || p.Blocks[i].Bypass || p.Blocks[i].Mix == 0 {
				continue
			}
			switch {
			case i < m.chain.splitAt || s.merged:
				n += s.cabWait
			case s.right:
				right += s.cabWait
			default:
				left += s.cabWait
			}
		}
	}
	if b := m.chain.mixer; b != nil {
		left += len(b.left.delay)
		right += len(b.right.delay)
	}
	return n + max(left, right) + 2*m.OversampleDelay()
}
