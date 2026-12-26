package audio

import (
	"bytes"
	"encoding/binary"
	"testing"
	"time"

	"github.com/mopemope/fretty/internal/dsp"
)

func TestDelayedCabContinuity(t *testing.T) {
	const delay = 2048
	for _, stageOnly := range []bool{false, true} {
		s := delayedRig(t, delay+1)
		s.Blocks = s.Blocks[1:]
		s.Blocks[0].Bypass = stageOnly
		old := prepared(t, s)
		r, err := newRoute(1, 0, 128, old)
		if err != nil {
			t.Fatal(err)
		}
		old.SetMuted(false)
		in, out := bytes.Repeat(pcm(.25), 128), make([]byte, 128*8)
		want := bytes.Repeat(pcm(.25, .25), 128)
		for range delay / 128 {
			r.data(out, in, 128)
		}
		if stageOnly {
			e := old.Settings()
			e.Blocks[0].Bypass = false
			if err := old.UpdateLiveEffects(e); err != nil {
				t.Fatal(err)
			}
		} else {
			next := prepared(t, s)
			if r.startFade(t.Context(), old, next) == nil {
				t.Fatal("fade")
			}
			r.pending.Load().deadline = time.Second
		}
		for i := range 32 {
			r.data(out, in, 128)
			if !bytes.Equal(out, want) {
				t.Fatal("gap", stageOnly, i)
			}
		}
		if r.pending.Load() != nil {
			t.Fatal("handoff")
		}
	}
}

func TestMuteDropsIRHistory(t *testing.T) {
	for _, n := range []int{300, 4096, 24001} {
		s := roomRig(t, n, 1)
		if n <= 4096 {
			s.Blocks[2].Role = "cab"
		}
		m := prepared(t, s)
		m.SetMuted(false)
		var l, r [128]float32
		l[127] = .5
		run := func() {
			if ok, _ := m.ProcessStereoGeneration(l[:], r[:], l[:], 0); !ok {
				t.Fatal("fault")
			}
		}
		run()
		m.SetMuted(true)
		clear(l[:])
		run()
		m.SetMuted(false)
		for i := 0; i < n; i += 128 {
			run()
			if l != [128]float32{} || r != [128]float32{} {
				t.Fatal("stale IR", n, i)
			}
		}
	}
}

func TestCabWarmupPaths(t *testing.T) {
	s := alignedRig(t)
	pre := delayedRig(t, 8).Blocks[1]
	pre.ID = "pre"
	s.Blocks = append([]dsp.Block{pre}, s.Blocks...)
	post := delayedRig(t, 10).Blocks[1]
	post.ID, post.Branch = "last", "post"
	s.Blocks = append(s.Blocks, post)
	m := prepared(t, s)
	if got := m.WarmupSamples(); got != 7+17+9 {
		t.Fatal(got)
	}
	e := m.Settings()
	e.Blocks[0].Bypass = true
	e.Blocks[len(s.Blocks)-1].Mix = 0
	if err := m.UpdateEffects(e); err != nil {
		t.Fatal(err)
	}
	if got := m.WarmupSamples(); got != 17 {
		t.Fatal(got)
	}
}

// With no mute, the final input impulse must still reach both outputs.
// A mute must discard it even if no muted callback runs before resuming.
func TestRouteMuteBetweenBlocks(t *testing.T) {
	for _, effect := range []string{"Cab", "PreDelay", "PostDelay", "Room"} {
		t.Run(effect, func(t *testing.T) {
			s := testRig(t, 1, 1)
			frames, blocks := 128, 4
			switch effect {
			case "Cab":
				s = delayedRig(t, 257)
			case "PreDelay", "PostDelay":
				s.FX.Delay = dsp.Delay{Enabled: true, Pre: effect == "PreDelay", TimeMS: 350, Mix: .5, Feedback: .5}
				frames, blocks = 512, 99 // three repeats
			case "Room":
				blocks = 16
			}
			s.Blocks = s.Blocks[1:]
			for _, mode := range []string{"continuous", "muted block", "rapid"} {
				m := prepared(t, s)
				r, err := newRoute(1, 0, frames, m)
				if err != nil {
					t.Fatal(err)
				}
				if effect == "Room" {
					r.configureRoom(100)
				}
				in, out := make([]byte, frames*4), make([]byte, frames*8)
				copy(in[len(in)-4:], pcm(.5))
				m.SetMuted(false)
				r.data(out, in, uint32(frames))
				clear(in)
				if mode != "continuous" {
					m.SetMuted(true)
					if mode == "muted block" {
						r.data(out, in, uint32(frames))
					}
				}
				m.SetMuted(false)
				var heard [2]bool
				for k := range blocks {
					if ok, muted := r.process(out, in, uint32(frames)); !ok || muted {
						t.Fatalf("%s: failed to resume", mode)
					}
					for i := range frames {
						for ch := range heard {
							if binary.NativeEndian.Uint32(out[i*8+ch*4:]) != 0 {
								if mode != "continuous" {
									t.Fatalf("%s: stale frame %d, channel %d", mode, k*frames+i, ch)
								}
								heard[ch] = true
							}
						}
					}
				}
				if mode == "continuous" && (!heard[0] || !heard[1]) {
					t.Fatalf("missing reference tail: %v", heard)
				}
			}
		})
	}
}
