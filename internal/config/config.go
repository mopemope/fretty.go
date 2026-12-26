package config

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

const maxBytes = 64 << 10

const (
	DefaultSampleRateHz = 48000
	DefaultBlockFrames  = 128
	DefaultInputChannel = 0
)

// AssetDirs holds independent bases for Rig references.
type AssetDirs struct {
	ModelDir string
	IRDir    string
}

// DirectorySetting keeps the configured value alongside its resolved path.
type DirectorySetting struct {
	Key, Value, Path string
}

// MIDIOutput applies only to output expression messages in this session.
type MIDIOutput struct {
	Pickup bool
	MaxDB  *int
}

type Config struct {
	MIDIOutput        MIDIOutput `json:"-"`
	directoryValues   [4]string
	SourcePath        string    `json:"-"` // Device file selected at startup for library reloads.
	Oversample        string    `json:"-"` // CLI-only request, subject to the playback budget.
	Compare           [2]string // CLI-only NAM files or saved Rigs for playback-only comparison.
	ReampBPM          int       `json:"-"`
	ReampDI           string    `json:"-"`
	MatchLoudness     bool      `json:"-"`
	Blind             bool      `json:"-"`
	CompareFactors    [2]int    `json:"-"` // Nonzero only for two renders of one capture.
	ExtendedRiff      bool      `json:"-"` // CLI-only comparison options.
	MatchRMS          bool      `json:"-"`
	StartAI           bool      `json:"-"` // CLI-only, open the AI chooser once.
	ConfiguredLibrary bool      // --library without an explicit folder.
	LibraryDir        string    // CLI-only, never persisted.
	MIDIDevice        string    // CLI-only Linux raw MIDI input.
	Riff              bool      // CLI-only playback source, never set by a device file.
	AssetDirs
	PresetDir     string
	RigDir        string
	SchemaVersion int
	Audio         Audio
	Preset
}

type Audio struct {
	InputDevice  string
	OutputDevice string
	InputChannel int
	SampleRateHz int
	BlockFrames  int
	RoomPercent  int
	AutoNAMDBu   *float64
}

// A nil pointer represents a missing or null required field.
type fileAudio struct {
	InputDevice  *string   `json:"input_device"`
	OutputDevice *string   `json:"output_device"`
	InputChannel *int      `json:"input_channel"`
	SampleRateHz *int      `json:"sample_rate_hz"`
	BlockFrames  *int      `json:"block_frames"`
	RoomPercent  *int      `json:"room_percent"`
	AutoNAMDBu   **float64 `json:"auto_nam_dbu"`
}

type fileConfig struct {
	SchemaVersion *int       `json:"schema_version"`
	Audio         *fileAudio `json:"audio"`
	PresetDir     *string    `json:"preset_dir"`
	RigDir        *string    `json:"rig_dir"`
	IRDir         *string    `json:"ir_dir"`
	ModelDir      *string    `json:"model_dir"`
	ModelFile     *string    `json:"model_file"`
}

// Preserve floating-point syntax even for 1.0 so integer fields stay strict.
// Reject dates and times before JSON encoding can turn them into strings.
func tomlValue(value any) (any, error) {
	switch v := value.(type) {
	case int64, string, bool:
	case float64:
		return jsontext.Value(strconv.AppendFloat(nil, v, 'e', -1, 64)), nil
	case map[string]any:
		for key, elem := range v {
			item, err := tomlValue(elem)
			if err != nil {
				return nil, err
			}
			v[key] = item
		}
	case []any:
		for i, elem := range v {
			item, err := tomlValue(elem)
			if err != nil {
				return nil, err
			}
			v[i] = item
		}
	default:
		return nil, errors.New("Invalid TOML field type. Check the config template")
	}
	return value, nil
}

