package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/egoist/mygo"

	"candle/internal/appdata"
)

func TestPortableFrameworkPaths(t *testing.T) {
	layout := appdata.FromExecutable(filepath.Join(t.TempDir(), "OpenBar.exe"))
	for _, name := range []string{"APPDATA", "LOCALAPPDATA", "TEMP", "TMP", "TMPDIR", "XDG_CONFIG_HOME", "XDG_CACHE_HOME"} {
		t.Setenv(name, os.Getenv(name))
	}
	for _, name := range []mygo.PathName{mygo.PathAppData, mygo.PathUserData, mygo.PathCache, mygo.PathLogs, mygo.PathTemp} {
		t.Cleanup(func() { mygo.App.SetPath(name, "") })
	}
	if err := configurePortablePaths(layout); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[mygo.PathName]string{
		mygo.PathUserData: layout.Root, mygo.PathCache: layout.Cache,
		mygo.PathLogs: layout.Logs, mygo.PathTemp: layout.Temp,
	} {
		got, err := mygo.App.Path(name)
		if err != nil || got != want {
			t.Fatalf("%s = %q, %v; want %q", name, got, err, want)
		}
	}
	if runtime.GOOS == "windows" {
		if dir, err := os.UserCacheDir(); err != nil || dir != layout.Cache {
			t.Fatalf("framework shader cache base = %q, %v", dir, err)
		}
		if dir, err := os.UserConfigDir(); err != nil || dir != layout.Root {
			t.Fatalf("framework config base = %q, %v", dir, err)
		}
	}
}

func TestPortableMigratedChartAndIndicator(t *testing.T) {
	old := t.TempDir()
	layout := appdata.FromExecutable(filepath.Join(t.TempDir(), "OpenBar.exe"))
	saved := defaultSettings()
	saved.Charts[0].Symbol, saved.Charts[0].Interval = "ETHUSDT", "4h"
	saved.Watch = []string{"ETHUSDT", "BTCUSDT"}
	saved.Charts[0].Indicators = []indicator{{Kind: "pine:双均线", Params: []float64{9, 21}}}
	if err := saveSettings(filepath.Join(old, "settings.json"), saved); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(old, "indicators"), 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(old, "indicators", "双均线.pine"), crossScript)
	if err := appdata.Migrate([]appdata.Source{{Name: "settings-OpenBar", Path: old, Destination: layout.Root}}); err != nil {
		t.Fatal(err)
	}
	restored := loadSettings(filepath.Join(layout.Root, "settings.json"))
	if restored.Charts[0].Symbol != "ETHUSDT" || restored.Charts[0].Interval != "4h" || restored.Watch[0] != "ETHUSDT" {
		t.Fatalf("chart settings lost: %+v", restored.Charts)
	}
	before := customs
	customs = map[string]*indKind{}
	t.Cleanup(func() { customs = before })
	a := testAppFrom(restored)
	a.file = filepath.Join(layout.Root, "settings.json")
	files, _ := readScripts(a.indicatorsDir(), nil)
	a.takeScripts(files, true)
	a.open("ETHUSDT", "4h")
	a.bars, a.loading, a.atStart = fakeBars(100, 14_400_000), false, true
	tt := newTester(a, true)
	tt.Frame()
	tt.Frame()
	if findInd(a, "pine:双均线") == nil || !strings.Contains(strings.Join(tt.Texts(), " "), "ETH") {
		t.Fatal("migrated chart and custom indicator did not render")
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("old data remains after verified migration: %v", err)
	}
}
