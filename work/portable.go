package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/egoist/mygo"

	"candle/internal/appdata"
)

func preparePortableData() ([]appdata.Source, error) {
	layout, err := appdata.Current()
	if err != nil {
		return nil, err
	}
	configBase, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	cacheBase, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	var sources []appdata.Source
	for _, name := range []string{"OpenBar", "Candle"} {
		sources = append(sources, appdata.Source{Name: "settings-" + name, Path: filepath.Join(configBase, name), Destination: layout.Root})
		if cacheBase != configBase {
			sources = append(sources, appdata.Source{Name: "cache-" + name, Path: filepath.Join(cacheBase, name), Destination: layout.Cache})
		}
	}
	if runtime.GOOS == "darwin" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		for _, name := range []string{"OpenBar", "Candle"} {
			sources = append(sources, appdata.Source{Name: "logs-" + name, Path: filepath.Join(home, "Library", "Logs", name), Destination: layout.Logs})
		}
	}
	for _, dir := range []string{layout.Root, layout.Cache, layout.Logs, layout.Temp} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("create portable directory: %w", err)
		}
	}
	probe, err := os.CreateTemp(layout.Root, ".write-check-*")
	if err != nil {
		return nil, fmt.Errorf("portable appdata directory must be writable: %w", err)
	}
	if err := probe.Close(); err != nil {
		return nil, err
	}
	if err := os.Remove(probe.Name()); err != nil {
		return nil, err
	}
	return sources, configurePortablePaths(layout)
}

func configurePortablePaths(layout appdata.Layout) error {
	paths := map[mygo.PathName]string{
		mygo.PathAppData:  layout.Root,
		mygo.PathUserData: layout.Root,
		mygo.PathCache:    layout.Cache,
		mygo.PathLogs:     layout.Logs,
		mygo.PathTemp:     layout.Temp,
	}
	for name, path := range paths {
		mygo.App.SetPath(name, path)
	}
	environment := map[string]string{"TMPDIR": layout.Temp}
	switch runtime.GOOS {
	case "windows":
		environment["APPDATA"] = layout.Root
		environment["LOCALAPPDATA"] = layout.Cache
		environment["TEMP"] = layout.Temp
		environment["TMP"] = layout.Temp
	case "linux":
		environment["XDG_CONFIG_HOME"] = layout.Root
		environment["XDG_CACHE_HOME"] = layout.Cache
	}
	for name, value := range environment {
		if err := os.Setenv(name, value); err != nil {
			return err
		}
	}
	return nil
}
