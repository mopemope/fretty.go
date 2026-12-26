// Package audio connects one interleaved guitar channel to stereo output.
package audio

import (
	"encoding/binary"
	"fmt"
	"math"
	"sync/atomic"
	"time"

	"github.com/mopemope/fretty/internal/dsp"
	"github.com/mopemope/fretty/internal/practice"
)

const (
	faultBuffer uint32 = iota + 1
	faultInference
	faultStopped
)

type route struct {
	mark              func() // control loop only, nil without diagnostics
	backing           practice.Player
	room              *stereoRoom
	autoNAMDBu        *float64
	recording         *recorder
	analysis          *analysis
	active            atomic.Pointer[dsp.Mono]
	pending           atomic.Pointer[transition]
	serial            atomic.Uint64
	completed         atomic.Uint64
	channels, channel int
	scratch, right    []float32
	fault             atomic.Uint32
	stopped           atomic.Bool
	closing           atomic.Bool // set before the application requests device shutdown
}

func newRoute(channels, channel, frames int, mono *dsp.Mono) (*route, error) {
	if mono == nil {
		return nil, fmt.Errorf("Audio processing is not configured")
	}
	if frames < 1 || frames > 512 {
		return nil, fmt.Errorf("Invalid block length %d", frames)
	}
	if channels < 1 || channels > 32 || channel < 0 || channel >= channels {
		return nil, fmt.Errorf("Input has %d channels. Check zero-based input_channel=%d", channels, channel)
	}
	mono.SetMuted(true)
	r := &route{channels: channels, channel: channel, scratch: make([]float32, frames), right: make([]float32, frames)}
	r.active.Store(mono)
	return r, nil
}

// Configure each processor before publishing it to a callback.
func (r *route) configureAutoNAM(ref *float64) float64 {
	r.autoNAMDBu = ref
	return r.active.Load().ApplyAutoNAM(ref)
}

// data borrows malgo's native-endian F32 buffers for this call only.
// Fixed-size callbacks can be shorter but must never exceed the scratch space.
func (r *route) data(out, in []byte, frames uint32) {
	r.process(out, in, frames)
}

func (r *route) halted() bool {
	return r.closing.Load() || r.stopped.Load() || r.fault.Load() != 0
}

func (r *route) process(out, in []byte, frames uint32) (ok, muted bool) {
	return r.processBlock(out, in, frames, nil, r.beginRecording(frames))
}

func (r *route) beginRecording(frames uint32) *take {
	if r.recording != nil && frames != 0 {
		return r.recording.begin()
	}
	return nil
}

