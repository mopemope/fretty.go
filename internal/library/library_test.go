package library

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/mopemope/fretty/internal/config"
	"github.com/mopemope/fretty/internal/dsp"
)

const model = `{"version":"0.5.4","architecture":"Linear","sample_rate":48000,"config":{"receptive_field":1,"bias":false},"metadata":{"name":"Green","gear_make":"Test","modeled_by":"A","gear_type":"amp","tags":["Clean"],"license":"local","source":"https://example.org/test"},"weights":[1]}`

func fixture(t *testing.T) (string, config.Preset) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "test.nam")
	if err := os.WriteFile(path, []byte(model), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := Scan(dir)
	if err != nil || len(c.Entries) != 1 {
		t.Fatal(c, err)
	}
	return dir, config.Preset{Name: "test", OutputDB: -18, Rig: &dsp.Rig{Gate: dsp.DefaultGate(), Blocks: []dsp.Block{c.Entries[0].Block("amp")}}}
}
func TestCatalog(t *testing.T) {
	dir, _ := fixture(t)
	if err := os.Symlink(dir, filepath.Join(dir, "cycle")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "test.wav"), []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := Scan(dir)
	if err != nil || c.Skipped != 1 || len(c.Entries) != 2 {
		t.Fatal(c, err)
	}
	if ids := c.Filter("green amp CLEAN test", false, false); len(ids) != 1 || c.Entries[ids[0]].Author != "A" {
		t.Fatal(ids)
	}
	c.Entries[1].Favorite = true
	c.Entries[1].Recent = 2
	if len(c.Filter("", true, false)) != 1 || c.Filter("", false, true)[0] != 1 {
		t.Fatal(c)
	}
}

// A source with a query in NAM metadata cannot be edited before saving, so
// it is left out instead of blocking every save of a Rig that uses the NAM.
func TestSaveDropsUnsavableMetadataSource(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.nam")
	data := strings.Replace(model, `"source":"https://example.org/test"`, `"source":"https://example.org/x?id=5#top"`, 1)
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := Scan(dir)
	if err != nil || len(c.Entries) != 1 || c.Entries[0].Source == "" {
		t.Fatal(c, err)
	}
	for name, b := range map[string]dsp.Block{"entry.json": c.Entries[0].Block("amp"), "pinned.json": {ID: "amp", File: path, Kind: "nam", Mix: 1, EQ: dsp.DefaultEQ()}} {
		p := config.Preset{Name: "test", OutputDB: -18, Rig: &dsp.Rig{Gate: dsp.DefaultGate(), Blocks: []dsp.Block{b}}}
		if err := SaveAs(dir, name, p); err != nil {
			t.Fatal(name, err)
		}
		saved, err := config.LoadRig(filepath.Join(dir, name))
		if err != nil || saved.Rig.Blocks[0].Source != "" || saved.Rig.Blocks[0].Author != "A" {
			t.Fatal(name, saved.Rig, err)
		}
	}
	// A source the user set explicitly is still rejected, not dropped.
	b := c.Entries[0].Block("amp")
	b.Source = "https://example.org/x?token=secret"
	p := config.Preset{Name: "test", OutputDB: -18, Rig: &dsp.Rig{Gate: dsp.DefaultGate(), Blocks: []dsp.Block{b}}}
	if err := SaveAs(dir, "explicit.json", p); err == nil {
		t.Fatal("saved a source with a query")
	}
}

func TestSavedStageSnapshot(t *testing.T) {
	dir, p := fixture(t)
	c, err := Scan(dir)
	if err != nil {
		t.Fatal(err)
	}
	b := &p.Rig.Blocks[0]
	b.Author = "Rig author"
	if err := SaveAs(dir, "saved.json", p); err != nil {
		t.Fatal(err)
	}
	if err := c.IncludeSaved("saved.json"); err != nil {
		t.Fatal(err)
	}
	want := SavedStage{Path: b.File, Kind: "nam", Author: "Rig author", Source: "https://example.org/test", License: "local", SHA256: c.Entries[0].Hash}
	if !slices.Equal(c.Entries[1].Stages, []SavedStage{want}) {
		t.Fatal(c.Entries[1].Stages)
	}
	// Saving the same name again after the file was removed outside the app
	// refreshes the entry without losing its favorite or recent rank.
	c.Entries[1].Favorite, c.Entries[1].Recent = true, 3
	if err := os.Remove(filepath.Join(dir, "saved.json")); err != nil {
		t.Fatal(err)
	}
	if err := SaveAs(dir, "saved.json", p); err != nil {
		t.Fatal(err)
	}
	if err := c.IncludeSaved("saved.json"); err != nil || len(c.Entries) != 2 || !c.Entries[1].Favorite || c.Entries[1].Recent != 3 {
		t.Fatal(c.Entries, err)
	}
	if err := os.Remove(b.File); err != nil {
		t.Fatal(err)
	}
	c, err = Scan(dir)
	if err != nil || len(c.Entries) != 1 || !slices.Equal(c.Entries[0].Stages, []SavedStage{want}) {
		t.Fatal(c, err)
	}
}

