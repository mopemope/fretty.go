package library

import (
	"bytes"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/mopemope/fretty/internal/assetpath"
	"github.com/mopemope/fretty/internal/config"
	"github.com/mopemope/fretty/internal/dsp"
)

const (
	rigBackupFormat  = "fretty-rig-references"
	rigBackupVersion = 1
	maxBackupRigs    = 128
	maxBackupSize    = 1 << 20
)

type rigBackup struct {
	Format  string         `json:"format"`
	Version int            `json:"version"`
	Rigs    []rigReference `json:"rigs"`
}

type rigReference struct {
	Memory config.GainMemory `json:"gain_memory,omitzero"`

	Path     string  `json:"path"`
	Name     string  `json:"name"`
	InputDB  *int    `json:"input_db"`
	OutputDB *int    `json:"output_db"`
	Rig      dsp.Rig `json:"rig"`
}

// mayHoldRigs reports a symbolic link named like a Rig or pointing to a folder.
func mayHoldRigs(path string) bool {
	if isRigBackupName(path) {
		return true
	}
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

type RestoreReference struct {
	Rig, Stage, Path, Status, Source string
}

// BackupRigs writes only FretTTY Rig settings and asset references. An
// optional name selects a Rig relative to rig_dir. The destination is new.
func BackupRigs(cfg config.Config, name, out string) error {
	dirs := cfg.AssetDirs
	if cfg.RigDir == "" {
		return errors.New("Set rig_dir in the FretTTY config")
	}
	root, err := assetpath.Clean(cfg.RigDir)
	if err != nil {
		return err
	}
	if !dsp.DirectAssetPath(root) {
		return errors.New("Choose a regular rig_dir without symbolic links")
	}
	var names []string
	if name != "" {
		names = []string{name}
	} else {
		catalog, err := ScanWithDirs(root, dirs)
		if err != nil {
			return err
		}
		for _, excluded := range catalog.Exclusions {
			if excluded.Reason == unreadableDirectory || excluded.Reason == depthLimitExceeded {
				return fmt.Errorf("Cannot inspect folder %q: %s", catalog.RelativePath(excluded.Path), excluded.Reason)
			}
			// A linked folder or Rig file would also be omitted silently.
			if excluded.Reason == symbolicLink && mayHoldRigs(excluded.Path) {
				return fmt.Errorf("Cannot inspect %q: %s", catalog.RelativePath(excluded.Path), excluded.Reason)
			}
			if excluded.Kind != "rig" {
				continue
			}
			// An earlier reference backup saved under rig_dir is not a Rig.
			if _, err := readRigBackup(excluded.Path); err == nil {
				continue
			}
			return fmt.Errorf("Cannot inspect Rig %q: %s", catalog.RelativePath(excluded.Path), excluded.Reason)
		}
		for _, entry := range catalog.Entries {
			if entry.Kind == "rig" {
				names = append(names, catalog.RelativePath(entry.Path))
			}
		}
	}
	if len(names) == 0 || len(names) > maxBackupRigs {
		return fmt.Errorf("Select 1 to %d Rigs", maxBackupRigs)
	}
	backup := rigBackup{Format: rigBackupFormat, Version: rigBackupVersion, Rigs: make([]rigReference, 0, len(names))}
	for _, name := range names {
		if !validBackupPath(name) || !isRigBackupName(name) {
			return errors.New("Choose a Rig path relative to rig_dir")
		}
		path := filepath.Join(root, name)
		if err := directRegular(path); err != nil {
			return err
		}
		p, err := config.LoadRigWithDirs(path, dirs)
		if err != nil {
			return err
		}
		ref := rigReference{Memory: p.GainMemory, Path: name, Name: p.Name, InputDB: &p.InputDB, OutputDB: &p.OutputDB, Rig: *p.Rig}
		ref.Rig.FullScale = nil
		for i, block := range ref.Rig.Blocks {
			ref.Rig.Blocks[i], err = backupBlock(dirs, block)
			if err != nil {
				return fmt.Errorf("%q stage %q: %w", name, block.ID, err)
			}
		}
		backup.Rigs = append(backup.Rigs, ref)
	}
	if err := backup.validate(); err != nil {
		return err
	}
	data, err := json.Marshal(backup)
	if err != nil {
		return err
	}
	if len(data) >= maxBackupSize {
		return errors.New("Rig backup exceeds 1 MiB")
	}
	return publishBackup(out, append(data, '\n'))
}

func backupBlock(dirs config.AssetDirs, b dsp.Block) (dsp.Block, error) {
	root, err := backupAssetRoot(dirs, b.Kind)
	if err != nil {
		return dsp.Block{}, err
	}
	file, err := assetpath.Clean(b.File)
	if err != nil {
		return dsp.Block{}, err
	}
	rel, err := filepath.Rel(root, file)
	if err != nil || !validBackupPath(rel) {
		return dsp.Block{}, errors.New("Place the asset under its configured model_dir or ir_dir")
	}
	path := filepath.Join(root, rel)
	if err := directRegular(path); err != nil {
		if !errors.Is(err, os.ErrNotExist) || !validBackupHash(b.SHA256) {
			return dsp.Block{}, err
		}
		// Preserve a previously pinned reference even if its file has gone.
	} else {
		data, hash, err := b.ReadAsset()
		if err != nil {
			return dsp.Block{}, err
		}
		b.SHA256 = hash
		if b.Kind == "nam" && !b.ToneAsset && (b.Author == "" || b.Source == "" || b.License == "") {
			var e Entry
			if e.metadata(data) == nil {
				if b.Author == "" {
					b.Author = e.Author
				}
				if b.Source == "" {
					b.Source = e.Source
				}
				if b.License == "" {
					b.License = e.License
				}
			}
		}
	}
	b.File = rel
	b.Calibrate, b.SendCalibrated = false, false
	b.Tags = nil
	if !publicBackupSource(b.Source) {
		b.Source = ""
	}
	if !backupText(b.Author) {
		b.Author = ""
	}
	if !backupText(b.License) {
		b.License = ""
	}
	return b, nil
}

func backupAssetRoot(dirs config.AssetDirs, kind string) (string, error) {
	var root string
	switch kind {
	case "nam":
		root = dirs.ModelDir
	case "ir":
		root = dirs.IRDir
	}
	if root == "" {
		return "", fmt.Errorf("Set an asset directory for %s", kind)
	}
	return assetpath.Clean(root)
}

// Check and restore share one bounded catalog and the same file verification.
// Check uses only private DSP instances and performs no writes.
func RestoreRigs(dirs config.AssetDirs, file, outDir string) ([]RestoreReference, error) {
	backup, err := readRigBackup(file)
	if err != nil {
		return nil, err
	}
	folders := []string{dirs.ModelDir, dirs.IRDir}
	for _, folder := range folders {
		if folder == "" {
			continue
		}
		path, err := assetpath.Clean(folder)
		if err != nil {
			return nil, err
		}
		info, err := backupPathInfo(path)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		if err == nil && !info.IsDir() {
			return nil, errors.New("Choose a regular asset directory")
		}
	}
	catalog, err := scan(folders, dirs, true)
	if err != nil {
		return nil, err
	}
	byPath := make(map[string]Entry)
	byHash := make(map[[2]string][]Entry)
	for _, e := range catalog.Entries {
		if e.Kind != "nam" && e.Kind != "ir" {
			continue
		}
		root, err := backupAssetRoot(dirs, e.Kind)
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(root, e.Path)
		if err != nil || !validBackupPath(rel) || !dsp.DirectAssetPath(e.Path) {
			continue
		}
		byPath[e.Path] = e
		key := [2]string{e.Kind, e.Hash}
		byHash[key] = append(byHash[key], e)
	}

	var results []RestoreReference
	resolved := make([]config.Preset, len(backup.Rigs))
	unresolved := false
	var rigErrs []error
	for i, ref := range backup.Rigs {
		p := config.Preset{GainMemory: ref.Memory, Name: ref.Name, InputDB: *ref.InputDB, OutputDB: *ref.OutputDB, Rig: &ref.Rig}
		valid := true
		for j, b := range p.Rig.Blocks {
			root, err := backupAssetRoot(dirs, b.Kind)
			status := "Missing"
			if err == nil {
				key := [2]string{b.Kind, strings.ToLower(b.SHA256)}
				path := filepath.Join(root, b.File)
				match := byPath[path]
				switch {
				case match.Kind == b.Kind && match.Hash == key[1]:
					b.File, status = match.Path, "OK"
				case !errors.Is(directRegular(path), os.ErrNotExist):
					status = "Changed"
				case len(byHash[key]) == 1:
					b.File, status = byHash[key][0].Path, "OK"
				case len(byHash[key]) > 1:
					status = "Ambiguous"
				}
			}
			results = append(results, RestoreReference{ref.Path, b.ID, ref.Rig.Blocks[j].File, status, b.Source})
			p.Rig.Blocks[j] = b
			valid = valid && status == "OK"
		}
		if !valid {
			unresolved = true
			continue
		}
		// Probe checks current DSP compatibility and re-reads each pin before
		// the caller can publish any restored files.
		if err := probeRig(p); err != nil {
			rigErrs = append(rigErrs, fmt.Errorf("%q: %w", ref.Path, err))
		}
		resolved[i] = p
	}
	if unresolved {
		rigErrs = append(rigErrs, errors.New("Resolve the listed references and try again"))
	}
	if err := errors.Join(rigErrs...); err != nil || outDir == "" {
		return results, err
	}
	return results, publishRestoredRigs(outDir, backup.Rigs, resolved)
}

func validBackupPath(name string) bool {
	return fs.ValidPath(name) && name != "." && len(name) <= 512 &&
		strings.Count(name, "/") <= MaxDepth && !strings.ContainsAny(name, `\:`) &&
		strings.IndexFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) < 0
}