// Return the original bytes for library change detection, including TOML comments.
func readFile(path string, dst any) ([]byte, error) {
	// Check before opening so a FIFO cannot stall validation or startup.
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, errors.New("Configuration must be a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxBytes {
		return nil, errors.New("Configuration exceeds 64 KiB")
	}
	source := data
	if strings.EqualFold(filepath.Ext(path), ".toml") {
		var table map[string]any
		if err := toml.Unmarshal(data, &table); err != nil {
			var syntax *toml.DecodeError
			if errors.As(err, &syntax) {
				line, col := syntax.Position()
				return nil, fmt.Errorf("TOML syntax error at line %d, column %d", line, col)
			}
			return nil, errors.New("Invalid TOML syntax or field type")
		}
		if _, err := tomlValue(table); err != nil {
			return nil, err
		}
		data, err = json.Marshal(table)
		if err != nil {
			return nil, errors.New("Invalid TOML configuration value")
		}
	}
	if err := json.Unmarshal(data, dst, json.RejectUnknownMembers(true)); err != nil {
		return nil, fieldError(err)
	}
	return source, nil
}

// Report field locations without quoting the input line or device values.
func fieldError(err error) error {
	var field *json.SemanticError
	if errors.As(err, &field) && field.JSONPointer != "" {
		key := strings.ReplaceAll(strings.TrimPrefix(string(field.JSONPointer), "/"), "/", ".")
		if errors.Is(err, json.ErrUnknownName) {
			switch key {
			case "audio.model_dir", "audio.ir_dir", "audio.preset_dir", "audio.rig_dir", "audio.model_file":
				return fmt.Errorf("Move %s outside audio (before [audio] in TOML)", strings.TrimPrefix(key, "audio."))
			}
			return fmt.Errorf("Unknown configuration key %q", key)
		}
		return fmt.Errorf("Invalid type or value for configuration key %q", key)
	}
	var syntax *jsontext.SyntacticError
	if errors.As(err, &syntax) {
		return fmt.Errorf("JSON syntax error at byte %d", syntax.ByteOffset)
	}
	return errors.New("Invalid configuration. Check format, keys and types")
}

func validNonemptyString(value string) bool {
	return strings.TrimSpace(value) != "" && !strings.ContainsRune(value, 0)
}

// ValidBlockFrames applies the same limits to device files and TUI overrides.
func ValidBlockFrames(n int) bool {
	switch n {
	case 64, 128, 256, 512:
		return true
	}
	return false
}

func Load(path string) (Config, error) {
	cfg, _, err := loadConfig(path)
	return cfg, err
}

// Keep the exact bytes that supplied the settings for setup's final version check.
func loadConfig(path string) (Config, []byte, error) {
	// Missing model_file means bypass. Explicit null clears the pointer.
	raw := fileConfig{
		// Omission keeps the room dry and calibration disabled. Explicit null
		// is invalid, and 0 dBu is a valid full-scale reference.
		Audio:     &fileAudio{RoomPercent: new(int), AutoNAMDBu: new(*float64)},
		ModelFile: new(string), ModelDir: new(string), IRDir: new(string),
		PresetDir: new(string), RigDir: new(string),
	}
	source, err := readFile(path, &raw)
	if err != nil {
		return Config{}, nil, err
	}
	cfg, err := raw.validate(path)
	return cfg, source, err
}

