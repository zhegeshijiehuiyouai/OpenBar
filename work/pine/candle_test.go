package pine

import (
	"os"
	"strings"
	"testing"
)

func TestPlotCandleHistogram(t *testing.T) {
	s, m := run(t, `//@version=6
indicator("Histogram")
v = close - 10
col = v > 0 ? #26a69a : #ff5252
plotcandle(v, v, 0, 0, title="Histogram", color=col, bordercolor=col, wickcolor=na)
`, closes(12, 8, 15))
	if len(s.Warnings) != 0 || len(s.Plots) != 1 {
		t.Fatalf("plotcandle skipped: %d plots, warnings %v", len(s.Plots), s.Warnings)
	}
	checkPlot(t, m, 0, 0, 0, 0)
	cs := m.PlotCandles[0]
	for i, want := range []float64{2, -2, 5} {
		if cs.Open[i] != want || cs.High[i] != max(want, 0) || cs.Low[i] != min(want, 0) {
			t.Errorf("bar %d OHLC = %v %v %v %v", i, cs.Open[i], cs.High[i], cs.Low[i], m.Plots[0][i])
		}
		col := float64(0x26a69aff)
		if want < 0 {
			col = float64(0xff5252ff)
		}
		if m.PlotColors[0][i] != col || cs.Border[i] != col || !near(cs.Wick[i], na) {
			t.Errorf("bar %d colors = %v %v %v", i, m.PlotColors[0][i], cs.Border[i], cs.Wick[i])
		}
	}
}

func TestMACDXDOriginalScript(t *testing.T) {
	src, err := os.ReadFile("testdata/macd_xd.pine")
	if err != nil {
		t.Fatal(err)
	}
	s, m := run(t, string(src), testBars(600))
	if len(s.Warnings) != 0 {
		t.Fatalf("original script warnings: %v", s.Warnings)
	}
	j := -1
	for i, p := range s.Plots {
		if p.Style == StyleCandles {
			j = i
		}
	}
	if j < 0 {
		t.Fatal("MACD histogram missing")
	}
	colors := map[float64]bool{}
	for i, v := range m.PlotCandles[j].Open {
		if !near(v, na) && v != 0 {
			colors[m.PlotColors[j][i]] = true
		}
	}
	if len(colors) < 3 {
		t.Fatalf("MACD histogram colors = %v", colors)
	}
	labels := m.Labels()
	if len(labels) == 0 {
		t.Fatal("MACD sums missing")
	}
	for _, l := range labels {
		if strings.ContainsAny(l.Text, "{}") {
			t.Fatalf("unformatted MACD sum %q", l.Text)
		}
	}
}

func TestPlotCandleMissingValueAndDisplay(t *testing.T) {
	s, m := run(t, `//@version=6
indicator("Candles")
plotcandle(open, high, bar_index == 1 ? na : low, close, color=na, wickcolor=#00ff00, bordercolor=#ff00ff, show_last=2, display=display.pane, force_overlay=true)
`, closes(12, 8, 15))
	checkPlot(t, m, 0, 12, na, 15)
	if !near(m.PlotCandles[0].High[1], na) || !near(m.PlotCandles[0].Low[1], na) || !s.ForceOverlay || !s.Plots[0].ForceOverlay || m.ShowLast["plot:0"] != 2 || m.Shows("plot:0", DisplayPriceScale) {
		t.Fatalf("candle missing value/display metadata incorrect")
	}
	full := s.Run(nil, closes(12, 8, 15, 11), nil, 0, Env{})
	incremental := s.Run(m, closes(12, 8, 15, 11), nil, 2, Env{})
	for i := range full.Plots[0] {
		if !near(full.Plots[0][i], incremental.Plots[0][i]) || !near(full.PlotCandles[0].Open[i], incremental.PlotCandles[0].Open[i]) || !near(full.PlotCandles[0].High[i], incremental.PlotCandles[0].High[i]) {
			t.Fatalf("incremental candle differs at %d", i)
		}
	}
}
