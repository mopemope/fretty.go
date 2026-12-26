package library

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mopemope/fretty/internal/config"
	"github.com/mopemope/fretty/internal/dsp"
)

// TonePack is a view of one directory in the current catalog snapshot.
type TonePack struct {
	Folder  string
	Entries []Entry
	Skipped int
}

func (c *Catalog) TonePacks(kind string) []TonePack {
	root := c.assetRoot(kind)
	if kind == "nam" {
		root, _ = c.NAMFolder()
	}
	// An unresolved optional root can contain "..". Rel would classify
	// files from another scan root under its lexical replacement.
	if root == "" || root != filepath.Clean(root) {
		return nil
	}
	ext := ".nam"
	if kind == "ir" {
		ext = ".wav"
	}
	packs := map[string]*TonePack{}
	for _, e := range c.Entries {
		if e.Kind != kind {
			continue
		}
		parent, err := filepath.Rel(root, filepath.Dir(e.Path))
		if err != nil || !filepath.IsLocal(parent) {
			continue
		}
		if packs[parent] == nil {
			packs[parent] = &TonePack{Folder: parent}
		}
		packs[parent].Entries = append(packs[parent].Entries, e)
	}
	for _, x := range c.Exclusions {
		if x.Kind != kind && (x.Kind != "" || !strings.EqualFold(filepath.Ext(x.Path), ext)) {
			continue
		}
		parent, err := filepath.Rel(root, filepath.Dir(x.Path))
		if err == nil && filepath.IsLocal(parent) {
			if packs[parent] == nil {
				packs[parent] = &TonePack{Folder: parent}
			}
			packs[parent].Skipped++
		}
	}
	result := make([]TonePack, 0, len(packs))
	for _, pack := range packs {
		result = append(result, *pack)
	}
	slices.SortFunc(result, func(a, b TonePack) int { return strings.Compare(a.Folder, b.Folder) })
	return result
}

// PackEdit identifies a stage by ID in a snapshot. An empty ID adds to an
// empty chain. Add with an ID inserts within that stage's chain section.
type PackEdit struct {
	Entry                                   Entry
	StageID                                 string
	Add, AllowKindChange, WithoutCorrection bool
}

type PackCorrectionError struct{ Reason error }

func (e *PackCorrectionError) Error() string { return e.Reason.Error() }

// PackCandidate validates the selected file and builds a private draft
// snapshot. Only Keep records the snapshot in the editor's history.
func (d Draft) PackCandidate(edit PackEdit) (config.Preset, error) {
	p := Clone(d.Preset)
	entry := edit.Entry
	if p.Rig == nil || entry.Hash == "" || (entry.Kind != "nam" && entry.Kind != "ir") {
		return config.Preset{}, errors.New("Select a pinned NAM or IR file")
	}
	i := slices.IndexFunc(p.Rig.Blocks, func(b dsp.Block) bool { return b.ID == edit.StageID })
	if i < 0 && !(edit.Add && edit.StageID == "" && len(p.Rig.Blocks) == 0) {
		return config.Preset{}, errors.New("Target stage ID is missing")
	}
	if !dsp.DirectAssetPath(entry.Path) {
		return config.Preset{}, errors.New("Candidate missing or symbolic link; rescan")
	}
	b := entry.Block(newID(p.Rig.Blocks))
	if edit.Add {
		// Use the existing insertion rules, including branch ordering.
		copy := Draft{Preset: p, Index: max(0, i)}
		if err := copy.Apply("+", entry); err != nil {
			return config.Preset{}, err
		}
		p, i = copy.Preset, copy.Index
		b = p.Rig.Blocks[i]
	} else {
		old := p.Rig.Blocks[i]
		if old.Kind != b.Kind && !edit.AllowKindChange {
			return config.Preset{}, errors.New("Confirm replacement with a different stage kind")
		}
		b.ID, b.Branch = old.ID, old.Branch
		b.InDB, b.OutDB, b.Mix, b.Bypass, b.EQ = old.InDB, old.OutDB, old.Mix, old.Bypass, old.EQ
		if old.Kind == b.Kind && old.File == b.File && strings.EqualFold(old.SHA256, b.SHA256) {
			b.Size, b.Role = old.Size, old.Role
			b.ToneAsset = old.ToneAsset
			if old.Author != "" || old.Source != "" || old.License != "" {
				b.Author, b.Source, b.License = old.Author, old.Source, old.License
			}
		}
		if b.IsAmp() {
			b.AmpGain = old.AmpGain
		}
		if !edit.WithoutCorrection {
			b.Normalize, b.Calibrate, b.SendCalibrated = old.Normalize, old.Calibrate, old.SendCalibrated
		}
		p.Rig.Blocks[i] = b
	}
	data, _, err := p.Rig.ReadBlockAsset(i)
	if err != nil {
		return config.Preset{}, err
	}
	switch b.Kind {
	case "nam":
		size := b.Size
		if size == "" {
			size = "default"
		}
		model, err := dsp.NewSizedNAM(data, size)
		if err != nil {
			return config.Preset{}, fmt.Errorf("Incompatible NAM: %w", err)
		}
		if err := b.CheckCorrection(model, p.Rig.FullScale); err != nil {
			return config.Preset{}, &PackCorrectionError{err}
		}
	case "ir":
		if err := b.ValidateIR(data); err != nil {
			return config.Preset{}, fmt.Errorf("Incompatible IR: %w", err)
		}
		if err := b.CheckCorrection(nil, p.Rig.FullScale); err != nil {
			return config.Preset{}, &PackCorrectionError{err}
		}
	}
	return p, nil
}