func (raw fileConfig) validate(path string) (Config, error) {
	if raw.SchemaVersion == nil || *raw.SchemaVersion != 1 {
		return Config{}, errors.New("Set schema_version to 1")
	}
	a := raw.Audio
	if a == nil {
		return Config{}, errors.New("Missing audio section")
	}
	if a.InputDevice == nil || !validNonemptyString(*a.InputDevice) {
		return Config{}, errors.New("Set audio.input_device to a PulseAudio source name")
	}
	if a.OutputDevice == nil || !validNonemptyString(*a.OutputDevice) {
		return Config{}, errors.New("Set audio.output_device to a PulseAudio sink name")
	}
	// Legacy JSON requires explicit numbers. TOML can omit them for dry playback.
	if strings.EqualFold(filepath.Ext(path), ".toml") {
		if a.InputChannel == nil {
			a.InputChannel = new(DefaultInputChannel)
		}
		if a.SampleRateHz == nil {
			a.SampleRateHz = new(DefaultSampleRateHz)
		}
		if a.BlockFrames == nil {
			a.BlockFrames = new(DefaultBlockFrames)
		}
	}
	if a.InputChannel == nil || *a.InputChannel < 0 {
		return Config{}, errors.New("Set audio.input_channel to a nonnegative integer")
	}
	if a.SampleRateHz == nil || *a.SampleRateHz != DefaultSampleRateHz {
		return Config{}, errors.New("Set audio.sample_rate_hz to 48000")
	}
	if a.BlockFrames == nil {
		return Config{}, errors.New("Missing audio.block_frames")
	}
	if a.RoomPercent == nil || *a.RoomPercent < 0 || *a.RoomPercent > 100 {
		return Config{}, errors.New("Set audio.room_percent between 0 and 100")
	}
	if a.AutoNAMDBu == nil {
		return Config{}, errors.New("Omit audio.auto_nam_dbu to disable calibration")
	}
	if v := *a.AutoNAMDBu; v != nil && !(*v >= -40 && *v <= 40) {
		return Config{}, errors.New("Set audio.auto_nam_dbu between -40 and 40")
	}
	if !ValidBlockFrames(*a.BlockFrames) {
		return Config{}, errors.New("Set audio.block_frames to 64, 128, 256 or 512")
	}
	for _, field := range []struct {
		key string
		dir *string
	}{
		{"model_dir", raw.ModelDir}, {"ir_dir", raw.IRDir},
		{"preset_dir", raw.PresetDir}, {"rig_dir", raw.RigDir},
	} {
		if field.dir == nil || (*field.dir != "" && !validNonemptyString(*field.dir)) {
			return Config{}, errors.New(field.key + " must be a directory path")
		}
	}
	if raw.ModelFile == nil || (*raw.ModelFile != "" && !validNonemptyString(*raw.ModelFile)) {
		return Config{}, errors.New("Set model_file to a path or an empty string")
	}
	return Config{
		PresetDir:     *raw.PresetDir,
		RigDir:        *raw.RigDir,
		AssetDirs:     AssetDirs{ModelDir: *raw.ModelDir, IRDir: *raw.IRDir},
		SchemaVersion: *raw.SchemaVersion,
		Audio: Audio{
			InputDevice:  *a.InputDevice,
			OutputDevice: *a.OutputDevice,
			InputChannel: *a.InputChannel,
			SampleRateHz: *a.SampleRateHz,
			BlockFrames:  *a.BlockFrames,
			RoomPercent:  *a.RoomPercent,
			AutoNAMDBu:   *a.AutoNAMDBu,
		},
		Preset: Preset{ModelFile: *raw.ModelFile},
	}, nil
}

// LibraryDirectories excludes device identifiers and playback parameters.
func (cfg Config) LibraryDirectories() [4]DirectorySetting {
	dirs := [4]DirectorySetting{
		{Key: "model_dir", Path: cfg.ModelDir},
		{Key: "ir_dir", Path: cfg.IRDir},
		{Key: "preset_dir", Path: cfg.PresetDir},
		{Key: "rig_dir", Path: cfg.RigDir},
	}
	for i := range dirs {
		dirs[i].Value = cfg.directoryValues[i]
		if dirs[i].Value == "" {
			dirs[i].Value = dirs[i].Path
		}
	}
	return dirs
}

