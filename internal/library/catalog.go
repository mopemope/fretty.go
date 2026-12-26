// Package library indexes local file references without constructing DSP models.
package library

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/mopemope/fretty/internal/assetcredit"
	"github.com/mopemope/fretty/internal/assetpath"
	"github.com/mopemope/fretty/internal/config"
	"github.com/mopemope/fretty/internal/dsp"
)

// unreadableDirectory marks a subfolder the scan could not open. Rig backup
// refuses it because Rigs inside would otherwise be omitted silently.
const unreadableDirectory = "Unreadable directory"

// The scan skips these without inspecting their contents.
const (
	symbolicLink       = "Symbolic link"
	depthLimitExceeded = "Directory depth limit exceeded"
)

const (
	MaxEntries = 4096
	MaxDepth   = 8
	MaxBytes   = 512 << 20
)

// SavedStage contains only the reference and provenance stored in the Rig.
// Path is resolved at scan time, even if the asset is absent.
type SavedStage struct {
	Path, Kind, Branch, Role        string
	Author, Source, License, SHA256 string
}

type Entry struct {
	SampleRate                                                               float64 `json:"-"` // Declared header only. Zero means unavailable.
	soundKey                                                                 [32]byte
	layoutKey                                                                string
	InputDB, OutputDB                                                        int // Saved gains for the Rig preview.
	CreditState                                                              assetcredit.State
	dirs                                                                     config.AssetDirs // Reopen a Rig with the same bases used during inspection.
	Stages                                                                   []SavedStage
	Path, Kind, Name, Author, Make, Gear, Model, Source, License, Hash, Role string
	Tags                                                                     []string
	Bytes                                                                    int64
	Favorite                                                                 bool
	Recent                                                                   int
}

type Exclusion struct {
	Path, Reason string
	Kind         string // Scan classification. "rig" includes presets, "" means unknown.
}

type Catalog struct {
	configPath  string
	directories [4]config.DirectorySetting
	folders     []string // One explicit root or four configured slots, including missing directories.
	roots       []string
	editor      bool // Keep the configured Library open so missing paths can be repaired and rescanned.
	dirs        config.AssetDirs
	Dir         string
	Entries     []Entry
	Skipped     int
	Exclusions  []Exclusion
}

func (c *Catalog) skip(path, kind, reason string) {
	if len(reason) > 512 {
		reason = strings.ToValidUTF8(reason[:512], "") + "…"
	}
	c.Exclusions = append(c.Exclusions, Exclusion{Path: path, Reason: reason, Kind: kind})
	c.Skipped = len(c.Exclusions)
}

func Scan(dir string) (*Catalog, error) {
	return ScanWithDirs(dir, config.AssetDirs{})
}

func ScanWithDirs(dir string, dirs config.AssetDirs) (*Catalog, error) {
	c, err := scan([]string{dir}, dirs, false)
	if err != nil {
		return nil, err
	}
	c.directories = config.Config{AssetDirs: c.dirs}.LibraryDirectories()
	return c, nil
}

// ScanConfig combines the configured folders under one traversal budget.
// An explicit directory keeps the original single-folder behavior.
func ScanConfig(cfg config.Config) (*Catalog, error) {
	return scanConfig(cfg, false)
}

// ScanEditor can represent a configuration with no available asset roots.
// Explicit --library overrides still require an existing directory.
func ScanEditor(cfg config.Config) (*Catalog, error) {
	return scanConfig(cfg, true)
}

func configFolders(cfg config.Config) []string {
	if cfg.LibraryDir != "" {
		return []string{cfg.LibraryDir}
	}
	return []string{cfg.RigDir, cfg.ModelDir, cfg.IRDir, cfg.PresetDir}
}

// ScanToneAssets takes a fresh snapshot for one tone request. An empty
// kind includes both NAM and IR. All roots still contribute to scan limits.
func ScanToneAssets(ctx context.Context, cfg config.Config, kind string) (*Catalog, error) {
	return scanKind(ctx, configFolders(cfg), cfg.AssetDirs, false, scanOptions{
		depth:   MaxDepth,
		include: func(k string) bool { return (k == "nam" || k == "ir") && (kind == "" || kind == k) },
	})
}

