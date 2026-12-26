package toneplan

import (
	"encoding/json/v2"
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/mopemope/fretty/internal/config"
	"github.com/mopemope/fretty/internal/dsp"
	"github.com/mopemope/fretty/internal/library"
	"github.com/mopemope/fretty/internal/riff"
)

func TestMeasurement(t *testing.T) {
	measure := func(l, r []float32) Measurement {
		var stats stereoStats
		stats.add(l, r)
		return stats.result()
	}
	ms := []Measurement{
		measure([]float32{2, 0}, []float32{-.5, 0}),
		measure([]float32{.75}, []float32{0}),
		measure([]float32{0}, []float32{0}),
		measure([]float32{float32(math.Inf(1))}, []float32{float32(math.NaN())}),
	}
	match(ms)
	if _, err := json.Marshal(ms); err != nil {
		t.Fatal(err)
	}
	if !ms[0].Opposed || ms[0].Left.Clips != 1 || ms[0].Right.Clips != 0 || ms[0].Left.Peak != 2 || math.Abs(ms[0].Left.RMS-math.Sqrt2) > 1e-10 || !ms[1].Right.Silent {
		t.Fatal(ms)
	}
	if ms[2].Code != "silent" || ms[3].Code != "non_finite" || ms[2].Trim != nil || ms[3].Trim != nil {
		t.Fatal(ms)
	}
	for _, m := range ms[:2] {
		scale := math.Pow(10, *m.Trim/20)
		if scale > 1 || m.Left.Peak*scale > .890001 || math.Abs(m.level()*scale-ms[0].level()*.445) > 1e-8 {
			t.Fatal(m)
		}
	}
}
func TestEvaluate(t *testing.T) {
	_, c, s := fixture(t)
	b := s
	b.Bass = -2
	r := Evaluate(c, []PlanSpec{s, b, s}, false)
	if len(riff.Extended()) != 4*48000 || r.Code != "ok" || len(r.Measurements) != 3 {
		t.Fatal(r)
	}
	a := r.Measurements
	if a[0].LUFS == nil || a[0].TruePeak < max(a[0].Left.Peak, a[0].Right.Peak) {
		t.Fatal("missing offline levels")
	}
	if len(a[0].Sections) != 6 || a[0].Sections[5].Name != "silence" || !reflect.DeepEqual(a[0].Sections, a[2].Sections) {
		t.Fatal("inconsistent section measurements")
	}
	if a[0].Left.RMS == 0 || a[0].Left != a[2].Left || a[0].Left == a[1].Left || a[0].Left != a[0].Right {
		t.Fatal(a)
	}
}
func TestQueue(t *testing.T) {
	base := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", base)
	dir := filepath.Join(base, "fretty-tone")
	var ids []string
	for i := range maxBatches {
		id, err := store([]PlanSpec{{Version: 1}})
		if err != nil {
			t.Fatal(err)
		}
		// File times can tie within a clock tick. Make the order explicit.
		at := time.Now().Add(time.Duration(i-maxBatches) * time.Minute)
		if err := os.Chtimes(filepath.Join(dir, id+".plan"), at, at); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	// Publication uses an exclusive link. A collision must leave every
	// previously offered set intact, including the oldest one.
	if err := publishBatch(Batch{ID: ids[1], Plans: []PlanSpec{{Version: 1}}}); !errors.Is(err, os.ErrExist) {
		t.Fatal(err)
	}
	if latest, err := PeekBatchIDs(); err != nil || len(latest) != maxBatches || latest[maxBatches-1] != ids[0] {
		t.Fatal(latest, err)
	}
	// A full queue keeps the newest sets instead of refusing until expiry.
	id, err := store([]PlanSpec{{Version: 1}})
	if err != nil {
		t.Fatal("full", err)
	}
	if _, err := os.Lstat(filepath.Join(dir, ids[0]+".plan")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("oldest set kept", err)
	}
	if latest, err := PeekBatchIDs(); err != nil || len(latest) != maxBatches || latest[0] != id || latest[len(latest)-1] != ids[1] {
		t.Fatal(latest, err)
	}
	// Simulate a stop between successful publication and old-set cleanup.
	stale := filepath.Join(dir, ids[0]+".plan")
	if err := os.WriteFile(stale, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-time.Hour)
	if err := os.Chtimes(stale, at, at); err != nil {
		t.Fatal(err)
	}
	if batches, err := readBatches(false); err != nil || len(batches) != maxBatches {
		t.Fatal(batches, err)
	}
	if _, err := os.Stat(stale); err != nil {
		t.Fatal("read-only scan deleted a file", err)
	}
	if batches, err := Batches(); err != nil || len(batches) != maxBatches {
		t.Fatal(batches, err)
	}
	if _, err := os.Stat(stale); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("stale batch was not pruned", err)
	}
	// A store interrupted between staging and cleanup must not disable the
	// queue. Refine reads without maintenance and skips the leftover.
	orphan := filepath.Join(dir, ".tone-interrupted")
	if err := os.WriteFile(orphan, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if batches, err := readBatches(false); err != nil || len(batches) != maxBatches {
		t.Fatal(batches, err)
	}
	if _, err := os.Lstat(orphan); err != nil {
		t.Fatal("read without maintenance removed the staging file", err)
	}
	if batches, err := Batches(); err != nil || len(batches) != maxBatches {
		t.Fatal(batches, err)
	}
	if _, err := os.Lstat(orphan); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("staging file kept", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "unexpected"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Batches(); err == nil {
		t.Fatal("accepted an unexpected file")
	}
	if err := os.Remove(filepath.Join(dir, "unexpected")); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, id+".plan")
	old := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if batches, err := Batches(); err != nil || len(batches) != maxBatches-1 {
		t.Fatal(batches, err)
	}
	if err := os.Chmod(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := Batches(); err == nil {
		t.Fatal("public")
	}
}

func TestCalibration(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "calibrated.nam")
	data, err := os.ReadFile("../nam/testdata/synthetic.nam")
	if err != nil {
		t.Fatal(err)
	}
	data = append([]byte(`{"metadata":{"input_level_dbu":2},`), data[1:]...)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	c, err := library.Scan(dir)
	if err != nil {
		t.Fatal(err)
	}
	a := Search(c, Query{}).Assets[0].Ref
	a.Role = "amp_cab"
	s := PlanSpec{Version: 1, Amp: a}
	base := config.Preset{InputDB: -7, OutputDB: -4, Rig: &dsp.Rig{FullScale: new(3.0), Blocks: []dsp.Block{{Kind: "nam", Calibrate: true}}}}
	q, err := Resolve(c, s, base)
	if err != nil || !q.Rig.Blocks[0].Calibrate || q.Rig.FullScale != base.Rig.FullScale || q.InputDB != -7 || q.OutputDB != -4 {
		t.Fatal(err, q)
	}
	base.Rig.Blocks[0].SendCalibrated = true
	if _, err := Resolve(c, s, base); err != Unsupported {
		t.Fatal(err)
	}
}

func TestReviewedMetadataSaved(t *testing.T) {
	dir := t.TempDir()
	const model = `{"version":"0.5.4","architecture":"Linear","sample_rate":48000,"config":{"receptive_field":1,"bias":false},"metadata":{"source":"https://example.org/?token=secret","modeled_by":"/secret","tags":["/secret"]},"weights":[1]}`
	if err := os.WriteFile(filepath.Join(dir, "clean.nam"), []byte(model), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := library.Scan(dir)
	if err != nil {
		t.Fatal(err)
	}
	a := Search(c, Query{}).Assets[0].Ref
	a.Role = "amp_cab"
	p, err := Resolve(c, PlanSpec{Version: 1, Amp: a}, config.Preset{})
	if err != nil {
		t.Fatal(err)
	}
	if err := library.SaveAs(dir, "saved.json", p); err != nil {
		t.Fatal(err)
	}
	saved, err := config.LoadRig(filepath.Join(dir, "saved.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	session := &library.Session{Catalog: c}
	session.EnableBackup()
	if err := session.BackupDraft(&library.Draft{Preset: saved}); err != nil {
		t.Fatal(err)
	}
	recovered, _, err := session.ReadBackup()
	if err != nil || recovered.Rig == nil {
		t.Fatal("backup", err)
	}
	if err := library.SaveAs(dir, "again.toml", recovered); err != nil {
		t.Fatal(err)
	}
	reloaded, err := config.LoadRig(filepath.Join(dir, "again.toml"))
	if err != nil {
		t.Fatal(err)
	}
	pinned, err := library.Pin(reloaded)
	if err != nil {
		t.Fatal(err)
	}
	b := pinned.Rig.Blocks[0]
	if b.Author != "" || b.Source != "" || len(b.Tags) != 0 {
		t.Fatal("unreviewed metadata restored")
	}
}

func TestStageSkipsSilentAndFailed(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	dir := t.TempDir()
	const header = `{"version":"0.5.4","architecture":"Linear","sample_rate":48000,"config":{"receptive_field":1,"bias":`
	for name, tail := range map[string]string{"a.nam": `false},"weights":[0]}`, "b.nam": `true},"weights":[3e38,3.4e38]}`, "c.nam": `false},"weights":[1]}`} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(header+tail), 0600); err != nil {
			t.Fatal(err)
		}
	}
	c, err := library.Scan(dir)
	if err != nil {
		t.Fatal(err)
	}
	var specs []PlanSpec
	for _, a := range Search(c, Query{}).Assets {
		a.Role = "amp_cab"
		specs = append(specs, PlanSpec{Version: 1, Amp: a.Ref})
	}
	r := Evaluate(c, specs, true)
	if r.Code != "ok" || len(r.Measurements) != 3 {
		t.Fatal(r)
	}
	ms := r.Measurements
	if ms[0].Code != "silent" || ms[1].Code != "prepare_failed" || ms[2].Code != "ok" || ms[2].Slot != 1 || ms[0].Slot != 0 || ms[1].Slot != 0 || ms[0].Trim != nil || ms[1].Trim != nil {
		t.Fatal(ms)
	}
	batches, err := Batches()
	if err != nil || len(batches) != 1 || len(batches[0].Plans) != 1 || batches[0].Plans[0].Amp != specs[2].Amp {
		t.Fatal(batches, err)
	}
	refined := Refine(c, Refinement{Batch: &r.Batch, Slot: &ms[2].Slot, Field: "middle_db", Deltas: []int{1}})
	if refined.Count != 2 || refined.Plans[0].Amp != specs[2].Amp || refined.Plans[1].Amp != specs[2].Amp {
		t.Fatal("incorrect stage slot after exclusions", refined)
	}
}

func TestQueueRejectsLinkAndOversize(t *testing.T) {
	base := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", base)
	id, err := store([]PlanSpec{{Version: 1}})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(base, "fretty-tone", id+".plan")
	if err := os.Truncate(path, MaxJSON+1); err != nil {
		t.Fatal(err)
	}
	if _, err := Batches(); err == nil {
		t.Fatal("oversize")
	}
	other := filepath.Join(base, "external")
	if err := os.Rename(path, other); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, path); err != nil {
		t.Fatal(err)
	}
	if _, err := Batches(); err == nil {
		t.Fatal("link")
	}
}

func TestProposalRequiresPinnedHash(t *testing.T) {
	dir, c, s := fixture(t)
	p, err := Resolve(c, s, config.Preset{})
	if err != nil {
		t.Fatal(err)
	}
	p.Rig.Blocks[0].SHA256 = ""
	if _, err := library.Pin(p); err == nil {
		t.Error("silently pinned proposal without expected hash")
	}
	if _, err := p.Rig.Prepare(); err == nil {
		t.Error("prepared proposal without expected hash")
	}
	if err := library.SaveAs(dir, "unverified.json", p); err == nil {
		t.Error("saved proposal without expected hash")
	}
	p.Rig.Blocks[0].ToneAsset = false
	if _, err := library.Pin(p); err != nil {
		t.Fatal("ordinary draft must still support first pin", err)
	}
}

func TestQueueRejectsLinkedAncestor(t *testing.T) {
	target := t.TempDir()
	link := filepath.Join(t.TempDir(), "redirect")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CACHE_HOME", filepath.Join(link, "cache"))
	if _, err := store([]PlanSpec{{Version: 1}}); err == nil {
		t.Error("published outside cache")
	}
	if _, err := Batches(); err == nil {
		t.Error("read outside cache")
	}
	if files, err := os.ReadDir(target); err != nil || len(files) != 0 {
		t.Fatal("created files through link", files, err)
	}
}

func BenchmarkEvaluateThree(b *testing.B) {
	_, c, s := fixture(b)
	cut := s
	cut.Bass = -2
	bright := s
	bright.Treble = 2
	plans := []PlanSpec{s, cut, bright}
	b.ReportAllocs()
	for b.Loop() {
		if r := Evaluate(c, plans, false); r.Code != "ok" || len(r.Measurements) != 3 {
			b.Fatal(r)
		}
	}
}

func TestBlockMeasurement(t *testing.T) {
	// Uneven final block, clipping on both sides, opposite polarity.
	l, r := make([]float32, 259), make([]float32, 259)
	for i := range l {
		l[i] = float32(math.Sin(float64(i)) * .8)
		r[i] = -l[i] / 2
	}
	l[258], r[258] = 1, -1.25
	reference := func(x []float32, peak float64) Channel {
		var sum float64
		for _, v := range x {
			sum += float64(v) * float64(v)
		}
		return Channel{Peak: peak, RMS: math.Sqrt(sum / float64(len(x))), Clips: 1}
	}
	want := Measurement{Left: reference(l, 1), Right: reference(r, 1.25), Code: "ok", Opposed: true}
	var dot, mono, ls, rs float64
	for i, v := range l {
		x, y := float64(v), float64(r[i])
		dot += x * y
		ls += x * x
		rs += y * y
		mono += (x + y) * (x + y) * .25
	}
	want.MonoRMS = math.Sqrt(mono / float64(len(l)))
	want.Correlation = new(dot / math.Sqrt(ls*rs))
	for _, step := range []int{1, 17, 128, len(l)} {
		var stats stereoStats
		for i := 0; i < len(l); i += step {
			j := min(i+step, len(l))
			stats.add(l[i:j], r[i:j])
		}
		if got := stats.result(); !reflect.DeepEqual(got, want) {
			t.Fatal(step, got, want)
		}
	}
}

func TestExtendedMeasurements(t *testing.T) {
	var stats stereoStats
	stats.add([]float32{1, -1}, []float32{-1, 1})
	m := stats.result()
	if m.Correlation == nil || *m.Correlation != -1 || m.MonoRMS != 0 {
		t.Fatal(m)
	}
	var section sectionStats
	var state [2]bandState
	for range riff.Rate {
		section.add(.25, -.5, riff.Rate, &state)
	}
	s := section.result("bias")
	if s.AC != 0 || s.Mean != [2]float64{.25, -.5} || s.First != s.Last || s.Last != s.RMS {
		t.Fatal(s)
	}
	var mono dsp.Mono
	result := MeasureRig(t.Context(), &mono)
	parts := result.Sections
	if len(parts) != 6 || math.Abs(parts[1].RMS/parts[0].RMS-10) > 1e-6 || parts[2].Last >= parts[1].Last || parts[3].Bands[2] <= parts[0].Bands[2] || parts[5].AC != 0 || parts[5].RMS != 0 {
		t.Fatal(parts)
	}
}

func TestConcurrentMeasurements(t *testing.T) {
	want := riff.Extended()
	results := make(chan Measurement, 2)
	for range 2 {
		go func() {
			results <- MeasureRig(t.Context(), new(dsp.Mono))
		}()
	}
	a, b := <-results, <-results
	if a.Code != "ok" || !reflect.DeepEqual(a, b) || !reflect.DeepEqual(evaluationRiff(), want) {
		t.Fatal("independent renders must preserve the shared phrase")
	}
}
