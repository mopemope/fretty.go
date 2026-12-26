package toneplan

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mopemope/fretty/internal/assetcredit"
	"github.com/mopemope/fretty/internal/config"
	"github.com/mopemope/fretty/internal/dsp"
	"github.com/mopemope/fretty/internal/library"
)

func credit(e library.Entry) (Credit, error) {
	r, state := assetcredit.ReadReceipt(e.Path, e.Hash)
	if state == assetcredit.Invalid || state != e.CreditState {
		return Credit{}, Changed
	}
	if state == assetcredit.Verified {
		if e.Role != r.Role || e.Author != r.Author || e.Source != r.Source || e.License != r.License {
			return Credit{}, Changed
		}
		return Credit(r.Credit), nil
	}
	c := Credit{Author: clean(e.Author), License: clean(e.License)}
	if assetcredit.PublicPage(e.Source) {
		c.Source = e.Source
	}
	return c, nil
}

var importFailed = errors.New("import_failed")

// Import is a human-only operation. Publish the asset last, with no replacement.
func Import(cfg config.Config, path string, cr Credit) Result {
	e, err := importAsset(context.Background(), cfg, path, "", "", cr, "")
	if err != nil {
		return Failure(err)
	}
	return Result{Version: 1, Count: 1, Code: "ok", Assets: []Asset{{Ref: Ref{id(e), e.Hash, "要確認"}, Credit: cr, Kind: e.Kind}}}
}

// KeepDestination reserves nothing. The final exclusive links arbitrate races.
func KeepDestination(dir, path string) (string, error) {
	if dir == "" {
		return "", errors.New("model_dir unset")
	}
	if st, err := os.Lstat(dir); err != nil || !st.IsDir() || !dsp.DirectAssetPath(dir) {
		return "", errors.New("model_dir unavailable")
	}
	ext := filepath.Ext(path)
	if !strings.EqualFold(ext, ".nam") {
		return "", errors.New("Choose one .nam file")
	}
	base := filepath.Base(path)
	dest := filepath.Join(dir, base)
	if dest == filepath.Clean(path) && dsp.DirectAssetPath(path) {
		return "", errors.New("Already in My Tones")
	}
	for i := 2; i <= 1001; i++ {
		_, asset := os.Lstat(dest)
		_, receipt := os.Lstat(dest + ".credit")
		if errors.Is(asset, os.ErrNotExist) && errors.Is(receipt, os.ErrNotExist) {
			return dest, nil
		}
		if asset != nil && !errors.Is(asset, os.ErrNotExist) || receipt != nil && !errors.Is(receipt, os.ErrNotExist) {
			return "", errors.New("Cannot inspect model_dir")
		}
		dest = filepath.Join(dir, fmt.Sprintf("%s-%d%s", strings.TrimSuffix(base, ext), i, ext))
	}
	return "", errors.New("Too many name conflicts")
}

// KeepNAM checks the exact bytes to be published against the stopped-switch
// audition. A destination change requires another confirmation.
func KeepNAM(ctx context.Context, cfg config.Config, path, dest, hash string, cr Credit, role string) (library.Entry, error) {
	var empty library.Entry
	if len(hash) != 64 || ctx.Err() != nil {
		return empty, Changed
	}
	target, err := KeepDestination(cfg.ModelDir, path)
	if err != nil {
		return empty, err
	}
	if target != dest {
		return empty, errors.New("Name changed · retry Keep")
	}
	_, err = importAsset(ctx, cfg, path, dest, hash, cr, role)
	switch err {
	case nil:
		return library.InspectKeptNAM(dest, hash)
	case Changed:
		return empty, errors.New("File changed · load again")
	case Invalid:
		return empty, errors.New("Check author, source and terms")
	case Unsupported:
		return empty, errors.New("Unsupported NAM")
	}
	return empty, errors.New("Check model_dir access or name")
}

func importAsset(ctx context.Context, cfg config.Config, path, dest, expected string, cr Credit, role string) (library.Entry, error) {
	var empty library.Entry
	dir, kind := cfg.ModelDir, "nam"
	switch strings.ToLower(filepath.Ext(path)) {
	case ".wav":
		dir, kind = cfg.IRDir, "ir"
	case ".nam":
	default:
		return empty, Invalid
	}
	if !assetcredit.ValidRole(role) || !assetcredit.Credit(cr).Valid() || dir == "" || mentionsDevice(cr.Author, cfg.Audio) || mentionsDevice(cr.Source, cfg.Audio) || mentionsDevice(cr.License, cfg.Audio) {
		return empty, Invalid
	}
	if !dsp.DirectAssetPath(dir) {
		return empty, importFailed
	}
	if st, err := os.Lstat(dir); err != nil || !st.IsDir() {
		return empty, importFailed
	}
	if st, err := os.Lstat(path); err != nil || !st.Mode().IsRegular() || !dsp.DirectAssetPath(path) {
		if expected != "" {
			return empty, Changed
		}
		return empty, importFailed
	}
	b := dsp.Block{File: path, Kind: kind, SHA256: expected}
	data, hash, err := b.ReadAsset()
	if expected != "" && err != nil {
		return empty, Changed
	}
	if err != nil {
		return empty, importFailed
	}
	if kind == "nam" {
		if err = library.CheckMetadata(data); err == nil {
			err = dsp.CheckNAMBytes(data)
		}
	} else {
		err = b.ValidateIR(data)
	}
	if err != nil {
		return empty, Unsupported
	}
	if dest == "" {
		dest = filepath.Join(dir, filepath.Base(path))
	}
	if _, err := os.Lstat(dest); !errors.Is(err, os.ErrNotExist) {
		return empty, importFailed
	}
	meta, err := json.Marshal(assetcredit.Receipt{Credit: assetcredit.Credit(cr), SHA: hash, Role: role})
	if err != nil {
		return empty, importFailed
	}
	tmp, err := stageFile(dest, data)
	if err != nil {
		return empty, importFailed
	}
	defer os.Remove(tmp)
	receipt, err := stageFile(dest, meta)
	if err != nil {
		return empty, importFailed
	}
	defer os.Remove(receipt)
	if ctx.Err() != nil || os.Link(receipt, dest+".credit") != nil {
		return empty, importFailed
	}
	if ctx.Err() != nil || os.Link(tmp, dest) != nil {
		ours, e1 := os.Lstat(receipt)
		current, e2 := os.Lstat(dest + ".credit")
		if e1 == nil && e2 == nil && os.SameFile(ours, current) {
			os.Remove(dest + ".credit")
		}
		return empty, importFailed
	}
	return library.Entry{Path: dest, Hash: hash, Kind: kind}, nil
}

func publish(dest string, data []byte) error {
	tmp, err := stageFile(dest, data)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	return os.Link(tmp, dest)
}

func stageFile(dest string, data []byte) (string, error) {
	f, err := os.CreateTemp(filepath.Dir(dest), ".tone-*")
	if err != nil {
		return "", err
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}
