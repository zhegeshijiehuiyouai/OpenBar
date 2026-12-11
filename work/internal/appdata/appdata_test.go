package appdata_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"candle/internal/appdata"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func content(t *testing.T, path, expected string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || string(got) != expected {
		t.Fatalf("%s: got %q, %v; want %q", path, got, err, expected)
	}
}

func absent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("%s still exists or cannot be checked: %v", path, err)
	}
}

func TestLayoutHasNoSideEffects(t *testing.T) {
	base := t.TempDir()
	for _, exe := range []string{
		filepath.Join(base, "portable", "OpenBar.exe"),
		filepath.Join(base, "portable", "OpenBar"),
		filepath.Join(base, "portable", "OpenBar.app", "Contents", "MacOS", "OpenBar"),
	} {
		layout := appdata.FromExecutable(exe)
		root := filepath.Join(base, "portable", "appdata")
		want := appdata.Layout{Root: root, Cache: filepath.Join(root, "cache"), Logs: filepath.Join(root, "logs"), Temp: filepath.Join(root, "tmp")}
		if layout != want {
			t.Fatalf("FromExecutable(%q) = %+v; want %+v", exe, layout, want)
		}
		absent(t, filepath.Join(base, "portable"))
	}
	layout := appdata.FromExecutable(filepath.Join(base, "Other", "Contents", "MacOS", "binary"))
	if layout.Root != filepath.Join(base, "Other", "Contents", "MacOS", "appdata") {
		t.Fatalf("non-app directory treated as a bundle: %+v", layout)
	}
}

func TestMissingSourcesDoNothing(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "portable", "appdata")
	err := appdata.Migrate([]appdata.Source{{Name: "openbar-config", Path: filepath.Join(base, "old", "OpenBar"), Destination: root}})
	if err != nil {
		t.Fatal(err)
	}
	absent(t, filepath.Join(base, "portable"))
	if err := appdata.Migrate(nil); err != nil {
		t.Fatal(err)
	}
}

func TestMigrateAllDataAndRepeat(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "portable", "appdata")
	old := filepath.Join(base, "old-config", "OpenBar")
	cache := filepath.Join(base, "old-cache", "OpenBar")
	candle := filepath.Join(base, "old-config", "Candle")
	files := map[string]string{
		"settings.json":        `{ "theme": "dark" }`,
		"indicators/中文指标.pine": "指标 = 42\n",
		"credentials.json":     `{ "token": "secret" }`,
		".hidden":              "hidden settings",
	}
	for relative, data := range files {
		write(t, filepath.Join(old, filepath.FromSlash(relative)), data)
	}
	write(t, filepath.Join(cache, "market", "bars.bin"), "cached market bars")
	write(t, filepath.Join(candle, "old-layout.json"), "old Candle layout")
	if err := os.MkdirAll(filepath.Join(old, "empty"), 0700); err != nil {
		t.Fatal(err)
	}
	sources := []appdata.Source{
		{Name: "openbar-config", Path: old, Destination: root},
		{Name: "openbar-cache", Path: cache, Destination: filepath.Join(root, "cache")},
		{Name: "candle-config", Path: candle, Destination: root},
	}
	if err := appdata.Migrate(sources); err != nil {
		t.Fatal(err)
	}
	for relative, data := range files {
		content(t, filepath.Join(root, filepath.FromSlash(relative)), data)
	}
	content(t, filepath.Join(root, "cache", "market", "bars.bin"), "cached market bars")
	content(t, filepath.Join(root, "old-layout.json"), "old Candle layout")
	if info, err := os.Stat(filepath.Join(root, "empty")); err != nil || !info.IsDir() {
		t.Fatalf("empty directory lost: %v", err)
	}
	for _, source := range sources {
		absent(t, source.Path)
	}
	if err := appdata.Migrate(sources); err != nil {
		t.Fatal(err)
	}
	absent(t, filepath.Join(root, "legacy"))
}

