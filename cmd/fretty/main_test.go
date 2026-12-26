package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mopemope/fretty/internal/config"
	"github.com/mopemope/fretty/internal/dsp"
)

func TestRun(t *testing.T) {
	dir := t.TempDir()
	file := func(name, body string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	validate := func(path string) []string { return []string{"config", "validate", "--file", path} }
	const body = `{"schema_version":1,"audio":{"input_device":"private","output_device":"out","input_channel":1,"sample_rate_hz":48000,"block_frames":256},"model_file":"missing.nam"}`
	const success = "Configuration format valid. Devices, models and playback were not tested.\n"
	for _, tc := range []struct {
		name string
		args []string
		code int
		out  string
	}{
		{"empty", nil, 0, usage},
		{"help", []string{"help"}, 0, usage},
		{"flag", []string{"--help"}, 0, usage},
		{"short help", []string{"-h"}, 0, usage},

		{"MIDI path", []string{"tui", "--file", "x", "--rig", "r", "--library", "d", "--midi", "/dev/zero"}, 2, ""},
		{"MIDI requires library", []string{"tui", "--file", "x", "--rig", "r", "--midi", "/dev/snd/midiC0D0"}, 2, ""},
		{"MIDI syntax", []string{"tui", "--file", "missing", "--rig", "r", "--library", "d", "--midi", "/dev/snd/midiC0D0"}, 1, ""},
		{"demo requires terminal", []string{"tui", "--demo"}, 1, ""},
		{"demo rejects device config", []string{"tui", "--demo", "--file", "example"}, 2, ""},
		{"missing model", validate(file("valid", body)), 0, success},
		{"example", validate("../../examples/config.json"), 0, success},
		{"missing file", validate(filepath.Join(dir, "missing")), 1, ""},
		{"syntax", validate(file("broken", body+"!")), 1, ""},
		{"value", validate(file("bad", strings.Replace(body, "256", "13", 1))), 1, ""},
		{"model check missing path", []string{"model", "check", "--file"}, 2, ""},
		{"model check empty path", []string{"model", "check", "--file", ""}, 2, ""},
		{"model check extra", []string{"model", "check", "--file", "x", "--diagnostics", "report"}, 2, ""},
		{"model check wrong flag", []string{"model", "check", "-f", "x"}, 2, ""},
		{"nam missing path", []string{"nam", "--file"}, 2, ""},
		{"nam empty path", []string{"nam", "--file", ""}, 2, ""},
		{"nam extra args", []string{"nam", "--file", "example", "extra"}, 2, ""},
		{"nam missing config", []string{"nam", "--file", filepath.Join(dir, "missing")}, 1, ""},
		{"nam empty model", []string{"nam", "--file", "../../examples/config.json"}, 1, ""},
		{"nam blank model", []string{"nam", "--file", file("blank", strings.Replace(body, "missing.nam", "  ", 1))}, 1, ""},
		{"bypass missing path", []string{"bypass", "--file"}, 2, ""},
		{"bypass missing config", []string{"bypass", "--file", filepath.Join(dir, "missing")}, 1, ""},
		{"bypass with model", []string{"bypass", "--file", file("with-model", body)}, 1, ""},
		{"bypass default", []string{"bypass", "--file", file("default", strings.NewReplacer("private", "default", "missing.nam", "").Replace(body))}, 1, ""},
		{"play", []string{"play"}, 2, ""},
		{"extra", []string{"version", "x"}, 2, ""},
		{"no path", []string{"config", "validate", "--file"}, 2, ""},
		{"empty path", validate(""), 2, ""},
		{"wrong flag", []string{"config", "validate", "-f", "x"}, 2, ""},
		{"extra path", append(validate("x"), "y"), 2, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, errs bytes.Buffer
			code := run(tc.args, &out, &errs)
			if code != tc.code || (errs.Len() > 0) != (tc.code != 0) || strings.Contains(errs.String(), "private") {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, out.String(), errs.String())
			}
			if out.String() != tc.out {
				t.Fatalf("stdout=%q want %q", out.String(), tc.out)
			}
		})
	}
}

func TestVersion(t *testing.T) {
	var out, errs bytes.Buffer
	code := run([]string{"version"}, &out, &errs)
	version, build, ok := strings.Cut(out.String(), "\n")
	if code != 0 || errs.Len() != 0 || !ok || version == "" || version == "(devel)" || build != "NAM build: "+dsp.NAMBuild+"\n" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out.String(), errs.String())
	}
}

