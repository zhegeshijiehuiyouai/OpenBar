package main

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"candle/pine"
)

const confirmedStructureScript = `//@version=6
indicator("Structure", overlay=true)
type Pivot
    float price
    int tm
type Engine
    array<Pivot> points
var engine = Engine.new(array.new<Pivot>())
if barstate.isconfirmed
    engine.points.push(Pivot.new(close, time))
var line developing = na
if na(developing)
    developing := line.new(time, close, time, close, xloc=xloc.bar_time)
line.set_xy1(developing, engine.points.last().tm, engine.points.last().price)
line.set_xy2(developing, time, close)
plot(request.security(syminfo.tickerid, "60", ta.ema(close, 20)[1], lookahead=barmerge.lookahead_on))
plot(engine.points.size(), display=display.data_window)
`

func pineChartFixture(t testing.TB, src string, n int) *application {
	t.Helper()
	sc, err := pine.Compile(src)
	if err != nil {
		t.Fatal(err)
	}
	k := scriptKind("pine:performance", sc, "", "")
	prior := customs
	customs = map[string]*indKind{k.key: &k}
	t.Cleanup(func() { customs = prior })
	a := testApp()
	a.interval = "5m"
	a.bars = fakeBars(n, 300000)
	a.clock = a.bars[n-1].T + 1000 - time.Now().UnixMilli()
	a.indicators = []indicator{newIndicator(&k, 1, nil)}
	return a
}

func TestPineStructureChartDragAndLive(t *testing.T) {
	for _, tc := range []struct {
		scale float32
		mins  int64
	}{{1, 1}, {2, 1}, {1, 5}, {2, 5}} {
		t.Run(fmt.Sprintf("%dm/%gx", tc.mins, tc.scale), func(t *testing.T) {
			a := pineChartFixture(t, confirmedStructureScript, 3000)
			a.interval = fmt.Sprintf("%dm", tc.mins)
			all := fakeBars(5000, tc.mins*60000)
			a.bars = all[2000:]
			a.clock = all[len(all)-1].T + 1000 - time.Now().UnixMilli()
			tt := newTester(a, false)
			defer tt.Close()
			tt.SetScale(tc.scale)
			tt.Frame()
			s := a.seriesFor(&a.indicators[0])
			if s.vm == nil || s.vm.Err != nil {
				t.Fatalf("script failed: %v", s.vm)
			}
			objects := s.drawingObjects()
			s.from = -1
			if len(objects.lines) != 1 {
				t.Fatal("developing line was not drawn")
			}
			r := a.chartEl.Bounds()
			x, y := r.X+a.plotW/2, r.Y+a.plotH/2
			before := a.view.offset
			tt.Drag(ui.Point{X: x, Y: y}, ui.Point{X: x + 80, Y: y})
			tt.Frame()
			if a.view.offset == before {
				t.Fatal("chart did not pan")
			}
			if s.drawingObjects() != objects || s.from != -1 {
				t.Fatal("panning invalidated the script drawings")
			}
			last := len(a.bars) - 1
			a.bars[last].C += 10
			a.cell.repaintData()
			tt.Frame()
			if got := s.drawingObjects().lines[0].Y2; got != a.bars[last].C {
				t.Fatalf("developing line stayed at %g", got)
			}
			// Prepending older history must rebuild the structure at its new origin.
			a.bars = all
			a.cell.repaintData()
			tt.Frame()
			env, _ := a.pineEnv()
			k, _ := kindOf(a.indicators[0].Kind)
			want := k.script.Run(nil, a.bars, nil, 0, env)
			if s.vm.Err != nil || want.Err != nil {
				t.Fatalf("history failed: %v / %v", s.vm.Err, want.Err)
			}
			for j := range want.Plots {
				same(t, "history", s.out[j], want.Plots[j], 0)
			}
			if s.vm.Bars() != 5000 || s.from != 0 {
				t.Fatal("older history did not rebuild the indicator")
			}
		})
	}
}

// Frame includes indicator updates, chart layout and scene recording. GPU
// presentation and image readback are outside this deterministic benchmark.
func BenchmarkExternalPineChart(b *testing.B) {
	path := os.Getenv("OPENBAR_PINE_BENCH_FILE")
	if path == "" {
		b.Skip("set OPENBAR_PINE_BENCH_FILE to a Pine script")
	}
	src, err := os.ReadFile(path)
	if err != nil {
		b.Fatal(err)
	}
	for _, n := range []int{10000, 30000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			a := pineChartFixture(b, string(src), n)
			tt := newTester(a, false)
			defer tt.Close()
			tt.SetScale(2)
			tt.Frame()
			r := a.chartEl.Bounds()
			tt.MoveTo(ui.Point{X: r.X + a.plotW/2, Y: r.Y + a.plotH/2})
			tt.Frame()
			s := a.seriesFor(&a.indicators[0])
			if s.vm == nil || s.vm.Err != nil || a.plotW <= 0 {
				b.Fatal("chart failed to initialize")
			}
			start := a.view.offset
			i := 0
			for b.Loop() {
				a.bars[n-1].C += .01
				a.view.offset = start - float32(i%24)
				a.cell.repaintData()
				tt.Frame()
				i++
				if s.last.C != a.bars[n-1].C || s.vm.Err != nil {
					b.Fatal("frame skipped its indicator update")
				}
			}
		})
	}
}