func scanConfig(cfg config.Config, editor bool) (*Catalog, error) {
	folders := configFolders(cfg)
	c, err := scan(folders, cfg.AssetDirs, editor)
	if err != nil {
		return nil, err
	}
	c.configPath = cfg.SourcePath
	c.directories = cfg.LibraryDirectories()
	return c, nil
}

// assetRoot returns the configured root for the specified file kind.
func (c *Catalog) assetRoot(kind string) string {
	switch kind {
	case "nam":
		return c.dirs.ModelDir
	case "ir":
		return c.dirs.IRDir
	default:
		return ""
	}
}

// NAMFolder reports the active NAM root as seen at the last scan.
func (c *Catalog) NAMFolder() (path string, available bool) {
	path = c.dirs.ModelDir
	if len(c.folders) == 1 {
		path = c.folders[0]
	}
	return path, slices.Contains(c.roots, path)
}

// Paths reports the last successful scan, including settings overridden by --library.
func (c *Catalog) Paths() (source string, dirs [4]config.DirectorySetting, override string) {
	if len(c.folders) == 1 {
		override = c.folders[0]
	}
	return c.configPath, c.directories, override
}

// Rescan reads only the library settings from the original device file.
// The worker never edits the live session or its audio configuration.
func (c *Catalog) Rescan() (*Catalog, error) {
	var next *Catalog
	var err error
	if c.configPath == "" {
		next, err = scan(c.folders, c.dirs, c.editor)
		if err == nil {
			next.directories = c.directories
		}
	} else {
		cfg, loadErr := config.LoadResolved(c.configPath)
		if loadErr != nil {
			// Keep the reason visible before the long absolute path on small screens.
			if cause := errors.Unwrap(loadErr); cause != nil {
				return nil, cause
			}
			return nil, loadErr
		}
		if len(c.folders) == 1 {
			cfg.LibraryDir = c.folders[0]
		}
		next, err = scanConfig(cfg, c.editor)
	}
	if err != nil {
		return nil, err
	}
	// Removing a configured root is intentional. Reject a newly missing
	// root or an invalid replacement instead of publishing a partial list.
	for _, dir := range next.folders {
		if dir != "" && !slices.Contains(next.roots, dir) &&
			(!slices.Contains(c.folders, dir) || slices.Contains(c.roots, dir)) {
			return nil, errors.New("Directory not found " + dir)
		}
	}
	return next, nil
}

func scan(folders []string, dirs config.AssetDirs, editor bool) (*Catalog, error) {
	return scanAssets(context.Background(), folders, dirs, editor, nil)
}

func scanAssets(ctx context.Context, folders []string, dirs config.AssetDirs, editor bool, inspectNAM func(*Entry) error) (*Catalog, error) {
	kind := ""
	if inspectNAM != nil {
		kind = "nam"
	}
	return scanKind(ctx, folders, dirs, editor, scanOptions{only: kind, depth: MaxDepth, inspect: inspectNAM})
}

// ScanCabIR uses the same bounded traversal as Library, but only reads
// cabinet-compatible WAVs. The selected bytes are verified again at load.
func ScanCabIR(ctx context.Context, dir string) (*Catalog, error) {
	return scanKind(ctx, []string{dir}, config.AssetDirs{}, false, scanOptions{only: "ir", depth: MaxDepth, inspect: func(e *Entry) error {
		block := dsp.Block{Kind: "ir", File: e.Path}
		data, hash, err := block.ReadAsset()
		if err != nil {
			return err
		}
		e.Hash = hash
		e.SampleRate = float64(dsp.WaveSampleRate(data))
		if e.SampleRate > 0 && e.SampleRate != 48000 {
			return fmt.Errorf("IR %g Hz · need 48000 Hz", e.SampleRate)
		}
		return block.ValidateIR(data)
	}})
}

// ScanSavedRigs follows Amp Save Rig. With no rig_dir, only inspect files
// directly in the working directory, never its subdirectories.
func ScanSavedRigs(ctx context.Context, dir string, dirs config.AssetDirs) (*Catalog, error) {
	depth := MaxDepth
	if dir == "" {
		dir, depth = ".", 0
	}
	c, err := scanKind(ctx, []string{dir}, dirs, false, scanOptions{only: "rig", depth: depth})
	if err != nil {
		return nil, err
	}
	c.Entries = slices.DeleteFunc(c.Entries, func(e Entry) bool { return e.Kind != "rig" })
	return c, nil
}