// LoadResolved prepares device paths without opening the model or scanning its directory.
func LoadResolved(path string) (Config, error) {
	if path == "" {
		var err error
		path, err = DefaultPath()
		if err != nil {
			return Config{}, err
		}
	}
	path, err := absolutePath(path)
	if err != nil {
		return Config{}, err
	}
	cfg, err := Load(path)
	if err != nil {
		var fileErr *os.PathError
		if errors.As(err, &fileErr) {
			return Config{}, fmt.Errorf("%q: %w", fileErr.Path, fileErr.Err)
		}
		return Config{}, fmt.Errorf("%q: %w", path, err)
	}
	cfg.SourcePath = path
	base := filepath.Dir(path)
	// Dir cleans ".." lexically, which can change the parent that the OS
	// actually used to open the config. Do not resolve the config file itself:
	// a symlink to a config still uses the directory of the named file.
	if strings.Contains(path, "/../") {
		dir, _ := filepath.Split(path)
		base, err = filepath.EvalSymlinks(dir)
		if err != nil {
			return Config{}, fmt.Errorf("%q: %w", dir, err)
		}
	}
	for i, dir := range []*string{&cfg.ModelDir, &cfg.IRDir, &cfg.PresetDir, &cfg.RigDir} {
		cfg.directoryValues[i] = *dir
		if *dir == "" {
			continue
		}
		if !filepath.IsAbs(*dir) {
			*dir = strings.TrimSuffix(base, "/") + "/" + *dir
		}
		*dir, err = AbsoluteAssetPath(*dir)
		if err != nil {
			return Config{}, err
		}
	}
	if cfg.ModelDir != "" {
		base = cfg.ModelDir
	}
	if cfg.ModelFile != "" && !filepath.IsAbs(cfg.ModelFile) {
		// Preserve embedded .. and trailing separators for the OS, as for Presets.
		cfg.ModelFile = strings.TrimSuffix(base, "/") + "/" + cfg.ModelFile
	}
	return cfg, nil
}

// LoadPreset and LoadRig resolve command-line paths before resolving the
// references inside the selected file. Library entries already have full paths.
func (cfg Config) LoadPreset(file string) (Preset, error) {
	return LoadPresetWithModelDir(resolveAsset("", cfg.PresetDir, file), cfg.ModelDir)
}

func (cfg Config) LoadRig(file string) (Preset, error) {
	return LoadRigWithDirs(resolveAsset("", cfg.RigDir, file), cfg.AssetDirs)
}

// Explicit local paths are relative to the referring file, or the working
// directory when the reference came from the command line.
// Let the OS resolve symlinks, embedded .. and trailing separators.
func resolveAsset(path, base, file string) string {
	if filepath.IsAbs(file) {
		return file
	}
	if base != "" && !strings.HasPrefix(file, "./") && !strings.HasPrefix(file, "../") {
		return strings.TrimSuffix(base, "/") + "/" + file
	}
	if path == "" {
		return file
	}
	dir, _ := filepath.Split(path)
	if strings.HasPrefix(file, "./") && !strings.HasPrefix(file, ".//") {
		file = file[2:]
	}
	return dir + file
}

// AbsoluteAssetPath pins a path for the catalog or a save operation.
// Resolve the existing prefix through the last ".." before Clean or Abs
// can collapse a symlink and its parent. Leave the leaf (possibly a symlink
// or a directory that has yet to be created) untouched.
func AbsoluteAssetPath(path string) (string, error) {
	path, err := absolutePath(path)
	if err != nil {
		return "", err
	}
	path, err = resolveParentSteps(path)
	if err != nil {
		return "", err
	}
	return filepath.Clean(path), nil
}

func resolveParentSteps(path string) (string, error) {
	i := strings.LastIndex(path+"/", "/../")
	if i < 0 {
		return path, nil
	}
	prefix, err := filepath.EvalSymlinks(path[:i+3])
	if err != nil {
		return "", err
	}
	return prefix + path[i+3:], nil
}

// ExplicitModelPath resolves a single user-entered path from the working
// directory. Leave symlink/.. components for the OS to resolve.
func ExplicitModelPath(path string) (string, error) { return absolutePath(path) }

func absolutePath(path string) (string, error) {
	if filepath.IsAbs(path) {
		return path, nil
	}
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(dir, "/") + "/" + path, nil
}
