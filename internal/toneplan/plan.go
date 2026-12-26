// Package toneplan resolves a small, path-free proposal language against local assets.
package toneplan

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/mopemope/fretty/internal/assetcredit"
	"github.com/mopemope/fretty/internal/config"
	"github.com/mopemope/fretty/internal/dsp"
	"github.com/mopemope/fretty/internal/library"
)

const MaxJSON = assetcredit.MaxJSON

var (
	ConfigError  = errors.New("config_error")
	libraryError = errors.New("library_error")
	Invalid      = errors.New("invalid_request")
	Changed      = errors.New("asset_missing_or_changed")
	Unknown      = errors.New("role_confirmation_required")
	Double       = errors.New("double_cab")
	Missing      = errors.New("cab_required")
	Unsupported  = errors.New("invalid_rig")
)

type Result struct {
	Match        *MatchReport         `json:"match,omitempty"`
	Profile      *library.ToneProfile `json:"profile,omitempty"`
	DI           *DIReport            `json:"di,omitempty"`
	Similarity   *Similarity          `json:"similarity,omitempty"`
	*GuideResult `json:",inline"`
	// Pass only PlanResult from guide, compare or match to evaluate or stage.
	PlanResult   *Result        `json:"plan_result,omitempty"`
	History      []HistoryBatch `json:"history,omitempty"`
	Downloads    []Download     `json:"downloads,omitempty"`
	Measurements []Measurement  `json:"measurements,omitempty"`
	Batch        string         `json:"batch,omitempty"`
	Version      int            `json:"version"`
	Count        int            `json:"count"`
	Code         string         `json:"code"`
	Hints        []string       `json:"hints,omitempty"`
	Assets       []Asset        `json:"assets,omitempty"`
	Plans        []PlanSpec     `json:"plans,omitempty"`
}

func Failure(err error) Result {
	// Never serialize arbitrary errors, even when they wrap a public code.
	r := Result{Version: 1, Code: "internal_error"}
	switch err {
	case Changed, Unknown, Missing, Unsupported, NoMatch, baseUnavailable, outOfRange:
		r.Code = err.Error()
		r.Hints = []string{map[error]string{
			Changed:         "Search again and reselect the current file.",
			Unknown:         "Confirm whether the capture includes a cabinet.",
			Missing:         "Select a confirmed cabinet IR for this Head.",
			Unsupported:     "Check model compatibility and Rig settings.",
			NoMatch:         "Try fewer search terms or check your local folders.",
			baseUnavailable: "Check the batch and stage_slot or use the original plan as base.",
			outOfRange:      "Try a smaller adjustment or choose another base. No changes were made.",
		}[err]}
	case Invalid, Double, ConfigError, libraryError, importFailed, cancelled:
		r.Code = err.Error()
	}
	return r
}

var NoMatch = errors.New("no_matching_asset")

type Ref struct {
	ID   string `json:"id"`
	SHA  string `json:"sha256"`
	Role string `json:"role"`
}
type Credit assetcredit.Credit
type Asset struct {
	Ref
	Credit
	Name string `json:"name,omitempty"`
	Kind string `json:"kind"`
}
type Query struct {
	Query string `json:"query"`
	Kind  string `json:"kind"`
}

func clean(s string) string                     { return assetcredit.Clean(s) }
func id(e library.Entry) string                 { return fmt.Sprintf("%x", sha256.Sum256([]byte(e.Path))) }
func Search(c *library.Catalog, q Query) Result { return SearchLocal(c, q, config.Audio{}) }

// Device names are compared without case so that a lowercased query or
// metadata field cannot carry an identifier past the guard.
func mentionsDevice(s string, a config.Audio) bool {
	if a.InputDevice == "" && a.OutputDevice == "" {
		return false
	}
	s = strings.ToLower(s)
	return a.InputDevice != "" && strings.Contains(s, strings.ToLower(a.InputDevice)) || a.OutputDevice != "" && strings.Contains(s, strings.ToLower(a.OutputDevice))
}

func safeField(s string, audio config.Audio) string {
	if mentionsDevice(s, audio) {
		return ""
	}
	return clean(s)
}

// Keep validation local to one catalog query and one device configuration.
// Makes, models and tags recur across captures. Names are usually unique.
type searchFilter struct {
	audio   config.Audio
	common  map[string]string
	scratch []string
}

func (f *searchFilter) metadata(s string) string {
	if s == "" {
		return ""
	}
	if v, ok := f.common[s]; ok {
		return v
	}
	v := safeField(s, f.audio)
	if f.common == nil {
		f.common = make(map[string]string)
	}
	if len(f.common) < 128 {
		f.common[s] = v
	}
	return v
}