type scanOptions struct {
	depth   int
	only    string            // restrict the scan before file size accounting
	include func(string) bool // restrict inspection after file size accounting
	inspect func(*Entry) error
}

func scanKind(ctx context.Context, folders []string, dirs config.AssetDirs, editor bool, opts scanOptions) (*Catalog, error) {
	for _, base := range []*string{&dirs.ModelDir, &dirs.IRDir} {
		if *base != "" {
			abs, err := assetpath.Directory(*base)
			if err != nil {
				return nil, err
			}
			*base = abs
		}
	}
	c := &Catalog{dirs: dirs, folders: make([]string, len(folders)), editor: editor && len(folders) > 1}
	var missing error
	for i, folder := range folders {
		if folder == "" {
			continue
		}
		root, err := assetpath.Directory(folder)
		if err != nil {
			return nil, err
		}
		c.folders[i] = root
		// Keep rig_dir as the save destination even if it is missing.
		if i == 0 {
			c.Dir = root
		}
		if slices.Contains(c.roots, root) {
			continue
		}
		st, err := os.Lstat(root)
		if len(folders) > 1 && errors.Is(err, os.ErrNotExist) {
			missing = err
			c.skip(root, "", "Missing directory")
			continue
		}
		if err != nil {
			return nil, err
		}
		if !st.IsDir() {
			if c.editor {
				c.skip(root, "", "Choose a regular directory")
				continue
			}
			return nil, errors.New("Choose a regular directory")
		}
		c.roots = append(c.roots, root)
	}
	if len(c.roots) == 0 {
		if c.editor {
			return c, nil
		}
		if missing != nil {
			return nil, missing
		}
		return nil, errors.New("Specify a directory")
	}
	if c.Dir == "" {
		c.Dir = c.roots[0]
	}
	left := MaxEntries
	var total int64
	var walk func(string, int) error
	walk = func(path string, depth int) error {
		f, err := openScanDir(path)
		if depth > 0 && errors.Is(err, fs.ErrNotExist) {
			return nil // Removed after its parent was listed.
		}
		if depth > 0 && errors.Is(err, fs.ErrPermission) {
			// One private subfolder, such as lost+found, must not hide the rest.
			c.skip(path, "", unreadableDirectory)
			return nil
		}
		if err != nil {
			return err
		}
		defer f.Close()
		for {
			entries, err := f.ReadDir(64)
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return err
			}
			for _, d := range entries {
				if err := ctx.Err(); err != nil {
					return err
				}
				left--
				if left < 0 {
					return errors.New("Scan exceeds 4096 entries")
				}
				if d.Type()&os.ModeSymlink != 0 {
					c.skip(filepath.Join(path, d.Name()), "", symbolicLink)
					continue
				}
				name := filepath.Join(path, d.Name())
				if d.IsDir() {
					if slices.Contains(c.roots, name) {
						continue // This nested root gets its own traversal.
					}
					if depth >= opts.depth {
						c.skip(name, "", depthLimitExceeded)
						continue
					}
					if err := walk(name, depth+1); err != nil {
						return err
					}
					continue
				}
				// SaveAs validates the temporary TOML file before publication.
				if isTemporaryRig(d.Name()) {
					continue
				}
				kind, limit := "", int64(0)
				switch strings.ToLower(filepath.Ext(name)) {
				case ".nam":
					kind, limit = "nam", 16<<20
				case ".wav":
					kind, limit = "ir", 1<<20
				case ".json", ".rig", ".toml":
					kind, limit = "rig", 64<<10
				default:
					continue
				}
				if opts.only != "" && kind != opts.only {
					continue
				}
				info, err := d.Info()
				if errors.Is(err, fs.ErrNotExist) {
					continue // Removed after the directory was listed.
				}
				if err != nil {
					return err
				}
				if !info.Mode().IsRegular() {
					c.skip(name, kind, "Not a regular file")
					continue
				}
				if info.Size() > limit {
					c.skip(name, kind, "Exceeds "+strconv.FormatInt(limit>>10, 10)+" KiB limit")
					continue
				}
				total += info.Size()
				if total > MaxBytes {
					return errors.New("Scan exceeds 512 MiB")
				}
				if opts.include != nil && !opts.include(kind) {
					continue
				}
				e := Entry{dirs: c.dirs, Path: name, Kind: kind, Name: d.Name(), Bytes: info.Size()}
				if opts.inspect != nil {
					err = opts.inspect(&e)
				} else {
					err = e.inspect()
				}
				if err != nil {
					c.skip(name, kind, err.Error())
					continue
				}
				c.Entries = append(c.Entries, e)
			}
		}
	}
	for _, root := range c.roots {
		if err := walk(root, 0); err != nil {
			return nil, err
		}
	}
	slices.SortFunc(c.Entries, func(a, b Entry) int { return strings.Compare(a.Path, b.Path) })
	return c, nil
}

