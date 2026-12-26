package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/mopemope/fretty/internal/dsp"
)

// GainMemory supplements the active input_db/output_db pair. Its zero
// value denotes a legacy Rig with A selected and matching gains on B.
type GainMemory struct {
	Active      string `json:"active"`
	OtherInput  int    `json:"other_input_db"`
	OtherOutput int    `json:"other_output_db"`
}

func (g *GainMemory) UnmarshalJSON(data []byte) error {
	var raw struct {
		Active      string `json:"active"`
		OtherInput  *int   `json:"other_input_db"`
		OtherOutput *int   `json:"other_output_db"`
	}
	if err := json.Unmarshal(data, &raw, json.RejectUnknownMembers(true)); err != nil {
		return err
	}
	if (raw.Active != "A" && raw.Active != "B") || !validRigGain(raw.OtherInput) || !validRigGain(raw.OtherOutput) {
		return errors.New("Set gain_memory.active to A or B and both other gains to integers from -60 to 12")
	}
	*g = GainMemory{raw.Active, *raw.OtherInput, *raw.OtherOutput}
	return nil
}

func validRigGain(v *int) bool { return v != nil && *v >= dsp.MinGainDB && *v <= dsp.MaxGainDB }

func LoadRig(path string) (Preset, error) {
	return LoadRigWithDirs(path, AssetDirs{})
}

func LoadRigWithDirs(path string, dirs AssetDirs) (Preset, error) {
	return loadRigFile(path, dirs, false)
}

// LoadLibraryFile classifies and hashes the same snapshot. A single-model
// preset has ModelFile set and no Rig, just like LoadPreset.
func LoadLibraryFile(path string, dirs AssetDirs) (Preset, error) {
	return loadRigFile(path, dirs, !strings.EqualFold(filepath.Ext(path), ".rig"))
}

func loadRigFile(path string, dirs AssetDirs, allowPreset bool) (Preset, error) {
	var raw struct {
		Memory  GainMemory       `json:"gain_memory"`
		FX      dsp.FX           `json:"fx"`
		Pitch   dsp.Pitch        `json:"pitch"`
		Mixer   jsontext.Value   `json:"mixer"`
		Gate    dsp.Gate         `json:"gate"`
		Master  dsp.Master       `json:"master"`
		Version int              `json:"schema_version"`
		Name    string           `json:"name"`
		Input   *int             `json:"input_db"`
		Output  *int             `json:"output_db"`
		Blocks  []jsontext.Value `json:"blocks"`
	}
	raw.Gate = dsp.DefaultGate()
	var value jsontext.Value
	if strings.Contains("/"+path, "/../") {
		absolute, err := absolutePath(path)
		if err != nil {
			return Preset{}, err
		}
		path, err = resolveParentSteps(absolute)
		if err != nil {
			return Preset{}, err
		}
	}
	sourceBytes, err := readFile(path, &value)
	if err != nil {
		return Preset{}, err
	}
	// Retain the existing JSON digest, which excludes outer whitespace.
	if !strings.EqualFold(filepath.Ext(path), ".toml") {
		sourceBytes = value
	}
	if allowPreset {
		var fields map[string]jsontext.Value
		if err := json.Unmarshal(value, &fields); err != nil {
			return Preset{}, err
		}
		if _, ok := fields["model_file"]; ok {
			p, err := decodePreset(path, dirs.ModelDir, value)
			if err != nil {
				return Preset{}, err
			}
			p.RigHash = fmt.Sprintf("%x", sha256.Sum256(sourceBytes))
			return p, nil
		}
	}
	dec := jsontext.NewDecoder(bytes.NewReader(value))
	for {
		tok, err := dec.ReadToken()
		if err == io.EOF {
			break
		}
		if err != nil || tok.Kind() == 'n' {
			return Preset{}, errors.New("Unexpected null or invalid JSON")
		}
	}
	if err := json.Unmarshal(value, &raw, json.RejectUnknownMembers(true)); err != nil {
		return Preset{}, fieldError(err)
	}

	if raw.Gate.Release == 0 {
		return Preset{}, errors.New("Set release_ms to at least 1")
	}
	if raw.Version != 1 || strings.TrimSpace(raw.Name) == "" || !validRigGain(raw.Input) || !validRigGain(raw.Output) || len(raw.Blocks) < 1 || len(raw.Blocks) > 8 {
		return Preset{}, errors.New("Invalid Rig. Check version, name, gains and stage count")
	}
	if err := raw.Pitch.Validate(); err != nil {
		return Preset{}, err
	}
	if err := raw.FX.Validate(); err != nil {
		return Preset{}, err
	}
	r := &dsp.Rig{FX: raw.FX, Pitch: raw.Pitch, Gate: raw.Gate, Master: raw.Master}
	if raw.Mixer != nil {
		r.Mixer = new(dsp.DefaultMixer())
		if err := json.Unmarshal(raw.Mixer, r.Mixer, json.RejectUnknownMembers(true)); err != nil {
			return Preset{}, fmt.Errorf("mixer: %w", err)
		}
	}
	for i, data := range raw.Blocks {
		b := dsp.Block{Mix: 1, EQ: dsp.DefaultEQ()}
		if err := json.Unmarshal(data, &b, json.RejectUnknownMembers(true), json.WithUnmarshalers(json.UnmarshalFunc(decodeBands))); err != nil {
			return Preset{}, fmt.Errorf("block %d: %w", i, err)
		}
		var fields map[string]jsontext.Value
		if err := json.Unmarshal(data, &fields); err != nil {
			return Preset{}, err
		}
		if _, ok := fields["sha256"]; ok && !validSHA256(b.SHA256) {
			return Preset{}, errors.New("Invalid sha256")
		}
		if _, ok := fields["branch"]; ok && b.Branch == "" {
			return Preset{}, errors.New("Empty branch")
		}
		if _, ok := fields["size"]; ok && b.Size == "" {
			return Preset{}, errors.New("Invalid size")
		}
		if !validNonemptyString(b.File) || strings.TrimSpace(b.ID) == "" {
			return Preset{}, errors.New("Each block needs file and id")
		}
		if !b.ValidAmpGain() {
			return Preset{}, fmt.Errorf("Invalid amp gain on stage %d", i+1)
		}
		if err := ValidateBlockRole(b.Kind, b.Role); err != nil {
			return Preset{}, err
		}
		var base string
		switch b.Kind {
		case "nam":
			base = dirs.ModelDir
		case "ir":
			base = dirs.IRDir
		}
		b.File = resolveAsset(path, base, b.File)
		r.Blocks = append(r.Blocks, b)
	}
	if _, err := r.SplitIndex(); err != nil {
		return Preset{}, err
	}
	source, err := filepath.Abs(path)
	if err != nil {
		return Preset{}, err
	}
	return Preset{RigPath: source, RigHash: fmt.Sprintf("%x", sha256.Sum256(sourceBytes)), Name: raw.Name, InputDB: *raw.Input, OutputDB: *raw.Output, GainMemory: raw.Memory, Rig: r}, nil
}