// The returned slice is valid until the next entry.
func (f *searchFilter) fields(e library.Entry) []string {
	fields := append(f.scratch[:0], safeField(e.Name, f.audio), f.metadata(e.Make), f.metadata(e.Gear), f.metadata(e.Model))
	for _, tag := range e.Tags {
		if t := f.metadata(tag); t != "" {
			fields = append(fields, t)
		}
	}
	f.scratch = fields
	return fields
}

func matchesWords(fields, words []string) bool {
	if len(words) == 0 {
		return true
	}
	text := strings.ToLower(strings.Join(fields, " "))
	for _, w := range words {
		if !strings.Contains(text, w) {
			return false
		}
	}
	return true
}

func candidate(e library.Entry, name string, audio config.Audio) (Asset, error) {
	cr, err := credit(e)
	if err != nil {
		return Asset{}, err
	}
	cr.Author, cr.License = safeField(cr.Author, audio), safeField(cr.License, audio)
	if mentionsDevice(cr.Source, audio) {
		cr.Source = ""
	}
	role := "要確認"
	if e.Role != "" {
		role = e.Role
	}
	return Asset{Ref: Ref{id(e), e.Hash, role}, Kind: e.Kind, Name: name, Credit: cr}, nil
}

// SearchLocal excludes device names even when copied into model metadata.
func SearchLocal(c *library.Catalog, q Query, audio config.Audio) Result {
	if q.Kind != "" && q.Kind != "nam" && q.Kind != "ir" || clean(q.Query) != q.Query {
		return Failure(Invalid)
	}
	words := strings.Fields(strings.ToLower(q.Query))
	r := Result{Version: 1, Code: "ok"}
	miss := NoMatch
	filter := searchFilter{audio: audio}
	for _, e := range c.Entries {
		if e.Kind != "nam" && e.Kind != "ir" || q.Kind != "" && q.Kind != e.Kind {
			continue
		}
		fields := filter.fields(e)
		if !matchesWords(fields, words) {
			continue
		}
		a, err := candidate(e, fields[0], audio)
		if err != nil {
			miss = Changed
			continue
		}
		r.Assets = append(r.Assets, a)
		r.Count++
		if r.Count == 5 {
			break
		}
	}
	if r.Count == 0 {
		return Failure(miss)
	}
	return r
}

type PlanSpec struct {
	Version  int          `json:"version"`
	Amp      Ref          `json:"amp"`
	Cab      *Ref         `json:"cab,omitempty"`
	Style    string       `json:"style,omitempty"`
	Variant  string       `json:"variant,omitempty"`
	Middle   int          `json:"middle_db,omitzero"`
	GateDB   int          `json:"gate_threshold_db,omitzero"`
	Bass     int          `json:"bass_db,omitzero"`
	Treble   int          `json:"treble_db,omitzero"`
	Gain     int          `json:"amp_gain_db,omitzero"`
	Steps    []Adjustment `json:"steps,omitempty"`
	Reason   string       `json:"reason,omitempty"`
	Warnings []string     `json:"warnings,omitempty"`
}

func Decode(data []byte, v any) error {
	if !assetcredit.StrictJSON(data, v) {
		return Invalid
	}
	return nil
}

// Resolver belongs to one request or chooser scan. Reuse the selected
// download across EQ variants. Rig preparation still verifies each SHA.
type Resolver struct {
	Catalog  *library.Catalog
	download library.Entry
}

func (a *Resolver) referencedEntry(ctx context.Context, ref Ref, kind string) (library.Entry, Credit, error) {
	if kind == "nam" && ref.downloaded() {
		e := a.download
		if e.Path == "" || e.Hash != ref.SHA || downloadID(e.Path) != ref.ID {
			var err error
			e, err = downloadedEntry(ctx, ref)
			if err != nil {
				return library.Entry{}, Credit{}, err
			}
			a.download = e
		}
		cr, err := credit(e)
		return e, cr, err
	}
	c := a.Catalog
	if c == nil {
		return library.Entry{}, Credit{}, NoMatch
	}
	for _, e := range c.Entries {
		if e.Kind == kind && e.Hash == ref.SHA && ref.SHA != "" && id(e) == ref.ID && dsp.DirectAssetPath(e.Path) {
			cr, err := credit(e)
			return e, cr, err
		}
	}
	return library.Entry{}, Credit{}, Changed
}

