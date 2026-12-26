// Package assetpath preserves filesystem traversal when resolving local assets.
package assetpath

import (
	"os"
	"path/filepath"
	"strings"
)

// Absolute leaves parent steps and trailing separators for the OS.
func Absolute(path string) (string, error) {
	if filepath.IsAbs(path) {
		return path, nil
	}
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(dir, "/") + "/" + path, nil
}

// Parent extracts a directory without cleaning a potential symlink/.. pair.
func Parent(file string) string {
	dir, _ := filepath.Split(file)
	if dir == "" {
		return "."
	}
	return dir
}

// Resolve pins the existing prefix through the last ".." before Clean, Join
// or Rel can change its meaning. Leave the leaf for the caller to validate.
func Resolve(path string) (string, error) {
	path, err := Absolute(path)
	if err != nil {
		return "", err
	}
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

// Clean returns an absolute path ready for lexical path operations.
func Clean(path string) (string, error) {
	path, err := Resolve(path)
	if err != nil {
		return "", err
	}
	return filepath.Clean(path), nil
}

// Directory keeps unavailable settings verbatim (anchored to the current
// directory). A later open or scan must see the original failure. Use Clean
// before joining names for publication.
func Directory(path string) (string, error) {
	path, err := Absolute(path)
	if err != nil {
		return "", err
	}
	if clean, err := Clean(path); err == nil {
		return clean, nil
	}
	return path, nil
}