// RelativePath uses the closest scan root, not the Rig save directory.
func (c *Catalog) RelativePath(path string) string {
	base := ""
	for _, root := range c.roots {
		if rel, err := filepath.Rel(root, path); err == nil && filepath.IsLocal(rel) && len(root) > len(base) {
			base = root
		}
	}
	if base == "" {
		base = c.Dir
	}
	rel, err := filepath.Rel(base, path)
	if err != nil || !filepath.IsLocal(rel) {
		return ""
	}
	return rel
}

func (e *Entry) inspect() error {
	if e.Kind == "rig" {
		p, err := config.LoadLibraryFile(e.Path, e.dirs)
		if err != nil {
			return err
		}
		e.Name, e.Hash = p.Name, p.RigHash
		e.InputDB, e.OutputDB = p.InputDB, p.OutputDB
		if p.Rig == nil {
			e.Kind = "preset"
			e.Stages = []SavedStage{{Path: p.ModelFile, Kind: "nam"}}
			return nil
		}
		e.layoutKey = chainKey(p.Rig, false)
		e.soundKey = soundKey(p.Rig)
		e.Stages = make([]SavedStage, 0, len(p.Rig.Blocks))
		for _, b := range p.Rig.Blocks {
			e.Stages = append(e.Stages, SavedStage{
				Path: b.File, Kind: b.Kind, Branch: b.Branch, Role: b.Role,
				Author: b.Author, Source: b.Source, License: b.License, SHA256: b.SHA256,
			})
			if b.Author != "" {
				e.Author += b.Author + " "
			}
			e.Tags = append(e.Tags, b.Tags...)
		}
		return nil
	}
	data, hash, err := (dsp.Block{Kind: e.Kind, File: e.Path}).ReadAsset()
	if err != nil {
		return err
	}
	e.Hash = hash
	if e.Kind == "ir" {
		e.SampleRate = float64(dsp.WaveSampleRate(data))
	}
	if e.Kind == "nam" {
		if err := e.metadata(data); err != nil {
			return err
		}
	}
	e.ReadCredit()
	return nil
}

// ReadCredit overlays only receipts bound to this snapshot.
func (e *Entry) ReadCredit() {
	r, state := assetcredit.ReadReceipt(e.Path, e.Hash)
	e.CreditState, e.Role = state, ""
	if state == assetcredit.Verified {
		e.Author, e.Source, e.License, e.Role = r.Author, r.Source, r.License, r.Role
	}
}

// InspectKeptNAM indexes only the newly published asset.
func InspectKeptNAM(path, hash string) (Entry, error) {
	e := Entry{Kind: "nam", Path: path, Name: filepath.Base(path)}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || e.inspect() != nil || e.Hash != hash || e.CreditState != assetcredit.Verified {
		return Entry{}, errors.New("Saved · F5 to check file")
	}
	e.Bytes = info.Size()
	return e, nil
}

// InspectNAM reads a regular, non-symlink NAM file without any receipt of its own.
func InspectNAM(path string) (Entry, error) {
	e := Entry{Kind: "nam", Path: path, Name: filepath.Base(path)}
	info, err := os.Lstat(path)
	if err != nil {
		return Entry{}, err
	}
	if !info.Mode().IsRegular() {
		return Entry{}, errors.New("not a regular file")
	}
	if err := e.inspect(); err != nil {
		return Entry{}, err
	}
	e.Bytes = info.Size()
	return e, nil
}

// CheckMetadata verifies that the catalog can inspect an incoming NAM.
func CheckMetadata(data []byte) error {
	var e Entry
	return e.metadata(data)
}

