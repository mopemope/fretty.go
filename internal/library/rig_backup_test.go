package library

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/mopemope/fretty/internal/config"
	"github.com/mopemope/fretty/internal/dsp"
)

func writeBackupFixture(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestRigReferenceBackupRoundTrip(t *testing.T) {
	dir, p := fixture(t)
	cfg := config.Config{RigDir: filepath.Join(dir, "rigs"), AssetDirs: config.AssetDirs{ModelDir: dir}}
	if err := os.Mkdir(cfg.RigDir, 0700); err != nil {
		t.Fatal(err)
	}
	p.GainMemory = config.GainMemory{Active: "B", OtherInput: -60, OtherOutput: 12}
	p.Rig.Blocks[0].Role = "preamp"
	p.Rig.Pitch = dsp.Pitch{Semitones: -2, Mix: .8}
	p.Rig.Blocks[0].Source = "https://example.org/tones/3"
	wav, err := hex.DecodeString("524946462600000057415645666d7420100000000100010080bb000000770100020010006461746102000000ff7f")
	if err != nil {
		t.Fatal(err)
	}
	cfg.IRDir = filepath.Join(dir, "irs")
	ir := filepath.Join(cfg.IRDir, "cab.wav")
	writeBackupFixture(t, ir, wav)
	if err := SaveAs(cfg.RigDir, "serial.toml", p); err != nil {
		t.Fatal(err)
	}
	split := Clone(p)
	split.Rig.Mixer = new(dsp.DefaultMixer())
	split.Rig.Mixer.Spread = -15
	split.Rig.Blocks[0].ID, split.Rig.Blocks[0].Branch = "left-stage", "left"
	other := split.Rig.Blocks[0]
	other.ID, other.Branch, other.OutDB = "right-stage", "right", -3
	split.Rig.Blocks = append(split.Rig.Blocks, other, dsp.Block{ID: "cab", Branch: "post", Kind: "ir", Role: "cab", File: ir, Mix: 1})
	nested := filepath.Join(cfg.RigDir, "sub")
	if err := os.Mkdir(nested, 0700); err != nil {
		t.Fatal(err)
	}
	if err := SaveAs(nested, "split.json", split); err != nil {
		t.Fatal(err)
	}

	backup := filepath.Join(dir, "portable.json")
	if err := BackupRigs(cfg, "", backup); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(backup)
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{dir, `"weights"`, `"audio"`, `"full_scale"`, `"tags"`} {
		if bytes.Contains(raw, []byte(private)) {
			t.Fatal("private value in backup", private)
		}
	}
	if !bytes.Contains(raw, []byte("https://example.org/tones/3")) {
		t.Fatal("source was lost")
	}
	if err := BackupRigs(cfg, "serial.toml", backup); !errors.Is(err, os.ErrExist) {
		t.Fatal(err)
	}

	dst := t.TempDir()
	dstDirs := config.AssetDirs{ModelDir: filepath.Join(dst, "models"), IRDir: filepath.Join(dst, "cabinet")}
	writeBackupFixture(t, filepath.Join(dstDirs.IRDir, "cab.wav"), wav)
	writeBackupFixture(t, filepath.Join(dstDirs.ModelDir, "renamed.nam"), []byte(model))
	writeBackupFixture(t, filepath.Join(dstDirs.ModelDir, "other", "test.nam"), []byte(model+" "))
	before, err := os.ReadDir(dst)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := RestoreRigs(dstDirs, backup, "")
	after, readErr := os.ReadDir(dst)
	if err != nil || readErr != nil || len(rows) != 4 || !reflect.DeepEqual(before, after) {
		t.Fatal(rows, err, readErr)
	}
	for _, row := range rows {
		if row.Status != "OK" {
			t.Fatal(row)
		}
	}

	out := filepath.Join(dst, "restored")
	if _, err := RestoreRigs(dstDirs, backup, out); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"serial.toml", "sub/split.json"} {
		a, err := config.LoadRig(filepath.Join(cfg.RigDir, path))
		if err != nil {
			t.Fatal(err)
		}
		b, err := config.LoadRig(filepath.Join(out, path))
		if err != nil {
			t.Fatal(err)
		}
		if a.GainMemory != p.GainMemory || b.GainMemory != p.GainMemory {
			t.Fatal(a.GainMemory, b.GainMemory)
		}
		for i := range a.Rig.Blocks {
			want := filepath.Join(dstDirs.ModelDir, "renamed.nam")
			if a.Rig.Blocks[i].Kind == "ir" {
				want = filepath.Join(dstDirs.IRDir, "cab.wav")
			}
			if filepath.Clean(b.Rig.Blocks[i].File) != want {
				t.Fatal("matched by name instead of hash", b.Rig.Blocks[i])
			}
			a.Rig.Blocks[i].File, b.Rig.Blocks[i].File = "", ""
			a.Rig.Blocks[i].Tags = nil
		}
		if !reflect.DeepEqual(a.Rig, b.Rig) || a.Name != b.Name || a.OutputDB != b.OutputDB || a.InputDB != b.InputDB {
			t.Fatal("round trip changed the Rig", path)
		}
	}
	if _, err := RestoreRigs(dstDirs, backup, out); !errors.Is(err, os.ErrExist) {
		t.Fatal(err)
	}
}

