package main

import (
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCustomPlotCandleHistogram(t *testing.T) {
	for _, overlay := range []bool{false, true} {
		t.Run(map[bool]string{false: "pane", true: "overlay"}[overlay], func(t *testing.T) {
			a, dir := customApp(t)
			src := `//@version=6
indicator("Candle histogram", overlay=false)
v = bar_index % 2 == 0 ? 10 : -10
col = v > 0 ? #26a69a : #ff5252
plotcandle(v, v, 0, 0, title="Histogram", color=col, bordercolor=col, wickcolor=na)
`
			if overlay {
				src = `//@version=6
indicator("Candle histogram", overlay=true)
v = bar_index % 2 == 0 ? close * 1.01 : close * 0.99
col = bar_index % 2 == 0 ? #26a69a : #ff5252
plotcandle(v, v, close, close, title="Histogram", color=col, bordercolor=col, wickcolor=na)
`
			}
			write(t, filepath.Join(dir, "candle.pine"), src)
			files, _ := readScripts(dir, nil)
			a.takeScripts(files, true)
			k, _ := kindOf("pine:candle")
			a.addIndicator(k)
			ind := findInd(a, "pine:candle")
			tt := newTester(a, true)
			tt.MoveTo(testPoint(1319, 819))
			tt.Frame()
			tt.Frame()
			m := a.mapper()
			s := a.seriesFor(ind)
			last := len(m.bars) - 1
			for _, back := range []int{10, 11} {
				i := last - back
				v := s.vm.PlotCandles[0].Open[i]
				price := v / 2
				y := m.y(price)
				if overlay {
					price = (v + m.bars[i].C) / 2
					y = m.y(price)
				} else {
					_, panes := a.layout(a.boxH - timeH)
					pv := a.paneView(ind.ID)
					if pv.shown.lo > -10 || pv.shown.hi < 10 {
						t.Fatalf("candle range clipped: %v", pv.shown)
					}
					y = panes[0].y + pv.shown.y(price, pv.ax)
				}
				x, y := win(a, m.v.x(i, m.w, len(m.bars)), y)
				want := color.RGBA{38, 166, 154, 255}
				if i%2 != 0 {
					want = color.RGBA{255, 82, 82, 255}
				}
				if got := tt.Image().RGBAAt(int(x), int(y)); got != want {
					t.Errorf("bar %d body %v, want %v", i, got, want)
				}
			}
			shot(t, tt, "pine-candle-"+map[bool]string{false: "pane", true: "overlay"}[overlay])
		})
	}
}

func TestMACDXDChart(t *testing.T) {
	a, dir := customApp(t)
	src, err := os.ReadFile("pine/testdata/macd_xd.pine")
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "macd.pine"), string(src))
	files, _ := readScripts(dir, nil)
	a.takeScripts(files, true)
	k, _ := kindOf("pine:macd")
	a.addIndicator(k)
	ind := findInd(a, "pine:macd")
	tt := newTester(a, true)
	tt.MoveTo(testPoint(1319, 819))
	tt.Frame()
	tt.Frame()
	s := a.seriesFor(ind)
	if s.vm.Err != nil || len(k.script.Warnings) > 0 {
		t.Fatalf("original script failed: %v %v", s.vm.Err, k.script.Warnings)
	}
	for _, l := range s.vm.Labels() {
		if strings.ContainsAny(l.Text, "{}") {
			t.Fatalf("unformatted label: %q", l.Text)
		}
	}
	_, panes := a.layout(a.boxH - timeH)
	pn := panes[0]
	green, red, white := 0, 0, 0
	img := tt.Image()
	x0, y0 := win(a, 0, pn.y+24)
	x1, y1 := win(a, a.plotW, pn.y+pn.h-2)
	for y := int(y0); y < int(y1); y++ {
		for x := int(x0); x < int(x1); x++ {
			c := img.RGBAAt(x, y)
			switch c {
			case color.RGBA{38, 166, 154, 255}:
				green++
			case color.RGBA{255, 82, 82, 255}:
				red++
			case color.RGBA{255, 255, 255, 255}:
				white++
			}
		}
	}
	if green < 20 || red < 20 || white < 20 {
		t.Fatalf("MACD plot pixels: green %d red %d white %d", green, red, white)
	}
	shot(t, tt, "macd-xd-fixed")
}

func TestPlotCandleTransparentBody(t *testing.T) {
	a, dir := customApp(t)
	write(t, filepath.Join(dir, "wick.pine"), `//@version=6
indicator("Wick")
plotcandle(2, 4, -2, 0, color=na, wickcolor=#00ff00, bordercolor=na)
`)
	files, _ := readScripts(dir, nil)
	a.takeScripts(files, true)
	k, _ := kindOf("pine:wick")
	a.addIndicator(k)
	ind := findInd(a, "pine:wick")
	tt := newTester(a, true)
	tt.MoveTo(testPoint(1319, 819))
	tt.Frame()
	tt.Frame()
	m := a.mapper()
	_, panes := a.layout(a.boxH - timeH)
	pv := a.paneView(ind.ID)
	for _, tc := range []struct {
		price float64
		wick  bool
	}{{3, true}, {1, false}, {-1, true}} {
		x, y := win(a, m.v.x(len(m.bars)-10, m.w, len(m.bars)), panes[0].y+pv.shown.y(tc.price, pv.ax))
		got := tt.Image().RGBAAt(int(x), int(y))
		if (got.G > 200 && got.R < 30 && got.B < 30) != tc.wick {
			t.Errorf("price %v pixel %v, wick %v", tc.price, got, tc.wick)
		}
	}
}
