package config

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestXDGSearch(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "relative")
	t.Setenv("XDG_CONFIG_DIRS", "relative:"+home+"/first:"+home+"/second")
	for _, dir := range []string{"second", "first"} {
		path := filepath.Join(home, dir, "fretty", "config.toml")
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, example, 0600); err != nil {
			t.Fatal(err)
		}
		if got, err := DefaultPath(); err != nil || got != path {
			t.Fatalf("got %q, %v", got, err)
		}
	}
	path, err := Init()
	if err != nil || path != filepath.Join(home, ".config/fretty/config.toml") {
		t.Fatalf("init: %q, %v", path, err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("permissions: %v, %v", info, err)
	}
	if err := os.WriteFile(path, []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Init(); !errors.Is(err, os.ErrExist) {
		t.Fatalf("second init: %v", err)
	}
	if _, err := LoadResolved(""); err == nil {
		t.Fatal("replaced or skipped invalid user file")
	}
}

func TestTOMLModelPaths(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", root)
	path, err := Init()
	if err != nil {
		t.Fatal(err)
	}
	base := filepath.Dir(path)
	for _, tc := range []struct{ dir, file, wantDir, wantFile string }{
		{"", "a.nam", "", base + "/a.nam"},
		{"../my models", "sub/a.nam", root + "/my models", root + "/my models/sub/a.nam"},
		{"/data/nam", "a.nam", "/data/nam", "/data/nam/a.nam"},
		{"models", "/other/a.nam", base + "/models", "/other/a.nam"},
		{"models", "", base + "/models", ""},
	} {
		body := strings.Replace(string(example), `model_file = ""`, "model_dir = '"+tc.dir+"'\nmodel_file = '"+tc.file+"'", 1)
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		cfg, err := LoadResolved("")
		if err != nil || cfg.ModelDir != tc.wantDir || cfg.ModelFile != tc.wantFile || cfg.Audio.BlockFrames != 128 {
			t.Fatalf("case %+v: %+v, %v", tc, cfg, err)
		}
	}
}

func TestTOMLStrict(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	for _, tc := range [][2]string{
		{"input_channel = 0", "input_channel = -1"}, {"128", "128.0"}, {"128", "12"},
		{"input_device", "Input_device"}, {"[audio]", "[Audio]"},
		{"[audio]", "unknown = 1\n[audio]"}, {"128", "128\nblock_frames = 64"},
		{"[audio]", "preset_dir = '  '\n[audio]"}, {"[audio]", "rig_dir = 42\n[audio]"},
		{"[audio]", "ir_dir = '  '\n[audio]"}, {"[audio]", "ir_dir = 42\n[audio]"},
		{"[audio]", "model_dir = '  '\n[audio]"}, {"[audio]", "model_dir = 2026-12-01\n[audio]"},
		{"128", "128" + strings.Repeat(" ", maxBytes)},
	} {
		body := strings.Replace(string(example), tc[0], tc[1], 1)
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil {
			t.Errorf("accepted replacement of %q", tc[0])
		}
	}
}

func TestPresetAndRigDirectories(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", root)
	path, err := Init()
	if err != nil {
		t.Fatal(err)
	}
	presets := filepath.Join(root, "fretty", "tones")
	rigs := filepath.Join(root, "my rigs")
	settings := "preset_dir = 'tones'\nrig_dir = '" + rigs + "'\n"
	if err := os.WriteFile(path, append([]byte(settings), example...), 0600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	cfg, err := LoadResolved("")
	if err != nil || cfg.PresetDir != presets || cfg.RigDir != rigs {
		t.Fatal(cfg, err)
	}
	for _, tc := range []struct {
		dir  string
		load func(string) (Preset, error)
		body string
	}{
		{presets, cfg.LoadPreset, `model_file = "amp.nam"`},
		{rigs, cfg.LoadRig, `[[blocks]]
id = "amp"
kind = "nam"
file = "amp.nam"`},
	} {
		if err := os.MkdirAll(filepath.Join(tc.dir, "set"), 0700); err != nil {
			t.Fatal(err)
		}
		write := func(file, name string) {
			t.Helper()
			body := "schema_version = 1\nname = '" + name + "'\ninput_db = 0\noutput_db = 0\n" + tc.body
			if err := os.WriteFile(file, []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
		}
		write(filepath.Join(tc.dir, "tone.toml"), "configured")
		write(filepath.Join(tc.dir, "set", "tone.toml"), "nested")
		write("tone.toml", "local")
		local, err := filepath.Abs("tone.toml")
		if err != nil {
			t.Fatal(err)
		}
		for file, want := range map[string]string{"tone.toml": "configured", "set/tone.toml": "nested", "./tone.toml": "local", local: "local"} {
			got, err := tc.load(file)
			if err != nil || got.Name != want {
				t.Fatalf("%s: got %q, %v", file, got.Name, err)
			}
			if want == "nested" {
				asset := got.ModelFile
				if got.Rig != nil {
					asset = got.Rig.Blocks[0].File
				}
				if asset != filepath.Join(tc.dir, "set", "amp.nam") {
					t.Fatal(asset)
				}
			}
		}
	}
}

func TestConfigDiagnostics(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	for _, tc := range []struct{ from, to, want string }{
		{"128", "[broken", "syntax error at line"},
		{"128", "'private-value'", "audio.block_frames"},
		{"128", "128\nir_dir = 'private-value'", "before [audio]"},
		{"input_channel", "input_chanel", "audio.input_chanel"},
		{`model_file = ""`, `model_file = "   "`, "model_file"},
		{`model_file = ""`, `model_file = "\u0000"`, "model_file"},
		{"[audio]", "preset_dir = \"a\\u0000b\"\n[audio]", "preset_dir"},
	} {
		body := strings.Replace(string(example), tc.from, tc.to, 1)
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		_, err := LoadResolved(path)
		if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), path) || strings.Contains(err.Error(), "private-value") {
			t.Errorf("want %q and config path, got %v", tc.want, err)
		}
	}
	if _, err := loadText(t, strings.Replace(valid, "256", `"private-value"`, 1)); err == nil || !strings.Contains(err.Error(), "audio.block_frames") || strings.Contains(err.Error(), "private-value") {
		t.Fatal(err)
	}
}

func TestBrokenUserConfigDoesNotFallBack(t *testing.T) {
	user, system := t.TempDir(), t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", system)
	if _, err := Init(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_DIRS", system)
	t.Setenv("XDG_CONFIG_HOME", user)
	if err := os.Mkdir(filepath.Join(user, "fretty"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("missing", filepath.Join(user, "fretty/config.toml")); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadResolved(""); !errors.Is(err, os.ErrNotExist) || errors.Is(err, ErrNoConfig) {
		t.Fatal(err)
	}
}

func TestDeviceModelPathKeepsSymlinkParent(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "models/set"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("models/set", filepath.Join(root, "amps")); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "config.toml")
	if err := os.WriteFile(path, []byte(strings.Replace(string(example), `model_file = ""`, `model_file = "amps/../a.nam"`, 1)), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadResolved(path)
	if err != nil || cfg.ModelFile != root+"/amps/../a.nam" {
		t.Fatal(cfg.ModelFile, err)
	}
}

func TestConfigPathsFollowSymlinkParent(t *testing.T) {
	root := t.TempDir()
	real := filepath.Join(root, "real")
	if err := os.MkdirAll(filepath.Join(real, "child"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real/child", filepath.Join(root, "jump")); err != nil {
		t.Fatal(err)
	}
	body := strings.Replace(string(example), `model_file = ""`, `model_file = "capture.nam"`, 1)
	if err := os.WriteFile(filepath.Join(real, "config.toml"), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	for dir, content := range map[string]string{root: "wrong", real: "expected"} {
		if err := os.WriteFile(filepath.Join(dir, "capture.nam"), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := LoadResolved(root + "/jump/../config.toml")
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(cfg.ModelFile)
	if err != nil || string(content) != "expected" {
		t.Fatalf("model_file %q: want capture next to config, got %q (%v)", cfg.ModelFile, content, err)
	}
}

func TestTOMLAudioDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	const minimal = "schema_version = 1\n[audio]\ninput_device = 'in'\noutput_device = 'out'\n"
	for _, tc := range []struct {
		fields          string
		channel, frames int
	}{
		{"", 0, 128},
		{"input_channel = 0\nblock_frames = 64\n", 0, 64},
		{"input_channel = 1\nsample_rate_hz = 48000\nblock_frames = 512\n", 1, 512},
	} {
		if err := os.WriteFile(path, []byte(minimal+tc.fields), 0600); err != nil {
			t.Fatal(err)
		}
		cfg, err := Load(path)
		if err != nil || cfg.Audio != (Audio{InputDevice: "in", OutputDevice: "out", InputChannel: tc.channel, SampleRateHz: 48000, BlockFrames: tc.frames}) || cfg.ModelFile != "" {
			t.Fatal(cfg, err)
		}
	}
	for _, fields := range []string{"sample_rate_hz = 44100", "sample_rate_hz = 48000.0", "input_channel = '0'", "block_frames = false"} {
		if err := os.WriteFile(path, []byte(minimal+fields), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil {
			t.Fatalf("accepted %s", fields)
		}
	}
}

func TestSaveSetupAtomic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private", "config.toml")
	in := Audio{InputDevice: "in", OutputDevice: "out", InputChannel: 1}
	errs := make(chan error, 2)
	for range 2 {
		go func() { errs <- SaveSetup(path, in) }()
	}
	a, b := <-errs, <-errs
	if !(a == nil && errors.Is(b, os.ErrExist) || b == nil && errors.Is(a, os.ErrExist)) {
		t.Fatal(a, b)
	}
	for file, perm := range map[string]os.FileMode{path: 0600, filepath.Dir(path): 0700} {
		if info, err := os.Stat(file); err != nil || info.Mode().Perm() != perm {
			t.Fatal(file, info, err)
		}
	}
	cfg, err := Load(path)
	if err != nil || cfg.InputDB != 0 || cfg.OutputDB != 0 || cfg.Audio.InputChannel != 1 || cfg.ModelFile != "" {
		t.Fatal(cfg, err)
	}
	link := filepath.Join(filepath.Dir(path), "link.toml")
	if err := os.Symlink("missing", link); err != nil {
		t.Fatal(err)
	}
	if err := SaveSetup(link, in); !errors.Is(err, os.ErrExist) {
		t.Fatal(err)
	}
	if dest, err := os.Readlink(link); err != nil || dest != "missing" {
		t.Fatal(dest, err)
	}
}

func TestSetupPublication(t *testing.T) {
	system := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_DIRS", system)
	path, err := UserPath()
	if err != nil {
		t.Fatal(err)
	}
	audio := Audio{InputDevice: `in'"\port`, OutputDevice: "out"}
	if err := SaveSetup(path+".json", audio); err == nil {
		t.Fatal("accepted JSON destination")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := SaveSetupContext(ctx, path, audio); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := DefaultPath(); !errors.Is(err, ErrNoConfig) {
		t.Fatal(err)
	}
	// A system administrator installs a configuration during review.
	sys := filepath.Join(system, "fretty", "config.toml")
	if err := SaveSetup(sys, audio); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(sys)
	if err != nil {
		t.Fatal(err)
	}
	if err := SaveSetup(path, Audio{InputDevice: "other", OutputDevice: "other"}); !errors.Is(err, os.ErrExist) {
		t.Fatal(err)
	}
	if files, err := os.ReadDir(filepath.Dir(path)); err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
	if after, err := os.ReadFile(sys); err != nil || string(after) != string(before) {
		t.Fatal("system config changed", err)
	}
	cfg, err := LoadResolved("")
	if err != nil || cfg.Audio.InputDevice != audio.InputDevice {
		t.Fatal(cfg, err)
	}
}

func TestDownloadDir(t *testing.T) {
	home := t.TempDir()
	cfg := filepath.Join(home, "cfg")
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("XDG_DOWNLOAD_DIR", "/abs/dl")
	if got, err := DownloadDir(); err != nil || got != "/abs/dl" {
		t.Fatalf("got %q, %v", got, err)
	}
	t.Setenv("XDG_DOWNLOAD_DIR", "")
	if got, err := DownloadDir(); err != nil || got != filepath.Join(home, "Downloads") {
		t.Fatalf("missing file: got %q, %v", got, err)
	}
	if err := os.MkdirAll(cfg, 0700); err != nil {
		t.Fatal(err)
	}
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(cfg, "user-dirs.dirs"), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("# comment\nXDG_DESKTOP_DIR=\"$HOME/Desktop\"\nXDG_DOWNLOAD_DIR=\"$HOME/ダウンロード\"\n")
	if got, err := DownloadDir(); err != nil || got != filepath.Join(home, "ダウンロード") {
		t.Fatalf("user-dirs: got %q, %v", got, err)
	}
	write("XDG_DOWNLOAD_DIR=\"relative/dl\"\n")
	if got, err := DownloadDir(); err != nil || got != filepath.Join(home, "Downloads") {
		t.Fatalf("relative: got %q, %v", got, err)
	}
	t.Setenv("XDG_DOWNLOAD_DIR", "relative")
	if got, err := DownloadDir(); err != nil || got != filepath.Join(home, "Downloads") {
		t.Fatalf("relative env: got %q, %v", got, err)
	}
	t.Setenv("XDG_DOWNLOAD_DIR", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "")
	if got, err := DownloadDir(); err == nil {
		t.Fatalf("no home: got %q", got)
	}
}

func TestAssetDirectoriesFollowSymlinkParent(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(root+"/live/nested", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("live/nested", root+"/link"); err != nil {
		t.Fatal(err)
	}
	path := root + "/config.toml"
	const dirs = "model_dir='link/..'\nir_dir='link/../irs'\nrig_dir='link/../rigs'\npreset_dir='link/../presets'\n"
	body := strings.Replace(string(example), `model_file = ""`, dirs+`model_file = "amp.nam"`, 1)
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadResolved(path)
	if err != nil {
		t.Fatal(err)
	}
	live := root + "/live"
	if cfg.ModelFile != live+"/amp.nam" || cfg.IRDir != live+"/irs" || cfg.RigDir != live+"/rigs" || cfg.PresetDir != live+"/presets" {
		t.Fatalf("resolved %q %+v", cfg.ModelFile, cfg.LibraryDirectories())
	}
}

func TestConfigParentLinkAfterParentStep(t *testing.T) {
	root, settings := t.TempDir(), t.TempDir()
	if err := os.Mkdir(root+"/sub", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(settings, root+"/settings"); err != nil {
		t.Fatal(err)
	}
	body := strings.Replace(string(example), `model_file = ""`, `model_dir = "."`, 1)
	if err := os.WriteFile(settings+"/config.toml", []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadResolved(root + "/sub/../settings/config.toml")
	if err != nil || cfg.ModelDir != settings {
		t.Fatal(cfg.ModelDir, err)
	}
}