func TestPresetCommand(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	preset := write("clean.json", `{"schema_version":1,"name":"Clean","model_file":"amps/clean.nam","input_db":0,"output_db":-6}`)
	cfg := "../../examples/config.json"
	raw, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	conflict := write("conflict.json", strings.Replace(string(raw), `""`, `"amp.nam"`, 1))
	report := filepath.Join(dir, "report.json")
	// A buffer cannot pass the TUI's terminal check, even with a valid preset.
	for _, tc := range []struct {
		args []string
		code int
		msg  string
	}{
		{[]string{"tui", "--file", cfg, "--rig", "../../examples/rig.json", "--library", dir, "--diagnostics", report}, 1, "terminal"},
		{[]string{"tui", "--file", cfg, "--rig", "../../examples/rig.json", "--library", "--diagnostics", report}, 1, "terminal"},
		{[]string{"tui", "--file", cfg, "--library"}, 1, "Library editing"},
		{[]string{"tui", "--file", cfg, "--riff"}, 2, "Usage"},
		{[]string{"tui", "--file", cfg, "--riff", "--compare", "a.nam", "b.nam"}, 1, "terminal"},
		{[]string{"tui", "--file", conflict, "--riff", "--compare", "a.nam", "b.nam"}, 1, "Clear model_file"},
		{[]string{"tui", "--file", cfg, "--riff", "--compare", "a.nam"}, 2, "Usage"},
		{[]string{"tui", "--file", cfg, "--riff", "--compare", "a.nam", " "}, 2, "Usage"},
		// Comparison uses neither a preset nor a Rig. Never drop them silently.
		{[]string{"tui", "--file", cfg, "--preset", preset, "--riff", "--compare", "a.nam", "b.nam"}, 2, "Usage"},
		{[]string{"tui", "--file", cfg, "--rig", "../../examples/rig.json", "--riff", "--compare", "a.nam", "b.nam"}, 2, "Usage"},
		{[]string{"tui", "--file", cfg, "--rig", "../../examples/rig.json", "--full-scale-dbu", "10", "--riff", "--compare", "a.nam", "b.nam"}, 2, "Usage"},
		{[]string{"tui", "--file", cfg, "--compare", "a.nam", "b.nam"}, 2, "Usage"},
		{[]string{"tui", "--file", cfg, "--riff", "--compare", "a.nam", "b.nam", "--diagnostics", report}, 2, "Usage"},
		{[]string{"nam", "--file", cfg, "--riff", "--compare", "a.nam", "b.nam"}, 2, "Usage"},
		{[]string{"tui", "--file", cfg, "--preset", preset, "--block-frames", "128", "--diagnostics", report}, 1, "terminal"},
		{[]string{"tui", "--file", cfg, "--preset", preset, "--oversample", "2", "--block-frames", "128"}, 1, "terminal"},
		{[]string{"tui", "--file", cfg, "--oversample", "2"}, 2, "NAM"},
		{[]string{"nam", "--file", cfg, "--oversample", "2"}, 1, "model_file"},
		{[]string{"nam", "--file", cfg, "--oversample", "4"}, 1, "model_file"},
		{[]string{"tui", "--file", cfg, "--preset", preset, "--oversample", "4"}, 1, "terminal"},
		{[]string{"tui", "--file", cfg, "--preset", preset, "--oversample", "auto"}, 1, "terminal"},
		{[]string{"nam", "--file", cfg, "--oversample", "8"}, 2, "Usage"},
		{[]string{"bypass", "--file", cfg, "--oversample", "2"}, 2, "Usage"},
		{[]string{"tui", "--file", cfg, "--block-frames", "0"}, 2, "--block-frames"},
		{[]string{"tui", "--file", cfg, "--block-frames", "127"}, 2, "--block-frames"},
		{[]string{"tui", "--file", cfg, "--block-frames", "abc"}, 2, "--block-frames"},
		{[]string{"tui", "--file", cfg, "--block-frames"}, 2, "Usage"},
		{[]string{"tui", "--file", cfg, "--preset", preset, "--riff"}, 1, "terminal"},
		{[]string{"tui", "--file", cfg, "--preset"}, 2, "Usage"},
		{[]string{"tui", "--file", cfg, "--preset", ""}, 2, "Usage"},
		{[]string{"tui", "--file", cfg, "--preset", preset, "--preset", preset}, 2, "Usage"},
		{[]string{"nam", "--file", cfg, "--preset", preset}, 2, "Usage"},
		{[]string{"bypass", "--file", cfg, "--preset", preset}, 2, "Usage"},
		{[]string{"tui", "--file", conflict, "--preset", preset}, 1, "Clear model_file"},
		{[]string{"tui", "--file", cfg, "--preset", cfg}, 1, "preset:"},
		{[]string{"tui", "--file", cfg, "--preset", filepath.Join(dir, "missing")}, 1, "preset:"},
		{[]string{"tui", "--file", cfg, "--preset", preset}, 1, "terminal"},
		{[]string{"tui", "--file", cfg, "--preset", preset, "--diagnostics", report}, 1, "terminal"},
	} {
		var out, stderr bytes.Buffer
		code := run(tc.args, &out, &stderr)
		if code != tc.code || out.Len() != 0 || !(strings.Contains(stderr.String(), tc.msg) || tc.msg == "terminal" && strings.Contains(stderr.String(), "make build-audio")) {
			t.Fatalf("%v: %d %q %q", tc.args, code, out.String(), stderr.String())
		}
	}
	if _, err := os.Stat(report); !os.IsNotExist(err) {
		t.Fatal("unexpected diagnostics file", err)
	}
}