func TestRigReferenceBackupUnresolved(t *testing.T) {
	dir, p := fixture(t)
	cfg := config.Config{RigDir: t.TempDir(), AssetDirs: config.AssetDirs{ModelDir: dir}}
	if err := SaveAs(cfg.RigDir, "ref.json", p); err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(t.TempDir(), "backup.json")
	if err := BackupRigs(cfg, "ref.json", backup); err != nil {
		t.Fatal(err)
	}
	dst := t.TempDir()
	dirs := config.AssetDirs{ModelDir: filepath.Join(dst, "models")}
	out := filepath.Join(dst, "output")
	status := func(want string) {
		t.Helper()
		rows, err := RestoreRigs(dirs, backup, out)
		if err == nil || len(rows) != 1 || rows[0].Status != want || rows[0].Source != "https://example.org/test" {
			t.Fatal(rows, err)
		}
		if _, err := os.Lstat(out); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("partial restore", err)
		}
	}
	status("Missing")
	name := filepath.Join(dirs.ModelDir, "test.nam")
	writeBackupFixture(t, name, []byte(model+" "))
	status("Changed")
	if err := os.Remove(name); err != nil {
		t.Fatal(err)
	}
	writeBackupFixture(t, filepath.Join(dirs.ModelDir, "new1.nam"), []byte(model))
	writeBackupFixture(t, filepath.Join(dirs.ModelDir, "new2.nam"), []byte(model))
	status("Ambiguous")
	if err := os.Symlink(filepath.Join(dirs.ModelDir, "new1.nam"), name); err != nil {
		t.Fatal(err)
	}
	status("Changed")
}

