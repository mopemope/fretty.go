package library

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mopemope/fretty/internal/config"
)

func TestOverwriteRig(t *testing.T) {
	dir, p := fixture(t)
	original, err := SaveAmpRig(dir, "amp.json", p, false)
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	for i := range 2 {
		q := Clone(original)
		q.InputDB = i + 1
		go func() { _, err := SaveAmpRig("", "", q, true); results <- err }()
	}
	if a, b := <-results, <-results; (a == nil) == (b == nil) {
		t.Fatal(a, b)
	}
	link := filepath.Join(dir, "link.json")
	if err := os.Symlink(original.RigPath, link); err != nil {
		t.Fatal(err)
	}
	original.RigPath = link
	if _, err = SaveAmpRig("", "", original, true); err == nil {
		t.Fatal("replaced symlink")
	}
	if _, err = os.Readlink(link); err != nil {
		t.Fatal(err)
	}
	if _, err = SaveAmpRig(dir, "amp.json", original, false); err == nil {
		t.Fatal("save as overwrote")
	}
}

func TestOverwriteRigThroughSymlinkParent(t *testing.T) {
	dir, p := fixture(t)
	if err := os.MkdirAll(dir+"/live/nested", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("live/nested", dir+"/link"); err != nil {
		t.Fatal(err)
	}
	original, err := SaveAmpRig(dir, "amp.json", p, false)
	if err != nil {
		t.Fatal(err)
	}
	// Give both identical Rig files access to the same relative NAM.
	if err := os.Link(dir+"/test.nam", dir+"/live/test.nam"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(original.RigPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/live/amp.json", data, 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.LoadRig(dir + "/link/../amp.json")
	if err != nil {
		t.Fatal(err)
	}
	loaded.OutputDB = -3
	if _, err = SaveAmpRig("", "", loaded, true); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]int{original.RigPath: p.OutputDB, dir + "/live/amp.json": -3} {
		got, err := config.LoadRig(path)
		if err != nil || got.OutputDB != want {
			t.Errorf("%s: got %d, want %d (%v)", path, got.OutputDB, want, err)
		}
	}
}

func TestLibraryAndSavedAssetThroughSymlinkParent(t *testing.T) {
	dir, p := fixture(t)
	if err := os.MkdirAll(dir+"/live/nested", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("live/nested", dir+"/link"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir+"/test.nam", dir+"/live/test.nam"); err != nil {
		t.Fatal(err)
	}
	base := dir + "/link/.."
	c, err := Scan(base)
	if err != nil || c.Dir != dir+"/live" || len(c.Entries) != 1 {
		t.Fatal(c, err)
	}
	p.Rig.Blocks[0].File = base + "/test.nam"
	saved, err := SaveAmpRig(dir, "amp.json", p, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := saved.Rig.Blocks[0].File; got != dir+"/live/test.nam" {
		t.Fatal(got)
	}
}

func TestSaveRigBelowSymlinkedAncestor(t *testing.T) {
	dir, p := fixture(t)
	if err := os.MkdirAll(dir+"/real/sub/rigs", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real/sub", dir+"/link"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir+"/test.nam", dir+"/real/sub/test.nam"); err != nil {
		t.Fatal(err)
	}
	dest := dir + "/link/rigs"
	p.Rig.Blocks[0].File = dest + "/../test.nam"
	saved, err := SaveAmpRig(dest, "amp.json", p, false)
	if err != nil {
		t.Fatal(err)
	}
	got, err := filepath.EvalSymlinks(saved.Rig.Blocks[0].File)
	if err != nil || got != dir+"/real/sub/test.nam" {
		t.Fatal(got, err)
	}
	if err := os.Link(dir+"/real/sub/test.nam", dest+"/test.nam"); err != nil {
		t.Fatal(err)
	}
	p.Rig.Blocks[0].File = dest + "/test.nam"
	if _, err := SaveAmpRig(dest, "local.json", p, false); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(dir + "/link"); err != nil {
		t.Fatal(err)
	}
	q, err := config.LoadRig(dir + "/real/sub/rigs/local.json")
	if err != nil || q.Rig.Blocks[0].File != dir+"/real/sub/rigs/test.nam" {
		t.Fatal(q, err)
	}
}
