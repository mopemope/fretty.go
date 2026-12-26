package dsp

import "testing"

func TestFXPreviewMuteBoundary(t *testing.T) {
	m := fxProcessor(t, FX{})
	play := m.blockPlayback()
	// Model a callback interrupted after taking the transport snapshot.
	m.SetMuted(true)
	edit := m.Settings()
	edit.FX.Compressor = edit.FX.WithDefaults().Compressor
	edit.FX.Compressor.Enabled = true
	edit.FX.Compressor.Makeup = 12
	if err := m.UpdateLiveEffects(edit); err != nil {
		t.Fatal(err)
	}
	var left, right [64]float32
	left[0] = .1
	ok, muted := m.processStereo(left[:], right[:], left[:], m.Generation(), play)
	if !ok || !muted || left != [64]float32{} || right != [64]float32{} {
		t.Fatalf("audible preview before unmute %v %v", left[0], right[0])
	}
	m.SetMuted(false)
	left[0] = .1
	if ok, muted = m.ProcessStereoGeneration(left[:], right[:], left[:], m.Generation()); !ok || muted || left[0] == 0 || right[0] == 0 {
		t.Fatal("explicit unmute failed")
	}
}
