package main

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"candle/lang"
)

func TestStatusLineInputsWithUpstreamSettings(t *testing.T) {
	for _, tc := range []struct {
		name, mode            string
		global, hidden, shown bool
	}{
		{"personal default", "", false, false, false},
		{"global enabled", "", true, false, true},
		{"upstream hidden", "", true, true, false},
		{"personal show override", "show", false, true, true},
		{"personal hide override", "hide", true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := fmt.Sprintf(`{"Chart":{"IndLegendInputs":%t},"Charts":[{"Symbol":"BTCUSDT","Interval":"1h","Indicators":[{"Kind":"ma","LegendInputs":%q,"NoStatusInputs":%t}]}]}`, tc.global, tc.mode, tc.hidden)
			a := testAppFrom(parseSettings([]byte(data)))
			tt := newTester(a, true)
			if _, ok := tt.Find("MA 5"); ok != tc.shown {
				t.Fatalf("input visibility = %v, want %v", ok, tc.shown)
			}
			if !tc.shown {
				findBounds(t, tt, "MA")
			}
		})
	}
}

func TestStatusLineValuesWithIndicatorOverrides(t *testing.T) {
	for _, global := range []bool{false, true} {
		for _, hidden := range []bool{false, true} {
			t.Run(fmt.Sprintf("global=%t/hidden=%t", global, hidden), func(t *testing.T) {
				a := withIndicators("ma")
				a.set.Chart.IndLegendValues = global
				ind := &a.indicators[0]
				ind.NoStatusValues = hidden
				tt := newTester(a, true)
				kind := kindOfMust(t, "ma")
				s := a.seriesFor(ind)
				value := a.valueText(kind, s.at(0, len(a.bars)-1))
				if got := tt.HasText(value); got != (global && !hidden) {
					t.Fatalf("legend value visibility = %v, want %v", got, global && !hidden)
				}
				if len(a.newestTags(ind, kind, s, true)) == 0 {
					t.Fatal("status line override hid the price axis label")
				}
			})
		}
	}
}