func TestDiagnosticsCompare(t *testing.T) {
	const file = "../../internal/diagnostics/testdata/v1.json"
	for _, tc := range []struct {
		files []string
		code  int
	}{{[]string{file}, 2}, {[]string{file, file}, 0}, {[]string{file, "no\nfile"}, 1}} {
		var out, stderr bytes.Buffer
		if code := run(append([]string{"diagnostics", "compare"}, tc.files...), &out, &stderr); code != tc.code || (code == 0) != (strings.Count(out.String(), "tui/nam") == 2) || (code == 0) != (stderr.Len() == 0) || strings.Contains(stderr.String(), "no\nfile") {
			t.Fatal(code, out.String(), stderr.String())
		}
	}
}

func TestRigCheck(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("XDG_CONFIG_DIRS", dir)
	path := filepath.Join(dir, "test.json")
	model, err := os.ReadFile("../../internal/nam/testdata/synthetic.nam")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "test.nam"), model, 0600); err != nil {
		t.Fatal(err)
	}
	const block = `{"kind":"nam","id":"amp","file":"test.nam","mix":1}`
	for i, blocks := range []string{block, block + "," + block, strings.Replace(block, "1", "null", 1), strings.Replace(block, "1", "2", 1), strings.Replace(block, "1", `1,"mix":0`, 1), strings.Replace(block, "mix", "Mix", 1), strings.Repeat(block+",", 8) + block, "", strings.Repeat(" ", 65536) + block} {
		if err = os.WriteFile(path, []byte(`{"schema_version":1,"name":"n","input_db":0,"output_db":0,"blocks":[`+blocks+`]}`), 0600); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		code := run([]string{"rig", "check", "--file", path}, &out, &out)
		if (code == 0) != (i == 0) {
			t.Fatal(i, out.String())
		}
	}
}