// ValidateBlockRole keeps Rig files and reference backups on the same schema.
func ValidateBlockRole(kind, role string) error {
	switch role {
	case "room", "reverb":
		if kind != "ir" {
			return errors.New("Only IR stages support room or reverb")
		}
	case "", "unknown", "amp_head", "amp_cab", "cab", "pedal", "preamp", "power_amp", "eq":
	default:
		return fmt.Errorf("Unknown role %q", role)
	}
	return nil
}

func (p Preset) HasEffects() bool { return p.ModelFile != "" || p.Rig != nil }

// DoubleCabPair identifies adjacent stages on one signal path, numbered from 1.
type DoubleCabPair struct {
	NAM, IR int
	Branch  string
}

func (p Preset) DoubleCab() bool { return len(p.DoubleCabPairs()) != 0 }

func (p Preset) DoubleCabPairs() []DoubleCabPair {
	if p.Rig == nil {
		return nil
	}
	var pairs []DoubleCabPair
	// Track the immediately preceding amp_cab independently on each path.
	var prev [2]int
	for i, b := range p.Rig.Blocks {
		reported := 0
		for path, side := range []string{"left", "right"} {
			if b.Branch != "" && b.Branch != "post" && b.Branch != side {
				continue
			}
			n := prev[path]
			prev[path] = 0
			if b.Kind == "nam" && b.Role == "amp_cab" {
				prev[path] = i + 1
			}
			// A shared pair appears on both paths. Report it only once.
			if n == 0 || n == reported || b.Kind != "ir" || b.Role != "cab" {
				continue
			}
			branch := side
			if p.Rig.Blocks[n-1].Branch == b.Branch {
				branch = b.Branch
			}
			pairs = append(pairs, DoubleCabPair{n, i + 1, branch})
			reported = n
		}
	}
	return pairs
}

// JSON array decoding clears elements. Apply partial objects to each band's defaults.
func decodeBands(data []byte, bands *[6]dsp.Band) error {
	var raw [6]jsontext.Value
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*bands = dsp.DefaultEQ().Bands
	for i, v := range raw {
		if err := json.Unmarshal(v, &bands[i], json.RejectUnknownMembers(true)); err != nil {
			return err
		}
	}
	return nil
}

// A pinned hash is 64 hexadecimal digits. Reject anything else on load so a
// typo is reported as invalid instead of as a changed asset later.
func validSHA256(s string) bool {
	_, err := hex.DecodeString(s)
	return len(s) == 64 && err == nil
}
