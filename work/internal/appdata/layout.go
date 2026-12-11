// Package appdata locates portable application data and migrates legacy trees.
package appdata

import (
	"os"
	"path/filepath"
	"strings"
)

type Layout struct {
	Root  string
	Cache string
	Logs  string
	Temp  string
}

// FromExecutable computes paths without creating directories or changing the environment.
func FromExecutable(exe string) Layout {
	dir := filepath.Dir(exe)
	if filepath.Base(dir) == "MacOS" && filepath.Base(filepath.Dir(dir)) == "Contents" {
		bundle := filepath.Dir(filepath.Dir(dir))
		if strings.EqualFold(filepath.Ext(bundle), ".app") {
			dir = filepath.Dir(bundle)
		}
	}
	root := filepath.Join(dir, "appdata")
	return Layout{Root: root, Cache: filepath.Join(root, "cache"), Logs: filepath.Join(root, "logs"), Temp: filepath.Join(root, "tmp")}
}

func Current() (Layout, error) {
	exe, err := os.Executable()
	if err != nil {
		return Layout{}, err
	}
	return FromExecutable(exe), nil
}