func (r *route) processBlock(out, in []byte, frames uint32, obs *fadeObservation, capture *take) (ok, muted bool) {
	if uint64(frames) > uint64(len(r.scratch)) || len(out) != int(frames)*8 || len(in) != int(frames)*r.channels*4 {
		clear(out)
		r.fault.CompareAndSwap(0, faultBuffer)
		r.rejectRecording(capture)
		return false, true
	}
	if r.halted() {
		clear(out)
		r.rejectRecording(capture)
		return false, true
	}
	var start time.Time
	change := r.pending.Load()
	if change != nil {
		if obs != nil {
			obs.pending = true
			obs.trace = change.trace
		}
		start = time.Now()
	}
	mono := r.active.Load()
	// Absolute IEEE 754 values sort in unsigned bit order. Ignore non-finite
	// inputs and convert the two maxima just once per block.
	const sign = 1 << 31
	var inputPeak, outputPeak uint32
	samples := r.scratch[:frames]
	for i := range samples {
		offset := (i*r.channels + r.channel) * 4
		bits := binary.NativeEndian.Uint32(in[offset:])
		samples[i] = math.Float32frombits(bits)
		// Tap the selected channel before in-place processing, even when muted.
		magnitude := bits &^ sign
		if magnitude <= math.Float32bits(math.MaxFloat32) {
			inputPeak = max(inputPeak, magnitude)
		}
	}
	// Stage the selected channel before processing can overwrite the input.
	// Publish only after the complete block succeeds and passes the mute gate.
	block := out
	if capture != nil && (capture.result.DI || capture.result.Pair) {
		dry := r.recording.diInput[:int(frames)*4]
		if capture.result.DI {
			block = dry
		}
		for i, x := range samples {
			binary.NativeEndian.PutUint32(dry[i*4:], math.Float32bits(x))
		}
	}
	gen := mono.Generation()
	staged := r.analysis != nil && gen%2 != 0 && frames > 0 && r.analysis.stage(samples, gen)
	if change != nil && len(samples) != len(r.scratch) {
		// A short callback has no measured budget. Never run two paths.
		mono.SetMuted(true)
	}
	if change != nil {
		copy(change.work, samples)
	}
	right := r.right[:frames]
	var rhythm dsp.RhythmBlock
	var backing practice.Block
	if gen%2 == 0 && change == nil {
		backing = r.backing.Block()
	}
	if tempo := backing.Tempo(); tempo.BPM100 != 0 {
		ok, muted, rhythm = mono.ProcessPracticeGuitar(samples, right, gen, tempo)
	} else if change == nil && r.room == nil {
		ok, muted = mono.ProcessStereoGeneration(samples, right, samples, gen)
	} else {
		ok, muted, rhythm = mono.ProcessStereoGuitar(samples, right, samples, gen)
	}
	if change != nil && ok && !muted {
		ok, muted = change.mix(samples, right)
		if muted || mono.Muted() || change.next.Muted() {
			clear(samples)
			clear(right)
			muted = true
		}
	}
	if r.room != nil {
		dry := gen%2 != 0 || mono.Bypassed()
		if muted || !ok || mono.HistoryReset() {
			r.room.resetMuted(dry)
		}
		if ok && !muted {
			ok = r.room.process(samples, right, dry)
		}
	}
	if ok && !muted {
		rhythm.Mix(samples, right)
	}
	if ok && !muted && gen%2 == 0 && change == nil && !mono.Muted() {
		backing.Mix(samples, right)
	} else {
		r.backing.Silence()
	}
	if !ok {
		clear(out)
		r.fault.CompareAndSwap(0, faultInference)
		r.rejectRecording(capture)
		return false, true
	}
	for i, x := range samples {
		bits := math.Float32bits(x)
		rbits := math.Float32bits(right[i])
		outputPeak = max(outputPeak, bits&^sign, rbits&^sign)
		binary.NativeEndian.PutUint32(out[i*8:], bits)
		binary.NativeEndian.PutUint32(out[i*8+4:], rbits)
	}
	// Shutdown may have started during inference. Commit output, peaks
	// and the staged PRE block only if the stream is still running.
	if r.halted() {
		clear(out)
		r.rejectRecording(capture)
		return false, true
	}
	if change != nil {
		interrupted := muted || mono.Muted() || change.next.Muted()
		if interrupted || time.Since(start) > change.deadline {
			if obs != nil {
				switch {
				case len(samples) != len(r.scratch):
					obs.abort = "short_block"
				case interrupted:
					obs.abort = "muted"
				default:
					obs.abort = "deadline"
				}
			}
			clear(out)
			outputPeak = 0
			muted = true
			mono.SetMuted(true)
			change.next.SetMuted(true)
		}
	}
	if obs != nil && change != nil && change.pos > 0 && !muted {
		obs.fading = true
	}
	if capture != nil {
		if muted {
			r.recording.Stop()
		}
		r.recording.publish(capture, block)
	}
	if staged {
		r.analysis.write.Add(1)
	}
	peaks := dsp.Peaks{
		Input: math.Float32frombits(inputPeak), Output: math.Float32frombits(outputPeak),
		RhythmLimited: !muted && mono.RhythmLimited(),
	}
	mono.PublishPeaks(peaks)
	// A meter tick may adopt the new controls before reading the old ones.
	// Preserve the actual mixed POST peak across that handoff.
	if change != nil && !muted {
		change.next.PublishPeaks(peaks)
	}
	if change != nil && (muted || change.pos == overlapSamples) {
		if !muted {
			if obs != nil {
				obs.applied = true
			}
			change.next.ContinueRhythm(mono)
			r.active.Store(change.next)
		}
		r.pending.Store(nil)
		// Final access to this generation. The control side retains both
		// processors until it observes this acknowledgement.
		r.completed.Store(change.id)
	}
	return true, muted
}
