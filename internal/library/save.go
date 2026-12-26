package library

import (
	"bytes"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/mopemope/fretty/internal/assetpath"
	"github.com/mopemope/fretty/internal/config"
	"github.com/mopemope/fretty/internal/dsp"
)

func Clone(p config.Preset) config.Preset {
	if p.Rig != nil {
		r := *p.Rig
		if r.Mixer != nil {
			r.Mixer = new(*r.Mixer)
		}
		r.Blocks = slices.Clone(r.Blocks)
		p.Rig = &r
	}
	return p
}

// Pin binds previously unhashed references and rejects drift before reuse.
func Pin(p config.Preset) (config.Preset, error) {
	return pin(p, false)
}

// Draft imports do not run the full playback probe. Check explicit size
// restrictions against the bytes being pinned before recording an edit.
func pin(p config.Preset, checkSizes bool) (config.Preset, error) {
	if p.Rig == nil {
		return config.Preset{}, errors.New("Rig required")
	}
	p = Clone(p)
	for i, b := range p.Rig.Blocks {
		data, hash, err := p.Rig.ReadBlockAsset(i)
		if err != nil {
			return config.Preset{}, err
		}
		b.SHA256 = hash
		if checkSizes && b.Size != "" {
			if b.Kind != "nam" {
				return config.Preset{}, fmt.Errorf("%q: size is only available for NAM", b.ID)
			}
			if b.Size != "default" && b.Size != "full" {
				if _, err := dsp.NewSizedNAM(data, b.Size); err != nil {
					return config.Preset{}, fmt.Errorf("%q: %w", b.ID, err)
				}
			}
		}
		if b.Kind == "nam" && !b.ToneAsset {
			var e Entry
			if e.metadata(data) == nil {
				if b.Author == "" {
					b.Author = e.Author
				}
				if b.Source == "" && savableSource(e.Source) {
					b.Source = e.Source
				}
				if b.License == "" {
					b.License = e.License
				}
				if len(b.Tags) == 0 {
					b.Tags = e.Tags
				}
			}
		}
		p.Rig.Blocks[i] = b
	}
	return p, nil
}

// A saved Rig never records credentials, a query or a fragment in a source.
// Metadata embedded in a NAM is copied only when it already meets this rule,
// because the user has no way to edit it before saving.
func savableSource(source string) bool {
	if source == "" {
		return true
	}
	u, err := url.Parse(source)
	return err == nil && u.User == nil && u.RawQuery == "" && u.Fragment == ""
}

func isTemporaryRig(name string) bool {
	return strings.HasPrefix(name, ".fretty-") && strings.HasSuffix(name, ".tmp.toml")
}

// SaveAs publishes a fully written file by creating a new hard link. An
// existing destination, including a symlink, makes Link fail atomically.
func SaveAs(dir, filename string, p config.Preset) error {
	return saveAs(dir, filename, p, true)
}

func saveAs(dir, filename string, p config.Preset, importMetadata bool) error {
	return writeRig(dir, filename, p, importMetadata, nil)
}

// SaveAmpRig returns the published identity for subsequent edits. Only an
// explicit overwrite targets the loaded file, even after Save As.
func SaveAmpRig(dir, filename string, p config.Preset, overwrite bool) (config.Preset, error) {
	if overwrite {
		if p.RigPath == "" || p.RigHash == "" {
			return config.Preset{}, errors.New("Load a saved Rig first")
		}
		dir, filename = filepath.Dir(p.RigPath), filepath.Base(p.RigPath)
	} else {
		p.RigPath, p.RigHash = "", ""
	}
	var saved config.Preset
	err := writeRig(dir, filename, p, true, &saved)
	return saved, err
}