func TestConflictsPreservePortableAndEveryLegacyVersion(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "appdata")
	old := filepath.Join(base, "old", "OpenBar")
	write(t, filepath.Join(root, "settings.json"), "portable")
	write(t, filepath.Join(root, "same.json"), "identical")
	write(t, filepath.Join(root, "indicators"), "portable file occupying a directory")
	write(t, filepath.Join(root, "directory-conflict", "keep"), "portable child")
	sources := []appdata.Source{{Name: "openbar-config", Path: old, Destination: root}}
	for _, version := range []string{"legacy one", "legacy two", "legacy two"} {
		write(t, filepath.Join(old, "settings.json"), version)
		write(t, filepath.Join(old, "same.json"), "identical")
		write(t, filepath.Join(old, "indicators", "中文.pine"), "legacy indicator")
		write(t, filepath.Join(old, "directory-conflict"), "legacy file occupying a directory")
		if err := appdata.Migrate(sources); err != nil {
			t.Fatal(err)
		}
		absent(t, old)
	}
	content(t, filepath.Join(root, "settings.json"), "portable")
	content(t, filepath.Join(root, "legacy", "openbar-config", "settings.json"), "legacy one")
	content(t, filepath.Join(root, "same.json"), "identical")
	content(t, filepath.Join(root, "indicators"), "portable file occupying a directory")
	content(t, filepath.Join(root, "legacy", "openbar-config", "indicators", "中文.pine"), "legacy indicator")
	content(t, filepath.Join(root, "directory-conflict", "keep"), "portable child")
	content(t, filepath.Join(root, "legacy", "openbar-config", "directory-conflict"), "legacy file occupying a directory")
	var archived []string
	err := filepath.WalkDir(filepath.Join(root, "legacy", "openbar-config", ".versions"), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Name() == "settings.json" {
			content(t, path, "legacy two")
			archived = append(archived, path)
		}
		return nil
	})
	if err != nil || len(archived) != 1 {
		t.Fatalf("expected one idempotent second version, got %v, %v", archived, err)
	}
}

func TestDuplicateConfigAndCacheBase(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "appdata")
	old := filepath.Join(base, "old", "OpenBar")
	write(t, filepath.Join(old, "settings"), "keep")
	sources := []appdata.Source{
		{Name: "appdata", Path: old, Destination: root},
		{Name: "cache", Path: old, Destination: root},
	}
	if err := appdata.Migrate(sources); err != nil {
		t.Fatal(err)
	}
	content(t, filepath.Join(root, "settings"), "keep")
	absent(t, old)
}

func TestFilesystemFailureKeepsEverySource(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "appdata")
	first := filepath.Join(base, "old", "OpenBar")
	second := filepath.Join(base, "old", "Candle")
	write(t, filepath.Join(first, "settings"), "first original")
	write(t, filepath.Join(second, "settings"), "second original")
	write(t, filepath.Join(root, "legacy"), "blocks conflict archive")
	err := appdata.Migrate([]appdata.Source{
		{Name: "openbar", Path: first, Destination: root},
		{Name: "candle", Path: second, Destination: root},
	})
	if err == nil {
		t.Fatal("migration succeeded despite blocked archive")
	}
	content(t, filepath.Join(first, "settings"), "first original")
	content(t, filepath.Join(second, "settings"), "second original")
	content(t, filepath.Join(root, "settings"), "first original")
	content(t, filepath.Join(root, "legacy"), "blocks conflict archive")
}