func TestSaveAs(t *testing.T) {
	dir, p := fixture(t)
	p.Rig.FullScale = new(10.)
	p.Rig.Pitch = dsp.Pitch{Semitones: -7, Mix: .75}
	p.Rig.Blocks[0].Calibrate = true
	if err := SaveAs(dir, "saved.json", p); err != nil {
		t.Fatal(err)
	}
	if !p.Rig.Blocks[0].Calibrate {
		t.Fatal("modified original")
	}
	path := filepath.Join(dir, "saved.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"weights", dir, "full_scale", `"calibrate":true`} {
		if bytes.Contains(data, []byte(v)) {
			t.Fatal(v)
		}
	}
	p.Name = "replacement"
	if err := SaveAs(dir, "saved.json", p); !errors.Is(err, os.ErrExist) {
		t.Fatal(err)
	}
	q, err := config.LoadRig(path)
	if err != nil {
		t.Fatal(err)
	}
	if q.Rig.Pitch != p.Rig.Pitch {
		t.Fatal(q.Rig.Pitch)
	}
	b := q.Rig.Blocks[0]
	if q.Name != "test" || b.Author != "A" || b.License != "local" || b.Source != "https://example.org/test" || len(b.SHA256) != 64 {
		t.Fatal(q)
	}
	if _, err := q.Rig.Prepare(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b.File, []byte(model+" "), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := q.Rig.Prepare(); err == nil || !strings.HasPrefix(err.Error(), "Stage 1 NAM Changed") || !strings.Contains(err.Error(), "SHA256") {
		t.Fatal(err)
	}
	if err := os.Remove(b.File); err != nil {
		t.Fatal(err)
	}
	if _, err := Pin(q); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}

func TestEditorSaveAsRejectsLinkedRigDirectory(t *testing.T) {
	models, preset := fixture(t)
	destination := t.TempDir()
	link := filepath.Join(t.TempDir(), "rigs")
	if err := os.Symlink(destination, link); err != nil {
		t.Fatal(err)
	}
	c, err := ScanEditor(config.Config{RigDir: link, AssetDirs: config.AssetDirs{ModelDir: models}})
	if err != nil || c.Skipped != 1 || len(c.Entries) != 1 {
		t.Fatal(c, err)
	}
	if err := SaveAs(c.Dir, "saved.toml", preset); err == nil || !strings.Contains(err.Error(), "regular Rig directory") {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(destination); err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
}

func TestDraftHistory(t *testing.T) {
	dir, p := fixture(t)
	c, err := Scan(dir)
	if err != nil {
		t.Fatal(err)
	}
	d := Draft{Preset: p}
	apply := func(k string) {
		t.Helper()
		if err := d.Apply(k, c.Entries[0]); err != nil {
			t.Fatal(err)
		}
	}
	apply("d")
	apply("h")
	if err := d.Apply("z", c.Entries[0]); err == nil {
		t.Fatal("fixed size")
	}
	b := d.Preset.Rig.Blocks
	if b[0].ID == b[1].ID || b[1].ID != "amp" || b[0].Size != "" || len(p.Rig.Blocks) != 1 || p.Rig.Blocks[0].Size != "" {
		t.Fatal(b)
	}
	apply("x")
	d.Undo(false)
	if len(d.Preset.Rig.Blocks) != 2 {
		t.Fatal("undo")
	}
	d.Undo(true)
	if len(d.Preset.Rig.Blocks) != 1 {
		t.Fatal("redo")
	}
	d.Rename("other")
	d.Undo(false)
	if d.Preset.Name != p.Name {
		t.Fatal("rename")
	}
	apply("enter")
	for range 7 {
		apply("+")
	}
	if err := d.Apply("d", Entry{}); err == nil {
		t.Fatal("ninth block")
	}
}

func TestSaveNoClobber(t *testing.T) {
	dir, p := fixture(t)
	if err := SaveAs(dir, "../bad.json", p); err == nil {
		t.Fatal("outside root")
	}
	bad := Clone(p)
	bad.Rig.Blocks[0].Source = "https://example.org/?token=secret"
	if err := SaveAs(dir, "bad.json", bad); err == nil {
		t.Fatal("query")
	}
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- SaveAs(dir, "same.json", p) }()
	}
	a, b := <-results, <-results
	if !(a == nil && errors.Is(b, os.ErrExist) || b == nil && errors.Is(a, os.ErrExist)) {
		t.Fatal(a, b)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 2 {
		t.Fatal(entries, err)
	}
}

func TestChangedRig(t *testing.T) {
	dir, p := fixture(t)
	if err := SaveAs(dir, "mine.json", p); err != nil {
		t.Fatal(err)
	}
	c, err := Scan(dir)
	if err != nil {
		t.Fatal(err)
	}
	e := c.Entries[0]
	if e.Kind != "rig" {
		t.Fatal(e)
	}
	d := Draft{Preset: p}
	if err := d.Apply("enter", e); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(e.Path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.Path, bytes.Replace(data, []byte(`"test"`), []byte(`"changed"`), 1), 0600); err != nil {
		t.Fatal(err)
	}
	if err := d.Apply("enter", e); err == nil || !strings.HasPrefix(err.Error(), "Rig changed") || d.Preset.Name != "test" {
		t.Fatal("changed Rig", err)
	}
	if err := os.Remove(e.Path); err != nil {
		t.Fatal(err)
	}
	if err := d.Apply("enter", e); !errors.Is(err, os.ErrNotExist) || !strings.HasPrefix(err.Error(), "Rig not found") || d.Preset.Name != "test" {
		t.Fatal("missing Rig", err)
	}
}

func TestBoundedScan(t *testing.T) {
	dir := t.TempDir()
	deep := dir
	for range MaxDepth + 1 {
		deep = filepath.Join(deep, "d")
	}
	if err := os.MkdirAll(deep, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(deep, "deep.nam"), []byte(model), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, "large.wav"))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(1<<20 + 1); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	c, err := Scan(dir)
	if err != nil || len(c.Entries) != 0 || c.Skipped != 2 {
		t.Fatal(c, err)
	}
}