func writeRig(dir, filename string, p config.Preset, importMetadata bool, saved *config.Preset) error {
	overwrite := saved != nil && p.RigPath != ""
	ext := strings.ToLower(filepath.Ext(filename))
	if saved != nil && (filename == "config.local.json" || filename == "config.nam.local.json") {
		return errors.New("Choose a Rig filename")
	}
	if isTemporaryRig(filename) || !filepath.IsLocal(filename) || filename != filepath.Base(filename) || (ext != ".json" && ext != ".toml" && !(overwrite && ext == ".rig")) {
		return errors.New("Save a .json or .toml file directly in the destination directory")
	}
	dir, err := assetpath.Clean(dir)
	if err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("Choose a regular Rig directory (F2 Paths)")
	}
	// Relative asset references start from the directory the OS opened.
	// A symlink higher in its path may change how many ".." steps it takes.
	assetBase, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	if importMetadata {
		p, err = Pin(p)
		if err != nil {
			return err
		}
	} else {
		// A reference backup already pins every asset. The offline probe
		// below checks those pins while preserving its recorded provenance.
		p = Clone(p)
	}
	for i := range p.Rig.Blocks {
		b := &p.Rig.Blocks[i]
		if saved == nil {
			b.Calibrate, b.SendCalibrated = false, false
		}
		if !savableSource(b.Source) {
			return errors.New("Remove credentials and query parameters from source")
		}
		abs, err := assetpath.Clean(b.File)
		if err != nil {
			return err
		}
		assetDir, err := filepath.EvalSymlinks(filepath.Dir(abs))
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(assetBase, filepath.Join(assetDir, filepath.Base(abs)))
		if err != nil {
			return err
		}
		// Saved references must keep pointing at the pinned asset even when
		// the next session uses different asset directories.
		if !strings.HasPrefix(rel, "../") {
			rel = "./" + rel
		}
		b.File = rel
	}
	data, err := json.Marshal(struct {
		Version int               `json:"schema_version"`
		Name    string            `json:"name"`
		Input   int               `json:"input_db"`
		Output  int               `json:"output_db"`
		Memory  config.GainMemory `json:"gain_memory,omitzero"`
		FX      dsp.FX            `json:"fx,omitzero"`
		Pitch   dsp.Pitch         `json:"pitch,omitzero"`
		Gate    dsp.Gate          `json:"gate"`
		Master  dsp.Master        `json:"master"`
		Mixer   *dsp.Mixer        `json:"mixer,omitempty"`
		Blocks  []dsp.Block       `json:"blocks"`
	}{1, p.Name, p.InputDB, p.OutputDB, p.GainMemory, p.Rig.FX, p.Rig.Pitch, p.Rig.Gate, p.Rig.Master, p.Rig.Mixer, p.Rig.Blocks})
	if err != nil {
		return err
	}
	pattern := ".fretty-*"
	if ext == ".toml" {
		pattern += ".tmp.toml"
		// Reuse the exact field names and omissions from the JSON schema.
		dec := jsonv1.NewDecoder(bytes.NewReader(data))
		dec.UseNumber()
		var table map[string]any
		if err := dec.Decode(&table); err != nil {
			return err
		}
		var buf bytes.Buffer
		if err := toml.NewEncoder(&buf).SetMarshalJSONNumbers(true).Encode(table); err != nil {
			return err
		}
		data = buf.Bytes()
	} else {
		data = append(data, '\n')
	}
	f, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err != nil || closeErr != nil {
		return errors.Join(err, closeErr)
	}
	check, err := config.LoadRig(f.Name())
	if err != nil {
		return err
	}
	if saved != nil {
		check.Rig.FullScale = p.Rig.FullScale
	}
	if err := probeRig(check); err != nil {
		return err
	}
	target := filepath.Join(dir, filename)
	if overwrite {
		if err := replaceRig(dir, f.Name(), target, p.RigHash); err != nil {
			return err
		}
	} else if err := os.Link(f.Name(), target); err != nil {
		return err
	}
	if saved != nil {
		check.RigPath = target
		*saved = check
	}
	return nil
}