func (e *Entry) metadata(data []byte) error {
	var doc struct {
		Rate     jsontext.Value `json:"sample_rate"`
		Metadata struct {
			Name    string   `json:"name"`
			Author  string   `json:"modeled_by"`
			Make    string   `json:"gear_make"`
			Gear    string   `json:"gear_type"`
			Model   any      `json:"gear_model"`
			Tags    []string `json:"tags"`
			Source  string   `json:"source"`
			License string   `json:"license"`
			Tone    string   `json:"tone_type"`
		} `json:"metadata"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return err
	}
	e.SampleRate = 0
	var rate float64
	if len(doc.Rate) > 0 && json.Unmarshal(doc.Rate, &rate) == nil && rate > 0 {
		e.SampleRate = rate
	}
	m := doc.Metadata
	if m.Name != "" {
		e.Name = m.Name
	}
	e.Author, e.Make, e.Gear = m.Author, m.Make, m.Gear
	e.Model, _ = m.Model.(string)
	e.Source, e.License, e.Tags = m.Source, m.License, m.Tags
	if m.Tone != "" {
		e.Tags = append(e.Tags, m.Tone)
	}
	return nil
}

// Filter returns catalog indices so that sorting never changes the selected asset.
func (c *Catalog) Filter(query string, favorites, recent bool) []int {
	ids := make([]int, len(c.Entries))
	for i := range ids {
		ids[i] = i
	}
	return c.ApplyView(ids, TabView{Query: query, FavoritesOnly: favorites, RecentFirst: recent})
}

// ApplyView filters and orders a tab's own slice in place.
func (c *Catalog) ApplyView(ids []int, view TabView) []int {
	if view.FavoritesOnly || view.Query != "" {
		words := strings.Fields(strings.ToLower(view.Query))
		ids = slices.DeleteFunc(ids, func(id int) bool {
			e := &c.Entries[id]
			return (view.FavoritesOnly && !e.Favorite) || !e.matches(words)
		})
	}
	if view.RecentFirst {
		slices.SortStableFunc(ids, func(i, j int) int { return c.Entries[j].Recent - c.Entries[i].Recent })
	}
	return ids
}

// Keep unqualified terms (including unknown prefixes) as literal searches.
// Build the combined text only when a term actually needs it.
func (e *Entry) matches(words []string) bool {
	var all string
	for _, word := range words {
		field, value, _ := strings.Cut(word, ":")
		if value == "" {
			field = ""
		}
		var text string
		switch field {
		case "kind":
			if e.Kind != value {
				return false
			}
			continue
		case "bytes":
			if strconv.FormatInt(e.Bytes, 10) != value {
				return false
			}
			continue
		case "name":
			text = e.Name
		case "path":
			text = e.Path
		case "author":
			text = e.Author
		case "make":
			text = e.Make
		case "model":
			text = e.Model
		case "gear":
			text = e.Gear
		case "tag":
			text = strings.Join(e.Tags, " ")
		default:
			if all == "" {
				all = strings.ToLower(strings.Join([]string{e.Name, e.Path, e.Author, e.Make, e.Kind, e.Gear, e.Model, strconv.FormatInt(e.Bytes, 10), strings.Join(e.Tags, " ")}, " "))
			}
			if !strings.Contains(all, word) {
				return false
			}
			continue
		}
		if !strings.Contains(strings.ToLower(text), value) {
			return false
		}
	}
	return true
}

func (e Entry) Block(id string) dsp.Block {
	b := dsp.Block{ID: id, File: e.Path, Kind: e.Kind, Mix: 1, EQ: dsp.DefaultEQ(), SHA256: e.Hash, Author: e.Author, License: e.License, Tags: e.Tags}
	if savableSource(e.Source) {
		b.Source = e.Source
	}
	return b
}

// IncludeSaved refreshes just the published file without rescanning model files.
func (c *Catalog) IncludeSaved(filename string) error {
	dir, err := assetpath.Clean(c.Dir)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, filename)
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	e := Entry{dirs: c.dirs, Path: path, Kind: "rig", Bytes: info.Size()}
	if err := e.inspect(); err != nil {
		return err
	}
	for i, old := range c.Entries {
		if old.Path == path {
			// Refreshing the file keeps the user's history for this path.
			e.Favorite, e.Recent = old.Favorite, old.Recent
			c.Entries[i] = e
			return nil
		}
	}
	if len(c.Entries) >= MaxEntries {
		return errors.New("Catalog limit reached")
	}
	c.Entries = append(c.Entries, e)
	return nil
}