func TestRigReferenceBackupRejectsUnsafeDocument(t *testing.T) {
	dir, p := fixture(t)
	cfg := config.Config{RigDir: t.TempDir(), AssetDirs: config.AssetDirs{ModelDir: dir}}
	p.Rig.Blocks[0].Role = "preamp"
	if err := SaveAs(cfg.RigDir, "ref.json", p); err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(t.TempDir(), "backup.json")
	if err := BackupRigs(cfg, "ref.json", backup); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(backup)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, data string }{
		{"unknown role", strings.Replace(string(data), `"role":"preamp"`, `"role":"invalid"`, 1)},
		{"room on NAM", strings.Replace(string(data), `"role":"preamp"`, `"role":"room"`, 1)},
		{"missing input", strings.Replace(string(data), `"input_db":0,`, "", 1)},
		{"missing output", strings.Replace(string(data), `"output_db":-18,`, "", 1)},
		{"version", strings.Replace(string(data), `"version":1`, `"version":2`, 1)},
		{"corrupt", string(data[1:])},
		{"absolute", strings.Replace(string(data), `"file":"test.nam"`, `"file":"/home/person/test.nam"`, 1)},
		{"escape", strings.Replace(string(data), `"path":"ref.json"`, `"path":"../ref.json"`, 1)},
		{"too deep", strings.Replace(string(data), `"file":"test.nam"`, `"file":"`+strings.Repeat("a/", MaxDepth+1)+`test.nam"`, 1)},
		{"size", strings.Repeat(" ", maxBackupSize+1)},
		{"unknown", strings.Replace(string(data), `"format":`, `"access_token":"private","format":`, 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "never")
			target := filepath.Join(t.TempDir(), "bad.json")
			writeBackupFixture(t, target, []byte(tc.data))
			if _, err := RestoreRigs(cfg.AssetDirs, target, ""); err == nil {
				t.Error("check accepted invalid backup")
			}
			if _, err := RestoreRigs(cfg.AssetDirs, target, out); err == nil {
				t.Fatal("accepted unsafe backup")
			}
			if _, err := os.Lstat(out); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("partial output", err)
			}
		})
	}
	out := filepath.Join(t.TempDir(), "linked")
	if err := os.Symlink(backup, out); err != nil {
		t.Fatal(err)
	}
	if _, err := RestoreRigs(cfg.AssetDirs, out, ""); err == nil {
		t.Fatal("accepted a linked backup")
	}
}

func TestRigReferenceBackupInsideRigDir(t *testing.T) {
	dir, p := fixture(t)
	cfg := config.Config{RigDir: filepath.Join(dir, "rigs"), AssetDirs: config.AssetDirs{ModelDir: dir}}
	if err := os.Mkdir(cfg.RigDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := SaveAs(cfg.RigDir, "clean.json", p); err != nil {
		t.Fatal(err)
	}
	// docs/rig.md writes the backup to the working directory, which may be rig_dir.
	first := filepath.Join(cfg.RigDir, "my-rigs.fretty.json")
	if err := BackupRigs(cfg, "", first); err != nil {
		t.Fatal(err)
	}
	second := filepath.Join(dir, "second.json")
	if err := BackupRigs(cfg, "", second); err != nil {
		t.Fatal(err)
	}
	b, err := readRigBackup(second)
	if err != nil || len(b.Rigs) != 1 || b.Rigs[0].Path != "clean.json" {
		t.Fatal(b, err)
	}
	// Any other file that does not load as a Rig still stops the backup.
	writeBackupFixture(t, filepath.Join(cfg.RigDir, "broken.json"), []byte(`{"format":"other"}`))
	if err := BackupRigs(cfg, "", filepath.Join(dir, "third.json")); err == nil || !strings.Contains(err.Error(), `"broken.json"`) {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(cfg.RigDir, "broken.json")); err != nil {
		t.Fatal(err)
	}
	// An unreadable folder could hold Rigs, so a full backup refuses it.
	private := filepath.Join(cfg.RigDir, "private")
	if err := os.Mkdir(private, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(private, 0700) })
	if f, err := os.Open(private); err == nil {
		f.Close()
		t.Skip("directory permissions are not enforced for this user")
	}
	if err := BackupRigs(cfg, "", filepath.Join(dir, "fourth.json")); err == nil || !strings.Contains(err.Error(), `"private"`) {
		t.Fatal(err)
	}
}