func TestStatusLineValuesDefaults(t *testing.T) {
	for _, tc := range []struct {
		name, data string
		want       bool
	}{
		{"new", "", true},
		{"legacy", `{"Chart":{"Values":false,"IndValues":false}}`, true},
		{"disabled", `{"Chart":{"IndLegendValues":false}}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "settings.json")
			if tc.data != "" {
				write(t, file, tc.data)
			}
			a := testAppFrom(loadSettings(file))
			a.addIndicator(kindOfMust(t, "ma"))
			tt := newTester(a, true)
			if _, ok := tt.Find("MA"); !ok || tt.HasText("MA 5") {
				t.Fatal("new and legacy settings should show the title without inputs")
			}
			value := a.valueText(kindOfMust(t, "ma"), a.seriesFor(&a.indicators[0]).at(0, len(a.bars)-1))
			if a.set.Chart.IndLegendValues != tc.want || tt.HasText(value) != tc.want {
				t.Fatalf("%s: enabled=%v, readout=%v, want %v", tc.name, a.set.Chart.IndLegendValues, tt.HasText(value), tc.want)
			}
			if tc.name == "legacy" && (a.set.Chart.Values || a.set.Chart.IndValues) {
				t.Fatal("loading the new default changed existing preferences")
			}
		})
	}
}

func TestStatusLineValuesAcrossCharts(t *testing.T) {
	a := layoutApp("2h")
	for _, cl := range a.cells {
		// Keep values stable while the pointer moves between the chart and settings.
		for i := range cl.bars {
			cl.bars[i].O, cl.bars[i].C = 12345, 12345
			cl.bars[i].H, cl.bars[i].L = 12346, 12344
		}
		a.on(cl, func() {
			a.addIndicator(kindOfMust(t, "ma"))
			a.addIndicator(kindOfMust(t, "rsi"))
		})
	}
	a.file = filepath.Join(t.TempDir(), "settings.json")
	a.save()
	tt := newTester(a, true)
	var values []string
	for i := range a.indicators {
		ind := &a.indicators[i]
		values = append(values, a.valueText(kindOfMust(t, ind.Kind), a.seriesFor(ind).at(0, len(a.bars)-1)))
	}
	check := func(want bool) {
		t.Helper()
		for _, value := range values {
			n := 0
			for _, text := range tt.Texts() {
				if text == value {
					n++
				}
			}
			if (want && n != 2) || (!want && n != 0) {
				t.Fatalf("enabled=%v: %q appears on %d charts, want both or neither: %v", want, value, n, tt.Texts())
			}
		}
		for _, name := range []string{"MA", "RSI"} {
			if _, ok := tt.Find(name); !ok {
				t.Fatalf("missing indicator name %q", name)
			}
		}
		if !a.set.Chart.IndValues {
			t.Fatal("status line switch changed price axis values")
		}
	}
	check(true)
	openSettings(t, tt, "状态行")
	click(t, tt, "数值")
	check(false)
	click(t, tt, "取消")
	check(true)
	if !loadSettings(a.file).Chart.IndLegendValues {
		t.Fatal("cancel saved the preview")
	}
	openSettings(t, tt, "状态行")
	click(t, tt, "数值")
	check(false)
	click(t, tt, "确认")
	check(false)
	if loadSettings(a.file).Chart.IndLegendValues {
		t.Fatal("confirm did not persist the disabled value")
	}
	openSettings(t, tt, "状态行")
	click(t, tt, "数值")
	check(true)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	check(false)
	openSettings(t, tt, "状态行")
	click(t, tt, "恢复默认")
	check(true)
	click(t, tt, "取消")
	check(false)
	openSettings(t, tt, "状态行")
	click(t, tt, "恢复默认")
	click(t, tt, "确认")
	check(true)
	if !loadSettings(a.file).Chart.IndLegendValues {
		t.Fatal("confirmed defaults were not saved")
	}
}

func TestStatusLineIndicatorLabels(t *testing.T) {
	a := withIndicators("ma", "macd")
	a.file = filepath.Join(t.TempDir(), "settings.json")
	tt := newTester(a, true)
	check := func(ma, macd string) {
		t.Helper()
		for _, label := range []string{ma, macd} {
			if _, ok := tt.Find(label); !ok {
				t.Fatalf("missing legend row %q: %v", label, tt.Texts())
			}
		}
	}
	check("MA", "MACD")
	openSettings(t, tt, "状态行")
	click(t, tt, "输入参数")
	check("MA 5", "MACD 12 26 9")
	click(t, tt, "指标标题")
	check("5", "12 26 9")
	click(t, tt, "取消")
	check("MA", "MACD")
	hoverRow(t, tt, "MA")
	click(t, tt, "指标设置")
	click(t, tt, "样式")
	click(t, tt, "状态行中的输入")
	click(t, tt, "始终显示")
	check("MA 5", "MACD")
	click(t, tt, "确认")
	a = testAppFrom(loadSettings(a.file))
	tt = newTester(a, true)
	check("MA 5", "MACD")
	openSettings(t, tt, "状态行")
	click(t, tt, "输入参数")
	click(t, tt, "确认")
	check("MA 5", "MACD 12 26 9")
	hoverRow(t, tt, "MA 5")
	click(t, tt, "指标设置")
	click(t, tt, "样式")
	click(t, tt, "状态行中的输入")
	click(t, tt, "始终隐藏")
	check("MA", "MACD 12 26 9")
	click(t, tt, "恢复默认")
	check("MA 5", "MACD 12 26 9")
	click(t, tt, "取消")
	check("MA 5", "MACD 12 26 9")
}

func TestStatusLineWithoutIndicatorTitle(t *testing.T) {
	a := withIndicators("ma")
	tt := newTester(a, true)
	row := findBounds(t, tt, "MA")
	openSettings(t, tt, "状态行")
	click(t, tt, "指标标题")
	click(t, tt, "确认")
	if tt.HasText("MA") || !tt.HasText(a.valueText(kindOfMust(t, "ma"), a.seriesFor(&a.indicators[0]).at(0, len(a.bars)-1))) {
		t.Fatal("hiding the title should leave just the value")
	}
	tt.MoveTo(testPoint(row.X+8, row.Y+row.H/2))
	tt.Frame()
	tt.Frame()
	click(t, tt, "指标设置")
	if !a.indDialog {
		t.Fatal("settings should remain accessible without a title")
	}
}

func TestStatusLineSettingsNavigation(t *testing.T) {
	for _, tag := range []string{"zh-Hans", "en"} {
		t.Run(tag, func(t *testing.T) {
			lang.Set(tag)
			t.Cleanup(func() { lang.Set("") })
			a := testApp()
			a.set.Chart.Logo = false
			a.set.Chart.Zone = "Asia/Shanghai"
			a.set.Chart.BreakStyle = "dotted"
			before := a.set.Chart
			tt := newTester(a, true)
			click(t, tt, lang.T("图表设置"))
			lastY := float32(-1)
			for _, name := range []string{"外观", "K线", "状态行", "坐标和线条", "图表", "数据源", "缓存管理", "本地接口", "同步", "交易", "关于"} {
				r := findBounds(t, tt, lang.T(name))
				if r.Y <= lastY {
					t.Fatalf("page %q is out of order", name)
				}
				lastY = r.Y
			}
			click(t, tt, lang.T("状态行"))
			for _, name := range []string{"Logo", "标题", "图表值", "K线变化值", "成交量", "指标", "指标标题", "输入参数", "数值"} {
				if !tt.HasText(lang.T(name)) {
					t.Fatalf("missing status line setting %q", name)
				}
			}
			if findBounds(t, tt, "Logo").Y >= findBounds(t, tt, lang.T("标题")).Y {
				t.Fatal("Logo should precede Title")
			}
			shot(t, tt, "status-line-settings-"+tag)
			click(t, tt, "Logo")
			click(t, tt, lang.T("标题"))
			if a.set.Chart.Title || !a.set.Chart.Logo {
				t.Fatal("Title changed the stored Logo preference")
			}
			click(t, tt, lang.T("图表"))
			click(t, tt, lang.T("状态行"))
			if _, ok := tt.Find("Logo"); ok {
				t.Fatal("Logo is available without Title")
			}
			click(t, tt, lang.T("标题"))
			for _, name := range []string{"图表值", "K线变化值", "成交量", "数值"} {
				click(t, tt, lang.T(name))
			}
			st := a.set.Chart
			if st.Values || st.Change || st.VolumeValue || st.IndLegendValues || !st.Volume || !st.IndValues {
				t.Fatalf("status line settings affected wrong fields: %+v", st)
			}
			click(t, tt, lang.T("图表"))
			shot(t, tt, "canvas-settings-"+tag)
			for _, name := range []string{"垂直网格线", "水平网格线", "交易日分隔线"} {
				click(t, tt, lang.T(name))
			}
			if a.set.Chart.VertGrid || a.set.Chart.HorzGrid || !a.set.Chart.Breaks || a.set.Chart.BreakStyle != "dotted" {
				t.Fatal("canvas settings lost their existing state")
			}
			click(t, tt, lang.T("坐标和线条"))
			if !tt.HasText(lang.T("上海")) || !tt.HasText(lang.T("坐标文字")) {
				t.Fatal("timezone or axis text moved from the scales page")
			}
			click(t, tt, lang.T("取消"))
			if a.set.Chart != before {
				t.Fatal("cancel did not restore migrated settings")
			}
		})
	}
}