func TestCalibratedRig(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("XDG_CONFIG_DIRS", dir)
	path := filepath.Join(dir, "rig.json")
	if err := os.WriteFile(filepath.Join(dir, "a.nam"), []byte(`{"version":"0.5.4","architecture":"Linear","sample_rate":48000,"config":{"receptive_field":1,"bias":false},"metadata":{"input_level_dbu":0,"loudness":-20},"weights":[1]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"schema_version":1,"name":"test","input_db":0,"output_db":0,"gate":{"enabled":true},"master":{"bass_db":2},"blocks":[{"id":"x","kind":"nam","file":"a.nam","calibrate":true,"normalize":true,"eq":{"position":"pre","bands":[{"enabled":true},{},{},{},{},{}]}}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"rig", "check", "--file", path}
	var out bytes.Buffer
	if run(args, &out, &out) == 0 {
		t.Fatal("guessed scale")
	}
	out.Reset()
	if run(append(args, "--full-scale-dbu", "3"), &out, &out) != 0 || !strings.Contains(out.String(), "IN +3.00 / OUT +2.00") {
		t.Fatal(out.String())
	}
}

func TestLibraryFieldFilter(t *testing.T) {
	dir := t.TempDir()
	for name, author := range map[string]string{"other.nam": "Aya", "aya.nam": "Other"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(`{"metadata":{"modeled_by":"`+author+`","gear_model":"JCM800 Lead"}}`), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var out, stderr bytes.Buffer
	for _, query := range []string{"kind:nam author:aya", "model:jcm800 author:aya", "JCM800 author:aya"} {
		out.Reset()
		if run([]string{"library", "list", "--dir", dir, "--filter", query}, &out, &stderr) != 0 || !strings.Contains(out.String(), "other.nam") || strings.Contains(out.String(), "aya.nam") {
			t.Fatal(out.String(), stderr.String())
		}
	}
}

func TestWarnRigLocations(t *testing.T) {
	var out bytes.Buffer
	warnRig(&out, config.Preset{Rig: &dsp.Rig{Blocks: []dsp.Block{
		{Kind: "nam", Role: "amp_cab"},
		{Kind: "ir", Role: "cab", Branch: "left"},
		{Kind: "ir", Role: "cab", Branch: "right"},
	}}})
	if strings.Count(out.String(), "Warning:") != 2 ||
		!strings.Contains(out.String(), "left stage 1 amp_cab feeds stage 2 cab IR") ||
		!strings.Contains(out.String(), "right stage 1 amp_cab feeds stage 3 cab IR") {
		t.Fatal(out.String())
	}
}

func TestDiagnosticsSummary(t *testing.T) {
	const file = "../../internal/diagnostics/testdata/v4.json"
	nodes := filepath.Join(t.TempDir(), "nodes.json")
	if err := os.WriteFile(nodes, []byte(`[{"at_ms":0,"node":1,"err":5},{"at_ms":8,"node":1,"err":7}]`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args []string
		code int
	}{
		{[]string{"summary", file, "--nodes", nodes}, 0},
		{[]string{"summary", file, "--nodes"}, 2},
		{[]string{"summary", file, "--nodes", ""}, 2},
		{[]string{"summary", file, "--nodes", file}, 1},
		{[]string{"summary", file}, 0}, {[]string{"summary"}, 2}, {[]string{"summary", file, file}, 2},
		{[]string{"summary", "../../internal/diagnostics/testdata/v1.json"}, 1},
		{[]string{"compare", file, file}, 1},
	} {
		var out, stderr bytes.Buffer
		code := run(append([]string{"diagnostics"}, tc.args...), &out, &stderr)
		if code == 0 && len(tc.args) == 4 && (!strings.Contains(strings.Join(strings.Fields(out.String()), " "), "1 0.000 8.000 2 — —") || !strings.Contains(out.String(), "mute_split=—")) {
			t.Fatal("invented legacy measurements", out.String())
		}
		if code != tc.code || (code == 0) != strings.Contains(out.String(), "gapless=1 fallback=2") || (code == 0) != (stderr.Len() == 0) {
			t.Fatal(code, out.String(), stderr.String())
		}
	}
}

func TestXDGCommands(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", root)
	t.Setenv("XDG_CONFIG_DIRS", root+"/empty")
	check := func(want int, args ...string) string {
		t.Helper()
		var out, errs bytes.Buffer
		if code := run(args, &out, &errs); code != want {
			t.Fatalf("%v: code %d, %s", args, code, errs.String())
		}
		return out.String()
	}
	check(1, "config", "validate")
	path := strings.TrimSpace(check(0, "config", "init"))
	if path != filepath.Join(root, "fretty/config.toml") {
		t.Fatal(path)
	}
	check(0, "config", "validate")
	check(1, "nam")
	check(1, "library", "list")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append([]byte("model_dir = '../models'\n"), data...), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "models"), 0700); err != nil {
		t.Fatal(err)
	}
	check(0, "library", "list", "--filter", "test")
	if err := os.WriteFile(path, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	check(0, "config", "validate", "--file", "../../examples/config.json")
	check(0, "library", "list", "--dir", root+"/models")
}

func TestRigCheckXDGAssetDirs(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", root)
	path, err := config.Init()
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append([]byte("model_dir = '../models'\nir_dir = '../irs'\nrig_dir = '..'\n"), body...), 0600); err != nil {
		t.Fatal(err)
	}
	model, err := os.ReadFile("../../internal/nam/testdata/synthetic.nam")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "models")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "amp.nam"), model, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "amp.nam"), []byte("wrong model"), 0600); err != nil {
		t.Fatal(err)
	}
	irs := filepath.Join(root, "irs")
	if err := os.Mkdir(irs, 0700); err != nil {
		t.Fatal(err)
	}
	// One 48 kHz mono PCM impulse, present only in ir_dir.
	wav := []byte("RIFF\x26\x00\x00\x00WAVEfmt \x10\x00\x00\x00" +
		"\x01\x00\x01\x00\x80\xbb\x00\x00\x00\x77\x01\x00\x02\x00\x10\x00data\x02\x00\x00\x00\x00\x40")
	if err := os.WriteFile(filepath.Join(irs, "cab.wav"), wav, 0600); err != nil {
		t.Fatal(err)
	}
	rig := filepath.Join(root, "test.toml")
	const spec = `schema_version = 1
name = "test"
input_db = 0
output_db = 0
[[blocks]]
id = "amp"
kind = "nam"
file = "amp.nam"
[[blocks]]
id = "cab"
kind = "ir"
file = "cab.wav"
`
	if err := os.WriteFile(rig, []byte(spec), 0600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if run([]string{"rig", "check", "--file", "test.toml"}, &out, &out) != 0 {
		t.Fatal(out.String())
	}
}

func TestConfigPathsAndExplicitLibrary(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", root)
	path, err := config.Init()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	settings := "model_dir = '../my amps'\nir_dir = 'irs'\npreset_dir = 'presets'\nrig_dir = 'rigs'\n"
	body := settings + strings.Replace(string(data), `model_file = ""`, `model_file = "head.nam"`, 1)
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	check := func(args ...string) string {
		t.Helper()
		var out, errs bytes.Buffer
		if code := run(args, &out, &errs); code != 0 || errs.Len() != 0 {
			t.Fatalf("%v: %d %s", args, code, errs.String())
		}
		return out.String()
	}
	paths := check("config", "paths")
	for _, want := range []string{path, root + "/my amps/head.nam", root + "/fretty/irs", root + "/fretty/presets", root + "/fretty/rigs"} {
		if !strings.Contains(paths, want) {
			t.Fatal(paths)
		}
	}
	if strings.Contains(paths, "YOUR_") {
		t.Fatal("printed device identifiers")
	}
	t.Chdir(root)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if got := check("config", "paths", "--file", "fretty/config.toml"); got != paths {
		t.Fatal(got)
	}
	if err := os.Mkdir("my amps", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("my amps/head.nam", []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, folder := range []string{"irs", "presets", "rigs"} {
		if err := os.Mkdir(filepath.Join("fretty", folder), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile("fretty/irs/cab.wav", []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := check("library", "list", "--file", path); !strings.Contains(got, "head.nam") || !strings.Contains(got, "cab.wav") {
		t.Fatal(got)
	}
	if got := check("library", "list", "--file", path, "--dir", "my amps"); !strings.Contains(got, "head.nam") || strings.Contains(got, "cab.wav") {
		t.Fatal(got)
	}
}

func TestExplicitTUIModel(t *testing.T) {
	root := t.TempDir()
	configDir, cwd := filepath.Join(root, "settings"), filepath.Join(root, "cwd")
	for _, dir := range []string{filepath.Join(configDir, "models"), cwd} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(configDir, "config.toml")
	body := []byte("model_file = 'previous.nam'\nmodel_dir = 'models'\nschema_version = 1\n[audio]\ninput_device = 'in'\noutput_device = 'out'\n")
	if err := os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	model, err := os.ReadFile("../../internal/nam/testdata/synthetic.nam")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(configDir, "models", "local.nam"), model, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cwd, "broken.nam"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	overflow := `{"version":"0.5.4","architecture":"Linear","sample_rate":48000,"config":{"receptive_field":513,"bias":true},"weights":[` + strings.Repeat("0,", 512) + `3e38,3.4e38]}`
	if err := os.WriteFile(filepath.Join(cwd, "overflow.nam"), []byte(overflow), 0600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(cwd)
	base := []string{"tui", "--file", path}
	for _, tc := range []struct {
		model, want string
	}{
		{"local.nam", "no such file or directory"},
		{"broken.nam", "Cannot initialize NAM model"},
		{"overflow.nam", "Non-finite output"},
	} {
		var out, stderr bytes.Buffer
		if code := run(append(base, "--model", tc.model), &out, &stderr); code != 1 || out.Len() != 0 ||
			!strings.Contains(stderr.String(), tc.want) || !strings.Contains(stderr.String(), "try BYPASS") {
			t.Fatal(code, out.String(), stderr.String())
		}
	}
	if err := os.WriteFile("local.nam", model, 0600); err != nil {
		t.Fatal(err)
	}
	var out, stderr bytes.Buffer
	if code := run(append(base, "--model", "local.nam", "--block-frames", "256"), &out, &stderr); code != 1 ||
		!(strings.Contains(stderr.String(), "requires a terminal") || strings.Contains(stderr.String(), "make build-audio")) {
		t.Fatal(code, out.String(), stderr.String())
	}
	for _, extra := range [][]string{{}, {""}, {"--rig"}, {"local.nam", "--block-frames", "65"}, {"local.nam", "--block-frames", "256", "--library"}} {
		out.Reset()
		stderr.Reset()
		if code := run(append(append(base, "--model"), extra...), &out, &stderr); code != 2 {
			t.Fatal(extra, code, out.String(), stderr.String())
		}
	}
	for _, other := range [][]string{{"--rig", "rig.toml"}, {"--preset", "preset.toml"}, {"--riff"}, {"--demo"}, {"--library"}} {
		for _, opts := range [][]string{
			append([]string{"--model", "local.nam"}, other...),
			append(append([]string{}, other...), "--model", "local.nam"),
		} {
			stderr.Reset()
			if code := run(append(base, opts...), &out, &stderr); code != 2 {
				t.Fatal(opts, code, out.String(), stderr.String())
			}
		}
	}
	for _, key := range []string{"--library", "--preset", "--rig", "--file"} {
		stderr.Reset()
		if code := run([]string{"tui", key, "--model"}, &out, &stderr); code != 2 {
			t.Fatal(key, code, out.String(), stderr.String())
		}
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(body, after) {
		t.Fatal("device configuration changed", err)
	}
}

func TestRigReferenceCommandsAreOffline(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", root)
	cfg, err := config.Init()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	data = append([]byte("rig_dir = 'rigs'\nmodel_dir = 'models'\n"), data...)
	if err := os.WriteFile(cfg, data, 0600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(cfg)
	for _, name := range []string{"rigs", "models"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	asset, err := os.ReadFile("../../internal/nam/testdata/synthetic.nam")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "models", "head.nam"), asset, 0600); err != nil {
		t.Fatal(err)
	}
	const rig = `{"schema_version":1,"name":"portable","input_db":0,"output_db":-18,"blocks":[{"id":"amp","kind":"nam","file":"head.nam"}]}`
	if err := os.WriteFile(filepath.Join(dir, "rigs", "rig.json"), []byte(rig), 0600); err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(root, "backup.json")
	dst := filepath.Join(root, "restored")
	for _, args := range [][]string{
		{"rig", "backup", "--out", backup},
		{"rig", "restore", "--config", cfg, "--file", backup, "--check"},
		{"rig", "restore", "--file", backup, "--out-dir", dst},
	} {
		var out, errs bytes.Buffer
		if code := run(args, &out, &errs); code != 0 || errs.Len() != 0 || out.Len() == 0 {
			t.Fatal(args, code, out.String(), errs.String())
		}
	}
	if _, err := config.LoadRig(filepath.Join(dst, "rig.json")); err != nil {
		t.Fatal(err)
	}
}

func TestAmpCLISelection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	const body = "model_file = 'configured.nam'\nmodel_dir = 'models'\nschema_version = 1\n[audio]\ninput_device = 'in'\noutput_device = 'out'\n"
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	base := []string{"tui", "--file", path}
	model := "../../internal/nam/testdata/synthetic.nam"
	for _, tc := range []struct {
		args     []string
		code     int
		prepared bool
	}{
		{nil, 0, false}, {[]string{"--model", model}, 0, true}, {[]string{"--library"}, 1, false},
		{[]string{"--library", "--model", model}, 2, false}, {[]string{"--model", model, "--library"}, 2, false},
	} {
		var stderr bytes.Buffer
		invoked := false
		code := runCLI(append(base, tc.args...), io.Discard, &stderr, func(cfg config.Config, _ io.Writer, interactive bool, diagnostics string, m *dsp.Mono) error {
			invoked = true
			if !interactive || diagnostics != "" || cfg.ConfiguredLibrary || cfg.LibraryDir != "" || cfg.Rig != nil || (m != nil) != tc.prepared {
				t.Fatal(tc.args, cfg)
			}
			if m != nil {
				if !m.Muted() || !strings.HasSuffix(cfg.ModelFile, "/"+model) {
					t.Fatal(cfg.ModelFile)
				}
			} else if cfg.ModelFile != filepath.Join(filepath.Dir(path), "models", "configured.nam") {
				t.Fatal(cfg.ModelFile)
			}
			return nil
		})
		if code != tc.code || invoked != (code == 0) || code == 1 && !strings.Contains(stderr.String(), "Library editing") {
			t.Fatal(tc.args, code, stderr.String())
		}
	}
}

func TestTUIAI(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("schema_version = 1\n[audio]\ninput_device = 'in'\noutput_device = 'out'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	calls := 0
	play := func(c config.Config, _ io.Writer, terminal bool, report string, m *dsp.Mono) error {
		calls++
		if !c.StartAI || !terminal || report != "" || m != nil {
			t.Fatal("unexpected playback options")
		}
		return nil
	}
	base := []string{"tui", "--file", path}
	if runCLI(append(base, "--ai"), io.Discard, io.Discard, play) != 0 || calls != 1 {
		t.Fatal(calls)
	}
	for _, args := range [][]string{{"nam", "--ai"}, {"tui", "--library", "--ai"}, {"tui", "--ai", "--diagnostics", "a"}, {"tui", "--ai", "--rig", "a"}} {
		if runCLI(args, io.Discard, io.Discard, play) != 2 || calls != 1 {
			t.Fatal(args)
		}
	}
}

func TestCommandHelp(t *testing.T) {
	for _, topic := range []string{"tui", "config", "recording", "rig", "model", "library", "diagnostics", "bypass", "nam"} {
		for _, args := range [][]string{{"help", topic}, {topic, "--help"}, {topic, "-h"}} {
			var out, errs bytes.Buffer
			if run(args, &out, &errs) != 0 || errs.Len() != 0 || !strings.Contains(out.String(), "fretty "+topic+" ") || (topic == "tui" && !strings.Contains(out.String(), "--demo")) {
				t.Fatalf("%v: %s %s", args, out.String(), errs.String())
			}
		}
	}
}

func TestProtocolCommandHelp(t *testing.T) {
	for _, topic := range []string{"tone", "mcp"} {
		var out, errs bytes.Buffer
		if run([]string{"help", topic}, &out, &errs) != 0 || errs.Len() != 0 || !strings.Contains(out.String(), "fretty "+topic+" ") {
			t.Errorf("%s: %s %s", topic, out.String(), errs.String())
		}
		if printCommandHelp([]string{topic, "--help"}, &out) {
			t.Errorf("intercepted %s protocol arguments", topic)
		}
	}
}

func TestNAMDefaultQuality(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "nam.json")
	raw, err := os.ReadFile("../../examples/config.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, bytes.Replace(raw, []byte(`""`), []byte(`"amp.nam"`), 1), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ command, request, want string }{
		{"nam", "", "2"}, {"nam", "1", ""}, {"nam", "2", "2"}, {"nam", "4", "4"}, {"nam", "auto", "auto"},
		{"tui", "", ""}, {"tui", "2", "2"},
	} {
		args := []string{tc.command, "--file", cfg}
		if tc.request != "" {
			args = append(args, "--oversample", tc.request)
		}
		calls := 0
		var stderr bytes.Buffer
		code := runCLI(args, io.Discard, &stderr, func(c config.Config, _ io.Writer, interactive bool, _ string, m *dsp.Mono) error {
			calls++
			if c.Oversample != tc.want || interactive != (tc.command == "tui") || m != nil {
				t.Errorf("%v got %q interactive=%v prepared=%v", args, c.Oversample, interactive, m != nil)
			}
			return nil
		})
		if code != 0 || calls != 1 {
			t.Errorf("%v code=%d calls=%d %s", args, code, calls, stderr.String())
		}
	}
}

func TestCompareFactorsCLI(t *testing.T) {
	base := []string{"tui", "--file", "../../examples/config.json", "--riff", "--compare-factors", "amp.nam"}
	calls := 0
	play := func(cfg config.Config, _ io.Writer, interactive bool, diagnostics string, m *dsp.Mono) error {
		calls++
		if !interactive || !cfg.Riff || !cfg.ExtendedRiff || !cfg.MatchRMS || cfg.Compare != [2]string{"amp.nam", "amp.nam"} || cfg.CompareFactors != [2]int{2, 4} || cfg.Oversample != "" || diagnostics != "" || m != nil {
			t.Fatalf("unexpected comparison %+v", cfg)
		}
		return nil
	}
	if runCLI(append(base, "2", "4", "--extended"), io.Discard, io.Discard, play) != 0 || calls != 1 {
		t.Fatal("factor comparison was not selected")
	}
	for _, args := range [][]string{{}, {"1"}, {"1", "1"}, {"2", "auto"}, {"0", "4"}, {"2", "8"}, {"1", "4", "--diagnostics", "output"}, {"1", "2", "--extended", "--extended"}} {
		if runCLI(append(base, args...), io.Discard, io.Discard, play) != 2 || calls != 1 {
			t.Fatalf("accepted %v", args)
		}
	}
}

func TestSubcommandHelp(t *testing.T) {
	for _, arg := range []string{"help tui extra", "help config unknown", "help config paths extra"} {
		if printCommandHelp(strings.Fields(arg), io.Discard) {
			t.Fatal(arg)
		}
	}
	for _, command := range []string{"config setup", "config paths", "config validate", "model check", "library list", "diagnostics summary", "diagnostics compare", "rig restore", "recording play", "recording list", "recording select-di", "recording clear-di"} {
		for _, args := range [][]string{strings.Fields(command + " --help"), strings.Fields(command + " -h"), strings.Fields("help " + command)} {
			var out, errs bytes.Buffer
			if code := run(args, &out, &errs); code != 0 || errs.Len() != 0 || !strings.Contains(out.String(), "fretty "+command) {
				t.Fatalf("%v: %d %s %s", args, code, out.String(), errs.String())
			}
			for _, line := range strings.Split(out.String(), "\n") {
				if strings.Contains(line, "fretty ") && !strings.Contains(line, "fretty "+command) {
					t.Fatalf("unrelated usage: %s", line)
				}
			}
		}
	}
	for _, args := range [][]string{{"tui", "--demo", "--help"}, {"tui", "--file", "missing", "-h"}, {"tui", "--help", "--demo"}} {
		var out, errs bytes.Buffer
		if runCLI(args, &out, &errs, nil) != 0 || errs.Len() != 0 || !strings.Contains(out.String(), "silent demo") {
			t.Fatal(args, out.String(), errs.String())
		}
	}
	for _, topic := range []string{"tone", "mcp"} {
		if printCommandHelp([]string{topic, "--stdio", "--help"}, io.Discard) {
			t.Fatal(topic)
		}
	}
}

func TestFactorGuidance(t *testing.T) {
	for tail, want := range map[string]string{"": "two distinct", "amp.nam 2 2": "1, 2, 4", "amp.nam 3 1": "two distinct", "amp.nam 1 4 --match-rms": "RMS automatically"} {
		var out, errs bytes.Buffer
		args := strings.Fields("tui --riff --compare-factors " + tail)
		if runCLI(args, &out, &errs, nil) != 2 || out.Len() != 0 || !strings.Contains(errs.String(), want) || strings.Count(errs.String(), "\n") != 1 {
			t.Fatal(args, out.String(), errs.String())
		}
	}
}

func TestReampCLI(t *testing.T) {
	base := []string{"tui", "--file", "../../examples/config.json", "--reamp"}
	calls := 0
	play := func(c config.Config, _ io.Writer, interactive bool, d string, m *dsp.Mono) error {
		calls++
		if !interactive || !c.Riff || c.ReampDI != "take.wav" || c.Compare != [2]string{"a", "b"} || !c.Blind || !c.MatchLoudness || d != "" || m != nil {
			t.Fatal(c)
		}
		return nil
	}
	if runCLI(append(base, "take.wav", "a", "b", "--blind", "--match-loudness"), io.Discard, io.Discard, play) != 0 || calls != 1 {
		t.Fatal(calls)
	}
	for _, tail := range []string{"take.wav a --bpm 241", "take.wav a --bpm 0", "", "take.wav", "take.wav a --blind", "take.wav a b --blind --blind", "take.wav a b --riff", "take.wav a b --diagnostics path"} {
		if runCLI(append(base, strings.Fields(tail)...), io.Discard, io.Discard, play) != 2 || calls != 1 {
			t.Fatal(tail)
		}
	}
}

func TestMisplacedReampFlags(t *testing.T) {
	for _, flag := range []string{"--reamp", "--blind", "--match-loudness"} {
		for _, prefix := range []string{"--diagnostics", "--rig", "--preset"} {
			args := []string{"tui", "--file", "../../examples/config.json", prefix, flag}
			called := false
			code := runCLI(args, io.Discard, io.Discard, func(config.Config, io.Writer, bool, string, *dsp.Mono) error { called = true; return nil })
			if code != 2 || called {
				t.Errorf("%v: exit %d playback=%v", args, code, called)
			}
		}
	}
}

func TestReampTempoCLI(t *testing.T) {
	for _, tail := range []string{"a --bpm 90", "a b --blind --bpm 90"} {
		args := append([]string{"tui", "--file", "../../examples/config.json", "--reamp", "take.wav"}, strings.Fields(tail)...)
		called := false
		if runCLI(args, io.Discard, io.Discard, func(c config.Config, _ io.Writer, _ bool, _ string, _ *dsp.Mono) error {
			called = true
			if c.ReampBPM != 90 {
				t.Fatal(c.ReampBPM)
			}
			return nil
		}) != 0 || !called {
			t.Fatal(tail)
		}
	}
}

func TestDoctorOffline(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_DATA_HOME", filepath.Join(root, "data"))
	t.Setenv("XDG_CONFIG_HOME", root)
	t.Setenv("XDG_CONFIG_DIRS", root)
	path := filepath.Join(root, "dev.json")
	data := `{"schema_version":1,"audio":{"input_device":"private-name","output_device":"YOUR_OUTPUT","input_channel":0,"sample_rate_hz":48000,"block_frames":128},"model_file":"missing.nam"}`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if code := runCLI([]string{"doctor", "--file", path}, &out, &out, nil); code != 1 {
		t.Fatal(code)
	}
	for _, want := range []string{"Audio build", "audio.output_device", "Model", "Recordings"} {
		if !strings.Contains(out.String(), want) {
			t.Fatal(out.String())
		}
	}
	if strings.Contains(out.String(), "private-name") {
		t.Fatal("printed identifier")
	}
	if _, err := os.Stat(filepath.Join(root, "data")); !os.IsNotExist(err) {
		t.Fatal("created recording path")
	}
	valid := strings.Replace(strings.Replace(data, "YOUR_OUTPUT", "test-output", 1), "missing.nam", "", 1)
	if err := os.WriteFile(path, []byte(valid), 0600); err != nil {
		t.Fatal(err)
	}
	want := 1
	if setupCGO {
		want = 0
	}
	out.Reset()
	if code := doctor(path, &out); code != want || !strings.Contains(out.String(), "Device names · OK") {
		t.Fatal(code, out.String())
	}
	t.Setenv("XDG_DATA_HOME", "relative")
	out.Reset()
	if doctor(path, &out) != 1 || !strings.Contains(out.String(), "Invalid recording path") {
		t.Fatal(out.String())
	}
}

func TestRecordingCompareCLI(t *testing.T) {
	for _, tail := range []string{"", "--config config.json", "--config", "--blind", "--config --blind", "--file x", "--config x extra"} {
		args := append([]string{"recording", "compare"}, strings.Fields(tail)...)
		var stderr bytes.Buffer
		code := runCLI(args, io.Discard, &stderr, nil)
		if tail == "" || tail == "--config config.json" {
			if code != 1 || !strings.Contains(stderr.String(), "terminal") {
				t.Fatal(tail, code, stderr.String())
			}
		} else if code != 2 {
			t.Fatal(tail, code)
		}
	}
}

func TestPlaybackOptionsNeedPaths(t *testing.T) {
	for _, flag := range []string{"--diagnostics", "--file", "--rig", "--preset", "--library", "--model"} {
		for _, path := range []string{"--demo", "--library", "--riff", "--compare", "--compare-factors", "--unknown", "  "} {
			args := []string{"tui", flag, path}
			if flag != "--file" {
				args = []string{"tui", "--file", "../../examples/config.json", flag, path}
			}
			called := false
			code := runCLI(args, io.Discard, io.Discard, func(config.Config, io.Writer, bool, string, *dsp.Mono) error { called = true; return nil })
			if code != 2 || called {
				t.Errorf("%v: exit %d playback=%v", args, code, called)
			}
		}
	}
}

func TestToneSubcommandHelp(t *testing.T) {
	for _, name := range []string{"evaluate", "import", "match", "search", "guide", "history", "compare", "similar", "shape", "refine", "plan"} {
		var out, errs bytes.Buffer
		if run([]string{"help", "tone", name}, &out, &errs) != 0 || errs.Len() != 0 || !strings.Contains(out.String(), "fretty tone "+name+" ") {
			t.Fatalf("%s: %s %s", name, out.String(), errs.String())
		}
	}
	if printCommandHelp([]string{"help", "tone", "unknown"}, io.Discard) {
		t.Fatal("unknown tone command")
	}
}

func TestUnusedMissingParentDoesNotBlockConfigOrBypass(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/config.toml"
	const body = "schema_version=1\npreset_dir='missing/../presets'\n[audio]\ninput_device='a'\noutput_device='b'\n"
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"config", "validate", "--file", path}, {"bypass", "--file", path}} {
		var stderr bytes.Buffer
		called := false
		code := runCLI(args, io.Discard, &stderr, func(cfg config.Config, _ io.Writer, _ bool, _ string, _ *dsp.Mono) error {
			called = true
			if cfg.PresetDir != dir+"/missing/../presets" {
				t.Errorf("changed unresolved path to %q", cfg.PresetDir)
			}
			return nil
		})
		if code != 0 || called != (args[0] == "bypass") {
			t.Errorf("%v: code %d, called %t, %s", args, code, called, stderr.String())
		}
	}
}

func TestDoctorExcludesPhysicalModelParent(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	if err := os.Mkdir(b+"/sub", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(b+"/sub", a+"/link"); err != nil {
		t.Fatal(err)
	}
	path := a + "/config.toml"
	const body = "schema_version=1\nmodel_file='link/../amp.nam'\n[audio]\ninput_device='a'\noutput_device='b'\n"
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_DATA_HOME", b)
	var out bytes.Buffer
	doctor(path, &out)
	if !strings.Contains(out.String(), "outside the workspace and asset folders") {
		t.Fatal(out.String())
	}
}