// The scan skips links and deep folders without reading them, so a full
// backup refuses those that could hold Rigs instead of omitting them.
func TestRigReferenceBackupRefusesSkippedRigs(t *testing.T) {
	dir, p := fixture(t)
	cfg := config.Config{RigDir: filepath.Join(dir, "rigs"), AssetDirs: config.AssetDirs{ModelDir: dir}}
	if err := os.Mkdir(cfg.RigDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := SaveAs(cfg.RigDir, "clean.json", p); err != nil {
		t.Fatal(err)
	}
	elsewhere := filepath.Join(dir, "elsewhere")
	if err := os.Mkdir(elsewhere, 0700); err != nil {
		t.Fatal(err)
	}
	if err := SaveAs(elsewhere, "live.json", p); err != nil {
		t.Fatal(err)
	}
	// A link to something that is neither a folder nor a Rig is harmless.
	if err := os.Symlink(filepath.Join(dir, "test.nam"), filepath.Join(cfg.RigDir, "notes.txt")); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out.json")
	if err := BackupRigs(cfg, "", out); err != nil {
		t.Fatal(err)
	}
	for i, link := range []struct{ target, name string }{
		{elsewhere, "live"},
		{filepath.Join(elsewhere, "live.json"), "live.json"},
	} {
		path := filepath.Join(cfg.RigDir, link.name)
		if err := os.Symlink(link.target, path); err != nil {
			t.Fatal(err)
		}
		out := filepath.Join(dir, fmt.Sprintf("link%d.json", i))
		if err := BackupRigs(cfg, "", out); err == nil || !strings.Contains(err.Error(), strconv.Quote(link.name)) {
			t.Fatal(link.name, err)
		}
		if _, err := os.Lstat(out); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("refused backup was written", err)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	deep := cfg.RigDir
	for range MaxDepth + 1 {
		deep = filepath.Join(deep, "d")
	}
	if err := os.MkdirAll(deep, 0700); err != nil {
		t.Fatal(err)
	}
	if err := BackupRigs(cfg, "", filepath.Join(dir, "deep.json")); err == nil || !strings.Contains(err.Error(), depthLimitExceeded) {
		t.Fatal(err)
	}
}

func TestRigBackupRejectsRestoredFileAsDirectory(t *testing.T) {
	dir, p := fixture(t)
	cfg := config.Config{RigDir: t.TempDir(), AssetDirs: config.AssetDirs{ModelDir: dir}}
	if err := SaveAs(cfg.RigDir, "clean.json", p); err != nil {
		t.Fatal(err)
	}
	// Legacy .rig files gain a .json suffix during restore.
	if err := os.Rename(filepath.Join(cfg.RigDir, "clean.json"), filepath.Join(cfg.RigDir, "clean.rig")); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(cfg.RigDir, "clean.rig.json")
	if err := os.Mkdir(nested, 0700); err != nil {
		t.Fatal(err)
	}
	if err := SaveAs(nested, "other.json", p); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "backup.json")
	if err := BackupRigs(cfg, "", out); err == nil || !strings.Contains(err.Error(), "clean.rig.json") {
		t.Fatalf("expected restore path conflict, got %v", err)
	}
	if _, err := os.Lstat(out); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unexpected backup file", err)
	}
}

func TestBackupRestoreUsesPhysicalParent(t *testing.T) {
	dir, p := fixture(t)
	cfg := config.Config{RigDir: t.TempDir(), AssetDirs: config.AssetDirs{ModelDir: dir}}
	if err := SaveAs(cfg.RigDir, "ref.json", p); err != nil {
		t.Fatal(err)
	}
	a, b := t.TempDir(), t.TempDir()
	if err := os.Mkdir(b+"/sub", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(b+"/sub", a+"/link"); err != nil {
		t.Fatal(err)
	}
	base := a + "/link/../"
	if err := BackupRigs(cfg, "ref.json", base+"backup.json"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(a + "/backup.json"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("wrote to lexical parent", err)
	}
	writeBackupFixture(t, a+"/backup.json", []byte("wrong input"))
	if _, err := RestoreRigs(cfg.AssetDirs, base+"backup.json", base+"restored"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(b + "/restored/ref.json"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(a + "/restored"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("restored to lexical parent", err)
	}
	if err := BackupRigs(cfg, "ref.json", a+"/missing/../other.json"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("missing parent", err)
	}
}
