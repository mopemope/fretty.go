package main

import (
	"fmt"
	"io"
	"os"

	"github.com/mopemope/fretty/internal/assetpath"
	"github.com/mopemope/fretty/internal/config"
	"github.com/mopemope/fretty/internal/dsp"
	"github.com/mopemope/fretty/internal/recording"
)

// Doctor never queries the server or creates a recording directory.
func doctor(path string, w io.Writer) int {
	code := 0
	issue := func(what string, err error) {
		if err != nil {
			code = 1
			fmt.Fprintf(w, "%s · %v\n", what, err)
		} else {
			fmt.Fprintf(w, "%s · OK\n", what)
		}
	}
	fmt.Fprintln(w, "Offline checks · devices and recording writes untested")
	if setupCGO {
		issue("Audio build", nil)
	} else {
		issue("Audio build", fmt.Errorf("run make build-audio on Linux with cgo"))
	}
	cfg, err := config.LoadResolved(path)
	issue("Config", err)
	var exclude []string
	if err == nil {
		issue("Device names", cfg.Audio.ValidatePlayback())
		if cfg.ModelFile != "" {
			_, _, err := (dsp.Block{Kind: "nam", File: cfg.ModelFile}).ReadAsset()
			issue("Model", err)
			exclude = append(exclude, assetpath.Parent(cfg.ModelFile))
		}
		for _, dir := range cfg.LibraryDirectories() {
			if dir.Path == "" {
				continue
			}
			exclude = append(exclude, dir.Path)
			info, err := os.Lstat(dir.Path)
			if err == nil && !info.IsDir() {
				err = fmt.Errorf("expected a directory")
			}
			issue(dir.Key, err)
		}
	}
	err = recording.CheckDestination(exclude...)
	if os.IsNotExist(err) {
		fmt.Fprintln(w, "Recordings · folder not created yet")
	} else {
		issue("Recordings", err)
	}
	return code
}
