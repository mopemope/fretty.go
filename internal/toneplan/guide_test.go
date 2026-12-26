package toneplan

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mopemope/fretty/internal/config"
)

func TestGuideCatalog(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", root)
	t.Setenv("XDG_CONFIG_DIRS", root)
	path, err := config.Init()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	write := func(path string, data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(input, want string) Result {
		t.Helper()
		r := Execute(t.Context(), "guide", []byte(input))
		if r.GuideResult == nil || r.Status != want || r.NextAction == "" || r.PlanResult != nil {
			t.Fatalf("%+v %+v", r, r.GuideResult)
		}
		return r
	}
	check("{}", "model_dir_unset")
	dir := filepath.Join(root, "models")
	write(path, "model_dir = '"+dir+"'\n"+string(raw))
	check("{}", "model_dir_missing")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	check("{}", "no_nam")
	write(filepath.Join(dir, "cab.wav"), string(testCab))
	write(filepath.Join(dir, "broken.nam"), "{")
	check("{}", "no_nam")
	for i, name := range []string{"Cleaner", "Cleanest", "Cleaned", "Cleans", "Unclean", "Clean Deluxe", "Clean"} {
		write(filepath.Join(dir, fmt.Sprintf("%d.nam", i)), fmt.Sprintf(`{"metadata":{"name":%q,"gear_type":"Full Rig","tags":["glassy"]}}`, name))
	}
	const query = `{"query":"clean"}`
	r := check(query, "candidates")
	if !r.HasMore || len(r.Candidates) != 3 || r.Candidates[0].Name != "Clean" || r.Candidates[1].Name != "Clean Deluxe" || r.Candidates[2].Name != "Cleaner" {
		t.Fatal(r.Candidates)
	}
	old := Execute(t.Context(), "search", []byte(query))
	if len(old.Assets) != 5 || old.Assets[0].Name != "Cleaner" || old.Assets[4].Name != "Unclean" {
		t.Fatal(old)
	}
	check(`{"query":"glassy"}`, "candidates")
	check(`{"query":"clean absent"}`, "alternatives")
	if r := check(`{"query":"クリーン"}`, "candidates"); r.Candidates[0].Name != "Clean" {
		t.Fatal(r)
	}
	if r := check(`{"query":"warm clean deluxe"}`, "alternatives"); len(r.Candidates) != 1 || r.Candidates[0].Name != "Clean Deluxe" {
		t.Fatal(r)
	}
	check(`{"query":"metal"}`, "no_matching_asset")
	miss := Execute(t.Context(), "search", []byte(`{"query":"clean absent"}`))
	if len(miss.Hints) == 0 || strings.Contains(strings.Join(miss.Hints, " "), "metal") {
		t.Fatal(miss)
	}
	a := r.Candidates[0]
	selected := fmt.Sprintf(`{"amp":{"id":%q,"sha256":%q}}`, a.ID, a.SHA)
	if strings.Count(check(selected, Unknown.Error()).Message, "?") != 1 {
		t.Fatal("expected one question")
	}
	check(strings.Replace(selected, "{", `{"query":"absent",`, 1), NoMatch.Error())
	check(strings.Replace(selected, "}}", `,"role":"amp_head"}}`, 1), Missing.Error())
	check(strings.Replace(selected, "}}", `,"role":"amp_cab"}}`, 1), Unsupported.Error())
	check(selected, Unknown.Error())
	if err := os.Remove(filepath.Join(dir, "6.nam")); err != nil {
		t.Fatal(err)
	}
	check(selected, Changed.Error())
	for _, bad := range []string{`{"amp":{}}`, `{"cab":{}}`, `{"query":"/private"}`, `{"prompt":"private"}`, `{"query":"` + strings.Repeat("x", 97) + `"}`, strings.Repeat(" ", MaxJSON) + "{}"} {
		check(bad, Invalid.Error())
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if Guide(ctx, []byte("{}")).Status != "cancelled" {
		t.Fatal("ignored cancellation")
	}
}

func TestGuideHead(t *testing.T) {
	dir, _, s := fixture(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path, err := config.Init()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append([]byte("model_dir = '"+dir+"'\n"), data...), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cab.wav"), testCab, 0600); err != nil {
		t.Fatal(err)
	}
	cab := Execute(t.Context(), "search", []byte(`{"kind":"ir"}`)).Assets[0].Ref
	cab.Role = "cab"
	s.Amp.Role = "amp_head"
	check := func(status string) Result {
		t.Helper()
		data, err := json.Marshal(guideRequest{Amp: &s.Amp, Cab: &cab})
		if err != nil {
			t.Fatal(err)
		}
		r := Guide(t.Context(), data)
		if r.Status != status || (r.PlanResult != nil) != (status == "ready") {
			t.Fatal(r.GuideResult)
		}
		return r
	}
	for _, p := range check("ready").PlanResult.Plans {
		if p.Cab == nil || *p.Cab != cab || p.Amp != s.Amp {
			t.Fatal(p)
		}
	}
	prepare := func() Result {
		data, err := json.Marshal(guideRequest{Amp: &s.Amp, Cab: &cab})
		if err != nil {
			t.Fatal(err)
		}
		return Execute(t.Context(), "prepare", data)
	}
	if x := prepare(); x.Code != "ok" || len(x.Measurements) != 3 || x.Batch != "" {
		t.Fatal(x)
	}
	cab.SHA = strings.Repeat("0", 64)
	if x := prepare(); x.Code != Changed.Error() || len(x.Measurements) > 0 {
		t.Fatal(x)
	}
	check(Changed.Error())
	s.Amp.Role = "amp_cab"
	check(Invalid.Error())
}

func TestSearchLink(t *testing.T) {
	const want = "https://www.tone3000.com/search?format=nam&gear=amp-cab"
	for _, tc := range []struct {
		query string
		audio config.Audio
		want  string
	}{
		{"", config.Audio{}, want},
		{"warm clean", config.Audio{}, want + "&q=warm+clean"},
		{"TestInput clean", config.Audio{InputDevice: "TestInput"}, want},
		{"testinput clean", config.Audio{InputDevice: "TestInput"}, want},
		{"TESTOUTPUT clean", config.Audio{OutputDevice: "TestOutput"}, want},
		{"bad\x00", config.Audio{}, want},
	} {
		if got := SearchLink(tc.query, tc.audio); got != tc.want {
			t.Errorf("%q: %q", tc.query, got)
		}
	}
	// Mapping terms must not rewrite a device name past the guard.
	for _, tc := range []struct {
		query string
		audio config.Audio
		want  string
	}{
		{"highgain_usb clean", config.Audio{InputDevice: "HighGain_USB"}, want},
		{"クリーンout warm", config.Audio{OutputDevice: "クリーンOut"}, want},
		{"クリーン Warm", config.Audio{InputDevice: "HighGain_USB"}, want + "&q=clean+warm"},
	} {
		if got := toneLink(tc.query, tc.audio); got != tc.want {
			t.Errorf("%q: %q", tc.query, got)
		}
	}
}

func guideModelDir(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path, err := config.Init()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append([]byte("model_dir = '"+dir+"'\n"), data...), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestGuideFindOnline(t *testing.T) {
	const want = "https://www.tone3000.com/search?format=nam&gear=amp-cab"
	dir := t.TempDir()
	guideModelDir(t, dir)
	r := Guide(t.Context(), []byte(`{"query":"warm clean"}`))
	if r.Status != "no_nam" || r.NextAction != "find_online" || r.Link != want+"&q=warm+clean" {
		t.Fatalf("%+v", r.GuideResult)
	}
	// The link uses the same terms as discover.
	r = Guide(t.Context(), []byte(`{"query":"クリーン Warm"}`))
	if r.Status != "no_nam" || r.Link != want+"&q=clean+warm" {
		t.Fatalf("%+v", r.GuideResult)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.nam"), []byte(`{"metadata":{"name":"Crunch","gear_type":"Full Rig"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	r = Guide(t.Context(), []byte(`{"query":"warm"}`))
	if r.Status != "alternatives" || r.NextAction != "select_model" || r.Link != "" || len(r.Candidates) != 1 {
		t.Fatalf("%+v", r.GuideResult)
	}
	a := Guide(t.Context(), []byte(`{"query":"crunch"}`)).Candidates[0]
	sel := fmt.Sprintf(`{"query":"absent","amp":{"id":%q,"sha256":%q}}`, a.ID, a.SHA)
	if r := Guide(t.Context(), []byte(sel)); r.Status != NoMatch.Error() || r.Link != "" {
		t.Fatalf("%+v", r.GuideResult)
	}
}

func TestGuideRecordedRole(t *testing.T) {
	dir, _, _ := fixture(t)
	guideModelDir(t, dir)
	creditFile := ""
	files, _ := filepath.Glob(filepath.Join(dir, "*.credit"))
	if len(files) != 1 {
		t.Fatal(files)
	}
	creditFile = files[0]
	name := strings.TrimSuffix(filepath.Base(creditFile), ".credit")
	candidates := func() Asset {
		t.Helper()
		r := Guide(t.Context(), []byte(`{"query":""}`))
		if len(r.Candidates) != 1 {
			t.Fatalf("%+v", r.GuideResult)
		}
		return r.Candidates[0]
	}
	// Without a recorded role the guide still asks.
	a := candidates()
	sel := fmt.Sprintf(`{"amp":{"id":%q,"sha256":%q}}`, a.ID, a.SHA)
	if r := Guide(t.Context(), []byte(sel)); r.NextAction != "confirm_role" || r.Status != Unknown.Error() {
		t.Fatalf("%+v", r.GuideResult)
	}
	raw, err := os.ReadFile(creditFile)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	m["role"] = "amp_cab"
	raw, err = json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(creditFile, raw, 0600); err != nil {
		t.Fatal(err)
	}
	r := Guide(t.Context(), []byte(fmt.Sprintf(`{"query":%q}`, strings.TrimSuffix(name, ".nam"))))
	if r.Status != "candidates" || len(r.Candidates) != 1 || r.Candidates[0].Role != "amp_cab" {
		t.Fatalf("%+v", r.GuideResult)
	}
	a = r.Candidates[0]
	sel = fmt.Sprintf(`{"amp":{"id":%q,"sha256":%q}}`, a.ID, a.SHA)
	if r := Guide(t.Context(), []byte(sel)); r.Status != "ready" || r.PlanResult == nil {
		t.Fatalf("%+v", r.GuideResult)
	}
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	prepare := func(query string) Result {
		return Execute(t.Context(), "prepare", fmt.Appendf(nil, `{"query":%q}`, query))
	}
	for _, q := range []string{"", "absent", "synthe"} {
		if x := prepare(q); len(x.Measurements) != 0 || len(x.Candidates) != 1 {
			t.Fatal(x)
		}
	}
	x := prepare(a.Name)
	if x.Code != "ok" || len(x.Measurements) != 3 || x.Batch != "" || LatestBatchID() != "" {
		t.Fatal(a.Name, x)
	}
	x.Stage()
	if x.Batch == "" || LatestBatchID() != x.Batch {
		t.Fatal(x)
	}
	for _, cmd := range []string{"guide", "prepare"} {
		if x := Execute(t.Context(), cmd, []byte(strings.Replace(sel, "}}", `,"role":"amp_head"}}`, 1))); x.Status != "role_conflict" || x.PlanResult != nil {
			t.Fatal(cmd, x)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "other.nam"), []byte(`{"metadata":{"name":"synthetic"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if x := prepare(a.Name); len(x.Measurements) != 0 || len(x.Candidates) != 2 {
		t.Fatal(x)
	}
}

func TestConfirmedHeadCannotBeStagedAsFullRig(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	dir, c, s := fixture(t)
	guideModelDir(t, dir)
	path := filepath.Join(dir, "synthetic.nam.credit")
	data := fmt.Appendf(nil, `{"author":"Tester","source":"https://www.tone3000.com/tones/test","license":"Test only","sha256":%q,"role":"amp_head"}`, s.Amp.SHA)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Resolve(c, s, config.Preset{}); err != Changed {
		t.Fatal("stale catalog", err)
	}
	req := fmt.Appendf(nil, `{"amp":{"id":%q,"sha256":%q,"role":"amp_cab"}}`, s.Amp.ID, s.Amp.SHA)
	for _, cmd := range []string{"guide", "prepare"} {
		if r := Execute(t.Context(), cmd, req); r.Status != "role_conflict" || r.PlanResult != nil {
			t.Fatal(cmd, r)
		}
	}
	c.Entries[0].ReadCredit()
	if r := Evaluate(c, []PlanSpec{s}, true); r.Code == "ok" || r.Batch != "" || LatestBatchID() != "" {
		t.Fatal(r)
	}
}

func TestGuideSelectedRigDirectoryAsset(t *testing.T) {
	dir, _, s := fixture(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path, err := config.Init()
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(fmt.Appendf(nil, "rig_dir = '%s'\n", dir), cfg...), 0600); err != nil {
		t.Fatal(err)
	}
	req := fmt.Appendf(nil, `{"amp":{"id":%q,"sha256":%q,"role":"amp_cab"}}`, s.Amp.ID, s.Amp.SHA)
	if r := Guide(t.Context(), req); r.Status != "ready" || r.PlanResult == nil {
		t.Fatal(r)
	}
	if r := Execute(t.Context(), "prepare", req); len(r.Measurements) == 0 {
		t.Fatal(r)
	}
}