func TestInvalidPathsCreateNothingAndRetainOriginals(t *testing.T) {
	for _, scenario := range []string{"relative", "overlap", "reverse overlap", "nested sources", "duplicate different destination", "duplicate name", "name traversal", "wrong destination"} {
		t.Run(scenario, func(t *testing.T) {
			base := t.TempDir()
			root := filepath.Join(base, "portable", "appdata")
			old := filepath.Join(base, "old", "OpenBar")
			write(t, filepath.Join(old, "settings"), "original")
			sources := []appdata.Source{{Name: "old", Path: old, Destination: root}}
			switch scenario {
			case "relative":
				sources[0].Path = "old"
			case "overlap":
				sources[0].Path = root
			case "reverse overlap":
				sources[0].Destination = filepath.Join(old, "appdata")
			case "nested sources":
				sources = append(sources, appdata.Source{Name: "nested", Path: filepath.Join(old, "child"), Destination: root})
			case "duplicate different destination":
				sources = append(sources, appdata.Source{Name: "cache", Path: old, Destination: filepath.Join(root, "cache")})
			case "duplicate name":
				other := filepath.Join(base, "other", "Candle")
				write(t, filepath.Join(other, "settings"), "other original")
				sources = append(sources, appdata.Source{Name: "old", Path: other, Destination: root})
			case "name traversal":
				sources[0].Name = "../escape"
			case "wrong destination":
				sources[0].Destination = filepath.Join(base, "other")
			}
			if err := appdata.Migrate(sources); err == nil {
				t.Fatal("unsafe migration accepted")
			}
			content(t, filepath.Join(old, "settings"), "original")
			absent(t, filepath.Join(base, "portable"))
		})
	}
}

func TestLinksAreRejectedWithoutLosingOriginals(t *testing.T) {
	for _, location := range []string{"source", "source root", "destination", "destination root"} {
		t.Run(location, func(t *testing.T) {
			base := t.TempDir()
			root := filepath.Join(base, "appdata")
			old := filepath.Join(base, "old", "OpenBar")
			outside := filepath.Join(base, "outside")
			write(t, filepath.Join(outside, "untouched"), "external")
			write(t, filepath.Join(old, "settings"), "original")
			var link string
			switch location {
			case "source":
				link = filepath.Join(old, "link")
			case "source root":
				old = filepath.Join(base, "old", "linked")
				link = old
			case "destination":
				if err := os.MkdirAll(root, 0700); err != nil {
					t.Fatal(err)
				}
				link = filepath.Join(root, "settings")
			case "destination root":
				link = root
			}
			makeDirectoryLink(t, outside, link)
			if err := appdata.Migrate([]appdata.Source{{Name: "openbar", Path: old, Destination: root}}); err == nil {
				t.Fatal("link accepted")
			}
			content(t, filepath.Join(outside, "untouched"), "external")
			if location != "source root" {
				content(t, filepath.Join(old, "settings"), "original")
			}
			if location == "source" || location == "source root" {
				absent(t, root)
			}
		})
	}
}

func TestSamePortableContentsRemainIdentical(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "appdata")
	old := filepath.Join(base, "old", "OpenBar")
	write(t, filepath.Join(root, "settings"), "same")
	write(t, filepath.Join(old, "settings"), "same")
	before, err := os.Stat(filepath.Join(root, "settings"))
	if err != nil {
		t.Fatal(err)
	}
	if err := appdata.Migrate([]appdata.Source{{Name: "old", Path: old, Destination: root}}); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(filepath.Join(root, "settings"))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before.ModTime(), after.ModTime()) || !os.SameFile(before, after) {
		t.Fatal("identical portable file was rewritten")
	}
	absent(t, filepath.Join(root, "legacy"))
}

func TestCacheOnlyConflictsArchiveUnderPortableRoot(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "appdata")
	old := filepath.Join(base, "old-cache", "OpenBar")
	write(t, filepath.Join(old, "shader.bin"), "old shader")
	write(t, filepath.Join(root, "cache", "shader.bin"), "portable shader")
	source := appdata.Source{Name: "openbar-cache", Path: old, Destination: filepath.Join(root, "cache")}
	if err := appdata.Migrate([]appdata.Source{source, source}); err != nil {
		t.Fatal(err)
	}
	content(t, filepath.Join(root, "cache", "shader.bin"), "portable shader")
	content(t, filepath.Join(root, "legacy", "openbar-cache", "shader.bin"), "old shader")
	absent(t, filepath.Join(root, "cache", "legacy"))
	absent(t, old)
}