func (a *Resolver) block(ctx context.Context, ref Ref, kind string, receipts *[]assetcredit.Receipt) (dsp.Block, error) {
	e, cr, err := a.referencedEntry(ctx, ref, kind)
	if err != nil {
		return dsp.Block{}, err
	}
	if e.Role != "" && e.Role != ref.Role {
		return dsp.Block{}, Unknown
	}
	if receipts != nil {
		var r assetcredit.Receipt
		if e.CreditState == assetcredit.Verified {
			r = assetcredit.Receipt{Credit: assetcredit.Credit(cr), SHA: e.Hash, Role: e.Role}
		}
		*receipts = append(*receipts, r)
	}
	b := e.Block(kind)
	b.Role = ref.Role
	b.ToneAsset = true
	// Search tags are not part of the reviewed proposal.
	b.Tags = nil
	b.Author, b.Source, b.License = cr.Author, cr.Source, cr.License
	return b, nil
}

// Resolve constructs a fresh serial chain. Caller-supplied prose is never displayed.
func Resolve(c *library.Catalog, s PlanSpec, base config.Preset) (config.Preset, error) {
	return (&Resolver{Catalog: c}).Resolve(context.Background(), s, base)
}

func (a *Resolver) Resolve(ctx context.Context, s PlanSpec, base config.Preset) (config.Preset, error) {
	return a.resolve(ctx, s, base, nil)
}

// ResolveWithReceipts snapshots the receipts used to build the displayed
// proposal. A zero receipt represents an asset without an adjacent receipt.
func (a *Resolver) ResolveWithReceipts(ctx context.Context, s PlanSpec) (config.Preset, []assetcredit.Receipt, error) {
	var receipts []assetcredit.Receipt
	p, err := a.resolve(ctx, s, config.Preset{}, &receipts)
	if err != nil {
		return config.Preset{}, nil, err
	}
	return p, receipts, nil
}

func (a *Resolver) resolve(ctx context.Context, s PlanSpec, base config.Preset, receipts *[]assetcredit.Receipt) (config.Preset, error) {
	var zero config.Preset
	if ctx.Err() != nil {
		return zero, cancelled
	}
	master, gain, gate, _, err := s.Settings()
	if err != nil {
		return zero, err
	}
	switch s.Amp.Role {
	case "amp_cab":
		if s.Cab != nil {
			return zero, Double
		}
	case "amp_head":
		if s.Cab == nil {
			return zero, Missing
		}
		if s.Cab.Role != "cab" {
			return zero, Unknown
		}
	default:
		return zero, Unknown
	}
	amp, err := a.block(ctx, s.Amp, "nam", receipts)
	if err != nil {
		return zero, err
	}
	amp.InDB = gain
	rig := &dsp.Rig{Blocks: []dsp.Block{amp}, Gate: gate, Master: master}
	if base.Rig != nil {
		rig.FullScale = base.Rig.FullScale
		for i, old := range base.Rig.Blocks {
			if old.SendCalibrated || old.Calibrate && i != 0 {
				return zero, Unsupported
			}
			if old.Calibrate {
				rig.Blocks[0].Calibrate = true
			}
		}
	}
	if s.Cab != nil {
		cab, err := a.block(ctx, *s.Cab, "ir", receipts)
		if err != nil {
			return zero, err
		}
		rig.Blocks = append(rig.Blocks, cab)
	}
	p := config.Preset{Name: "Tone", Rig: rig, InputDB: base.InputDB, OutputDB: base.OutputDB}
	if _, err := rig.Prepare(); err != nil {
		return zero, Unsupported
	}
	return p, nil
}
func (s PlanSpec) annotated() (PlanSpec, error) {
	_, _, _, reason, err := s.Settings()
	if err != nil {
		return PlanSpec{}, err
	}
	warnings := []string{"収録用途は申告値。音量と音質は別に確認してください"}
	if s.Reason != "" && s.Reason != reason || len(s.Warnings) > 0 && !slices.Equal(s.Warnings, warnings) {
		return PlanSpec{}, Invalid
	}
	s.Reason, s.Warnings = reason, warnings
	return s, nil
}

func Plan(c *library.Catalog, specs []PlanSpec) Result {
	r, _ := (&Resolver{Catalog: c}).resolvePlans(context.Background(), specs)
	return r
}
func (a *Resolver) resolvePlans(ctx context.Context, specs []PlanSpec) (Result, []config.Preset) {
	if len(specs) < 1 || len(specs) > 3 {
		return Failure(Invalid), nil
	}
	r := Result{Version: 1, Count: len(specs), Code: "ok"}
	var presets []config.Preset
	for _, s := range specs {
		s, err := s.annotated()
		if err != nil {
			return Failure(err), nil
		}
		p, err := a.Resolve(ctx, s, config.Preset{})
		if err != nil {
			return Failure(err), nil
		}
		// Keep mutable references private to each returned candidate.
		if s.Cab != nil {
			s.Cab = new(*s.Cab)
		}
		s.Steps = slices.Clone(s.Steps)
		r.Plans = append(r.Plans, s)
		presets = append(presets, p)
	}
	return r, presets
}