func validBackupHash(hash string) bool {
	if len(hash) != 64 {
		return false
	}
	_, err := hex.DecodeString(hash)
	return err == nil
}

func isRigBackupName(name string) bool {
	return slices.Contains([]string{".rig", ".json", ".toml"}, strings.ToLower(filepath.Ext(name))) && !isTemporaryRig(filepath.Base(name))
}

func backupText(s string) bool {
	return len(s) <= 1024 && !strings.HasPrefix(strings.TrimSpace(s), "/") &&
		!strings.Contains(s, `:\`) && strings.IndexFunc(s, func(r rune) bool { return !unicode.IsPrint(r) }) < 0
}

func publicBackupSource(source string) bool {
	if source == "" {
		return true
	}
	u, err := url.Parse(source)
	return err == nil && len(source) <= 1024 && (u.Scheme == "https" || u.Scheme == "http") &&
		u.Hostname() != "" && u.User == nil && !u.ForceQuery && u.RawQuery == "" && !strings.Contains(source, "#")
}

func restoredRigName(path string) string {
	if strings.EqualFold(filepath.Ext(path), ".rig") {
		return path + ".json"
	}
	return path
}

func (b rigBackup) validate() error {
	if b.Format != rigBackupFormat || b.Version != rigBackupVersion {
		return errors.New("Unsupported FretTTY Rig backup format or version")
	}
	if len(b.Rigs) == 0 || len(b.Rigs) > maxBackupRigs {
		return errors.New("Invalid Rig backup record count")
	}
	seen := make(map[string]bool, len(b.Rigs))
	for _, ref := range b.Rigs {
		name := restoredRigName(ref.Path)
		if !validBackupPath(ref.Path) || !isRigBackupName(ref.Path) || seen[name] ||
			strings.TrimSpace(ref.Name) == "" || !backupText(ref.Name) ||
			len(ref.Rig.Blocks) == 0 || len(ref.Rig.Blocks) > 8 {
			return errors.New("Invalid or duplicate Rig backup record")
		}
		if ref.InputDB == nil || *ref.InputDB < dsp.MinGainDB || *ref.InputDB > dsp.MaxGainDB ||
			ref.OutputDB == nil || *ref.OutputDB < dsp.MinGainDB || *ref.OutputDB > dsp.MaxGainDB {
			return fmt.Errorf("Missing or invalid input_db or output_db in Rig %q", ref.Path)
		}
		seen[name] = true
		for _, b := range ref.Rig.Blocks {
			if !validBackupPath(b.File) || !validBackupHash(b.SHA256) || (b.Kind != "nam" && b.Kind != "ir") ||
				strings.TrimSpace(b.ID) == "" || !backupText(b.ID) || !backupText(b.Author) ||
				!backupText(b.License) || !publicBackupSource(b.Source) ||
				b.Calibrate || b.SendCalibrated || len(b.Tags) != 0 {
				return errors.New("Invalid Rig backup stage reference")
			}
			if err := config.ValidateBlockRole(b.Kind, b.Role); err != nil {
				return fmt.Errorf("%q stage %q: %w", ref.Path, b.ID, err)
			}
		}
	}
	// A restored .rig may gain the name of another record's parent directory.
	for _, ref := range b.Rigs {
		for dir := filepath.Dir(restoredRigName(ref.Path)); dir != "."; dir = filepath.Dir(dir) {
			if seen[dir] {
				return fmt.Errorf("Cannot restore %q as both a Rig and a directory", dir)
			}
		}
	}
	return nil
}

func backupPathInfo(path string) (os.FileInfo, error) {
	var info os.FileInfo
	parent := "/"
	for part := range strings.SplitSeq(strings.TrimPrefix(path, "/"), "/") {
		parent = filepath.Join(parent, part)
		entry, err := os.Lstat(parent)
		if err != nil {
			return nil, err
		}
		if entry.Mode()&os.ModeSymlink != 0 || parent != path && !entry.IsDir() {
			return nil, errors.New("Choose a path without symbolic links")
		}
		info = entry
	}
	return info, nil
}

func directRegular(path string) error {
	info, err := backupPathInfo(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("Choose a regular file")
	}
	return nil
}

func readRigBackup(path string) (rigBackup, error) {
	var b rigBackup
	path, err := assetpath.Clean(path)
	if err != nil {
		return b, err
	}
	if err := directRegular(path); err != nil {
		return b, err
	}
	f, err := os.Open(path)
	if err != nil {
		return b, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxBackupSize+1))
	if err != nil {
		return b, err
	}
	if len(data) > maxBackupSize {
		return b, errors.New("Rig backup exceeds 1 MiB")
	}
	dec := jsontext.NewDecoder(bytes.NewReader(data))
	for {
		tok, err := dec.ReadToken()
		if err == io.EOF {
			break
		}
		if err != nil || tok.Kind() == 'n' || dec.StackDepth() > 16 {
			return b, errors.New("Invalid Rig backup JSON")
		}
	}
	if err := json.Unmarshal(data, &b, json.RejectUnknownMembers(true)); err != nil {
		return b, err
	}
	return b, b.validate()
}

func newBackupDestination(path string) (dir, target string, err error) {
	if path == "" {
		return "", "", errors.New("Specify a new output path")
	}
	target, err = assetpath.Clean(path)
	if err != nil {
		return "", "", err
	}
	dir = filepath.Dir(target)
	if err = directDirectory(dir); err != nil {
		return "", "", err
	}
	if _, err = os.Lstat(target); err == nil {
		return "", "", fs.ErrExist
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", "", err
	}
	return dir, target, nil
}

func directDirectory(dir string) error {
	if !dsp.DirectAssetPath(dir) {
		return errors.New("Choose an existing output parent without symbolic links")
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("Choose an existing output directory")
	}
	return nil
}

func publishBackup(path string, data []byte) error {
	dir, target, err := newBackupDestination(path)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".fretty-backup-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Link(f.Name(), target)
}

func publishRestoredRigs(path string, refs []rigReference, presets []config.Preset) error {
	parent, target, err := newBackupDestination(path)
	if err != nil {
		return err
	}
	stage, err := os.MkdirTemp(parent, ".fretty-restore-*")
	if err != nil {
		return err
	}
	defer func() {
		if stage != "" {
			_ = os.RemoveAll(stage)
		}
	}()
	for i, p := range presets {
		name := restoredRigName(refs[i].Path)
		dir := filepath.Join(stage, filepath.Dir(name))
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
		if err := saveAs(dir, filepath.Base(name), p, false); err != nil {
			return fmt.Errorf("Restore %q: %w", name, err)
		}
	}
	if err := publishRigDirectory(stage, target); err != nil {
		return err
	}
	stage = ""
	return nil
}