func TestSaveRejectsNonFiniteOutput(t *testing.T) {
	dir, p := fixture(t)
	b := &p.Rig.Blocks[0]
	b.SHA256 = ""
	b.InDB, b.OutDB = 12, 12
	p.OutputDB = 0
	if err := os.WriteFile(b.File, []byte(strings.Replace(model, "[1]", "[3e38]", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	if err := SaveAs(dir, "bad.json", p); err == nil {
		t.Fatal("saved unusable rig")
	}
	if _, err := os.Stat(filepath.Join(dir, "bad.json")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestDraftAppendSharedBeforeSplit(t *testing.T) {
	dir, p := fixture(t)
	catalog, err := Scan(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry := catalog.Entries[0]
	for _, side := range []string{"right", "left"} {
		b := entry.Block(side)
		b.Branch = side
		p.Rig.Blocks = append(p.Rig.Blocks, b)
	}
	d := Draft{Preset: p}
	if err := d.Apply("+", entry); err != nil {
		t.Fatal(err)
	}
	if _, err := Prepare(d.Preset); err != nil {
		t.Fatal(err)
	}
	blocks := d.Preset.Rig.Blocks
	if d.Index != 1 || len(blocks) != 4 || blocks[1].Branch != "" || blocks[2].ID != "right" || blocks[3].ID != "left" {
		t.Fatal("misplaced shared block", d.Index)
	}
	d.Undo(false)
	if len(d.Preset.Rig.Blocks) != 3 || d.Preset.Rig.Blocks[1].ID != "right" {
		t.Fatal("undo")
	}
	d.Undo(true)
	if err := SaveAs(dir, "split.json", d.Preset); err != nil {
		t.Fatal(err)
	}
}

func TestCatalogFieldFilter(t *testing.T) {
	c := Catalog{Entries: []Entry{
		{Kind: "ir", Path: "/nam/green-a-test-amp-clean-123.wav", Name: "Other", Bytes: 1234, Favorite: true},
		{Kind: "nam", Path: "/models/green.nam", Name: "Green", Author: "Aya", Make: "Test", Gear: "Amp Head", Model: "JCM800 Lead", Tags: []string{"Clean", "春"}, Bytes: 123, Favorite: true, Recent: 1},
		{Kind: "rig", Path: "/rig/green.json", Name: "Tone:Blue model:", Author: "Aya Ben ", Tags: []string{"Clean"}, Bytes: 123, Favorite: true, Recent: 2},
		{Kind: "nam", Path: "/models/green2.nam", Name: "Clean", Author: "Test", Gear: "Other", Tags: []string{"Aya"}, Bytes: 512, Recent: 3},
	}}
	for _, tc := range []struct {
		query string
		want  []int
	}{
		{"kind:NAM", []int{1, 3}},
		{"kind:na", nil},
		{"name:ree", []int{1}},
		{"author:AYA", []int{1, 2}},
		{"make:test", []int{1}},
		{"gear:amp", []int{1}},
		{"gear:jcm800", nil},
		{"model:jcm800", []int{1}},
		{"JCM800", []int{1}},
		{"MODEL:cm8 author:aya", []int{1}},
		{"model:jcm800 author:test", nil},
		{"model:green2", nil},
		{"model:", []int{2}},
		{"bytes:123", []int{1, 2}},
		{"tag:clean", []int{1, 2}},
		{"tag:春 tag:clean green KIND:nam", []int{1}},
		{"kind:ir kind:nam", nil},
		{"tone:blue", []int{2}},
		{"green 123", []int{0, 1, 2}},
	} {
		if got := c.Filter(tc.query, false, false); !slices.Equal(got, tc.want) {
			t.Errorf("%q: got %v want %v", tc.query, got, tc.want)
		}
	}
	if got := c.Filter("path:green", true, true); !slices.Equal(got, []int{2, 1, 0}) {
		t.Fatal(got)
	}
}

func TestTOMLRigRoundTrip(t *testing.T) {
	dir, p := fixture(t)
	p.Rig.Pitch = dsp.Pitch{Semitones: -3, Mix: 0.75}
	p.Rig.FX = p.Rig.FX.WithDefaults()
	p.Rig.FX.Delay.Enabled = true
	p.Rig.FX.Delay.KeepDry, p.Rig.FX.Delay.Trails = true, true
	p.Rig.FX.Delay.Sync = "1/8."
	p.Rig.FX.Compressor.Enabled = true
	p.Rig.FX.Compressor.Smooth = true
	p.Rig.FX.Chorus.Enabled = true
	p.Rig.FX.Chorus.Width = 70
	p.Rig.Master.Bass = 2
	p.Rig.Gate.Enabled = true
	p.Rig.Mixer = new(dsp.DefaultMixer())
	p.Rig.Mixer.Left.DelaySamples = 7
	b := p.Rig.Blocks[0]
	b.EQ = dsp.DefaultEQ()
	b.EQ.Bands[1].DB = 2.25
	b.EQ.Bands[1].Enabled = true
	b.Mix = 0.65
	b.ID, b.Branch = "a", "left"
	p.Rig.Blocks[0] = b
	b.ID, b.Branch = "b", "right"
	p.Rig.Blocks = append(p.Rig.Blocks, b)
	if err := SaveAs(dir, "split.toml", p); err != nil {
		t.Fatal(err)
	}
	if err := SaveAs(dir, "split.toml", p); !errors.Is(err, os.ErrExist) {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "split.toml")
	got, err := config.LoadRig(path)
	if err != nil {
		t.Fatal(err)
	}
	want, err := Pin(p)
	if err != nil || !reflect.DeepEqual(got.Rig, want.Rig) {
		t.Fatalf("round trip: %+v want %+v, %v", got.Rig, want.Rig, err)
	}
	c, err := Scan(dir)
	if err != nil || len(c.Entries) != 2 || c.Entries[0].Hash != got.RigHash || c.Entries[0].Kind != "rig" {
		t.Fatal(c, err)
	}
	data, err := os.ReadFile(path)
	if err != nil || !bytes.Contains(data, []byte("[[blocks]]")) {
		t.Fatal("missing TOML blocks", err)
	}
	if err := os.WriteFile(path, append(data, []byte("\n# edited\n")...), 0600); err != nil {
		t.Fatal(err)
	}
	edited, err := config.LoadRig(path)
	if err != nil || edited.RigHash == got.RigHash {
		t.Fatal("source change undetected", err)
	}
}

func TestCatalogModelDir(t *testing.T) {
	models, p := fixture(t)
	dir := t.TempDir()
	const rig = `{"schema_version":1,"name":"External","input_db":0,"output_db":0,"blocks":[{"id":"amp","kind":"nam","file":"test.nam"}]}`
	if err := os.WriteFile(filepath.Join(dir, "external.json"), []byte(rig), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := ScanWithDirs(dir, config.AssetDirs{ModelDir: models})
	if err != nil || len(c.Entries) != 1 || c.Entries[0].Stages[0].Path != filepath.Join(models, "test.nam") {
		t.Fatal(c, err)
	}
	d := Draft{Preset: p}
	if err := d.Apply("enter", c.Entries[0]); err != nil || d.Preset.Rig.Blocks[0].File != filepath.Join(models, "test.nam") {
		t.Fatal(d.Preset, err)
	}

	// A saved local reference must survive switching to another model_dir.
	local, q := fixture(t)
	if err := SaveAs(local, "saved.toml", q); err != nil {
		t.Fatal(err)
	}
	got, err := config.LoadRigWithDirs(filepath.Join(local, "saved.toml"), config.AssetDirs{ModelDir: models})
	if err != nil || got.Rig.Blocks[0].File != filepath.Join(local, "test.nam") {
		t.Fatal(got, err)
	}
}

func TestCombinedRoots(t *testing.T) {
	root, p := fixture(t)
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "single.json"), []byte(`{"schema_version":1,"name":"Clean","model_file":"test.nam","input_db":0,"output_db":-6}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{RigDir: root, PresetDir: sub, AssetDirs: config.AssetDirs{ModelDir: root, IRDir: filepath.Join(root, "missing")}}
	c, err := ScanConfig(cfg)
	if err != nil || len(c.Entries) != 2 || c.Skipped != 1 {
		t.Fatal(c, err)
	}
	if c.Entries[0].Kind != "preset" || c.RelativePath(c.Entries[0].Path) != "single.json" {
		t.Fatal(c)
	}
	if err := SaveAs(c.Dir, "new.toml", p); err != nil {
		t.Fatal(err)
	}
	if err := c.IncludeSaved("new.toml"); err != nil || len(c.Entries) != 3 {
		t.Fatal(c, err)
	}
	cfg.LibraryDir = sub
	only, err := ScanConfig(cfg)
	if err != nil || len(only.Entries) != 1 || only.Dir != sub {
		t.Fatal(only, err)
	}
}

func TestInspectNAMRejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "a.nam")
	if err := os.WriteFile(real, []byte(model), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "b.nam")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if e, err := InspectNAM(real); err != nil || len(e.Hash) != 64 || e.Author != "A" {
		t.Fatal(e, err)
	}
	if _, err := InspectNAM(link); err == nil {
		t.Fatal("symlink accepted")
	}
}

func TestDraftUnchangedEditKeepsRedo(t *testing.T) {
	_, p := fixture(t)
	for _, edit := range []string{"rename", "snapshot"} {
		t.Run(edit, func(t *testing.T) {
			d := Draft{Preset: p}
			d.Rename("new name")
			d.Undo(false)
			switch edit {
			case "rename":
				d.Rename(p.Name)
			case "snapshot":
				d.Change(Clone(p))
			}
			if len(d.undo) != 0 || d.Preset.Rig != p.Rig {
				t.Error("unchanged edit replaced the draft or added an undo step")
			}
			d.Undo(true)
			if d.Preset.Name != "new name" {
				t.Fatal("lost redo after unchanged edit")
			}
			d.Undo(false)
			d.Rename("different")
			d.Undo(true)
			if d.Preset.Name != "different" {
				t.Fatal("a real edit must clear redo")
			}
		})
	}
}

func TestScanSkipsUnresolvedOptionalDirectory(t *testing.T) {
	dir, _ := fixture(t)
	base := t.TempDir()
	if err := os.Mkdir(base+"/presets", 0700); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{PresetDir: base + "/missing/../presets", AssetDirs: config.AssetDirs{ModelDir: dir}}
	c, err := ScanConfig(cfg)
	if err != nil || len(c.Entries) != 1 || c.Skipped != 1 {
		t.Fatal(c, err)
	}
}

func TestUnresolvedDirectoriesDoNotAliasOtherRoots(t *testing.T) {
	a, p := fixture(t)
	b := t.TempDir()
	cfg := config.Config{RigDir: b + "/jump/../rigs", PresetDir: a, AssetDirs: config.AssetDirs{ModelDir: a + "/missing/.."}}
	c, err := ScanEditor(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Entries) != 1 || len(c.TonePacks("nam")) != 0 {
		t.Fatal(c.Entries, c.TonePacks("nam"))
	}

	// A previously unavailable save folder becomes reachable via a link.
	dest := t.TempDir()
	if err := os.Mkdir(dest+"/sub", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dest+"/rigs", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dest+"/sub", b+"/jump"); err != nil {
		t.Fatal(err)
	}
	if err := SaveAs(c.Dir, "saved.json", p); err != nil {
		t.Fatal(err)
	}
	if err := c.IncludeSaved("saved.json"); err != nil {
		t.Fatal(err)
	}
	if got := c.Entries[len(c.Entries)-1].Path; got != dest+"/rigs/saved.json" {
		t.Fatal(got)
	}
}
