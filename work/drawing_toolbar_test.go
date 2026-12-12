package main

import (
	"path/filepath"
	"reflect"
	"testing"

	"candle/lang"

	"github.com/egoist/mygo/ui"
)

func dragDrawingToolbar(t *testing.T, tt *ui.Tester, dx, dy float32) ui.Rect {
	t.Helper()
	grip, ok := tt.Find(lang.T("按住拖动工具栏"))
	if !ok {
		t.Fatal("drawing toolbar has no dedicated drag grip")
	}
	x, y := center(grip)
	tt.MoveTo(testPoint(x, y))
	tt.Frame()
	tt.Press(testPoint(x, y), 0)
	tt.Frame()
	for step := float32(1); step <= 8; step++ {
		tt.MoveTo(testPoint(x+dx*step/8, y+dy*step/8))
		tt.Frame()
	}
	tt.Release(testPoint(x+dx, y+dy))
	tt.Frame()
	tt.Frame()
	moved, ok := tt.Find(lang.T("按住拖动工具栏"))
	if !ok {
		t.Fatal("dragging hid the drawing toolbar")
	}
	return moved
}

func TestDrawingToolbarDraggable(t *testing.T) {
	a, tt := drawingWidthApp(t, true, "zh-CN")
	before, ok := tt.Find(lang.T("线宽"))
	if !ok {
		t.Fatal("drawing toolbar is missing")
	}
	want := cloneDrawings(drawings(a))
	dragDrawingToolbar(t, tt, -100, 140)
	after, ok := tt.Find(lang.T("线宽"))
	if !ok || abs32(after.X-before.X+100) > 2 || abs32(after.Y-before.Y-140) > 2 {
		t.Fatalf("toolbar did not follow the grip: before=%+v after=%+v", before, after)
	}
	if got := drawings(a); !reflect.DeepEqual(got, want) {
		t.Fatalf("dragging the toolbar moved its drawing: %+v", got)
	}
	shot(t, tt, "drawing-toolbar-dragged")
}

func TestDrawingToolbarPlacementSettings(t *testing.T) {
	legacy := parseSettings([]byte("{}"))
	if legacy.DrawBarX != 0.5 || legacy.DrawBarY != 0 {
		t.Fatalf("legacy toolbar position = (%g, %g), want (0.5, 0)", legacy.DrawBarX, legacy.DrawBarY)
	}
	outside := parseSettings([]byte(`{"DrawBarX":-1,"DrawBarY":2}`))
	if outside.DrawBarX != 0 || outside.DrawBarY != 1 {
		t.Fatalf("out-of-range toolbar position was not normalized: (%g, %g)", outside.DrawBarX, outside.DrawBarY)
	}
}

func TestDrawingToolbarSharedPosition(t *testing.T) {
	a := layoutApp("2h")
	a.file = filepath.Join(t.TempDir(), "settings.json")
	a.set.FavBar = false
	a.set.Drawings = map[string][]drawing{
		a.symbol: {{ID: 1, Kind: "trend", Width: 2, Pts: []point{
			{T: a.bars[300].T, P: a.bars[300].C},
			{T: a.bars[400].T, P: a.bars[400].C},
		}}},
	}
	a.cells[0].sel, a.cells[1].sel = 1, 1
	tt := newTester(a, true)
	t.Cleanup(tt.Close)
	grips := func() []ui.Rect {
		var bounds []ui.Rect
		for _, n := range tt.AccessAll() {
			if n.Name == lang.T("按住拖动工具栏") && !n.Offscreen {
				bounds = append(bounds, n.Bounds)
			}
		}
		if len(bounds) != 2 {
			t.Fatalf("want two toolbar grips, got %v", bounds)
		}
		return bounds
	}
	before := grips()
	dragDrawingToolbar(t, tt, -50, 60)
	firstY := a.set.DrawBarY
	after := grips()
	if abs32(after[1].Y-before[1].Y-60) > 2 {
		t.Fatalf("second toolbar did not follow shared position: before=%+v after=%+v", before, after)
	}
	x, y := center(after[1])
	tt.MoveTo(testPoint(x, y))
	tt.Frame()
	tt.Press(testPoint(x, y), 0)
	tt.Frame()
	tt.MoveTo(testPoint(x, y+2))
	tt.Frame()
	tt.Release(testPoint(x, y+2))
	tt.Frame()
	tt.Frame()
	if a.set.DrawBarY <= firstY || loadSettings(a.file).DrawBarY != a.set.DrawBarY {
		t.Fatal("dragging the second toolbar lost the shared saved position")
	}
}

func TestDrawingToolbarRemembersPosition(t *testing.T) {
	a, tt := drawingWidthApp(t, true, "zh-CN")
	a.file = filepath.Join(t.TempDir(), "settings.json")
	id := a.sel
	moved := dragDrawingToolbar(t, tt, -90, 160)
	checkPosition := func(tt *ui.Tester) {
		t.Helper()
		got, ok := tt.Find(lang.T("按住拖动工具栏"))
		if !ok || abs32(got.X-moved.X) > 2 || abs32(got.Y-moved.Y) > 2 {
			t.Fatalf("toolbar position reset: got %+v want %+v", got, moved)
		}
	}
	press(tt, 0, ui.KeyEscape)
	clickPlot(tt, a, 450, 250)
	if a.sel != id {
		t.Fatalf("did not reselect drawing %d, selected %d", id, a.sel)
	}
	checkPosition(tt)
	click(t, tt, lang.T("锁定画线"))
	checkPosition(tt)
	click(t, tt, lang.T("解锁画线"))
	checkPosition(tt)
	loaded := loadSettings(a.file)
	if loaded.DrawBarX != a.set.DrawBarX || loaded.DrawBarY != a.set.DrawBarY || loaded.DrawBarY <= 0 {
		t.Fatalf("toolbar position was not saved: (%g, %g), want (%g, %g)", loaded.DrawBarX, loaded.DrawBarY, a.set.DrawBarX, a.set.DrawBarY)
	}
	restarted := testAppFrom(loaded)
	restarted.sel = id
	restartUI := newTester(restarted, true)
	t.Cleanup(restartUI.Close)
	checkPosition(restartUI)
}

func TestDrawingToolbarControlsAfterDrag(t *testing.T) {
	a, tt := pathEndpointApp(t, true)
	dragDrawingToolbar(t, tt, -70, 180)
	grip, _ := tt.Find(lang.T("按住拖动工具栏"))
	drawingWidthChoose(t, a, tt, 4)
	openDrawingColors(t, tt, lang.T("画线颜色"))
	click(t, tt, "#2962FF")
	choosePathEndpoint(t, tt, "起点", true)
	if a.selected().Width != 4 || a.selected().Color != hx("#2962FF") || !a.selected().StartHead.on(false) {
		t.Fatalf("toolbar controls stopped applying after dragging: %+v", a.selected())
	}
	got, _ := tt.Find(lang.T("按住拖动工具栏"))
	if abs32(got.X-grip.X) > 2 || abs32(got.Y-grip.Y) > 2 {
		t.Fatalf("using toolbar controls moved the toolbar: before=%+v after=%+v", grip, got)
	}
	click(t, tt, lang.T("删除画线"))
	if len(drawings(a)) != 0 {
		t.Fatal("delete button stopped working after dragging")
	}
}

func TestDrawingToolbarAccessibleAfterResize(t *testing.T) {
	for _, kind := range []string{"path", "hline", "long", "text"} {
		t.Run(kind, func(t *testing.T) {
			a, tt := pathEndpointApp(t, true)
			d := a.selected()
			a.sel = 0
			a.publishUI()
			tt.Frame()
			d.Kind = kind
			if kind == "long" {
				d.Pts = append(d.Pts, d.Pts[2])
			}
			a.sel = d.ID
			a.publishUI()
			tt.Frame()
			tt.Frame()
			dragDrawingToolbar(t, tt, 3000, 3000)
			for _, size := range []ui.Size{{Width: 860, Height: 560}, {Width: 700, Height: 460}, {Width: 1320, Height: 820}} {
				tt.Resize(size.Width, size.Height)
				tt.Frame()
				tt.Frame()
				plot := a.cell.chartEl.Bounds()
				for _, label := range []string{"按住拖动工具栏", "画线设置", "复制画线", "锁定画线", "删除画线"} {
					r, ok := tt.Find(lang.T(label))
					if !ok || r.X < plot.X-1 || r.Y < plot.Y-1 || r.X+r.W > plot.X+plot.W-axisW+1 || r.Y+r.H > plot.Y+plot.H-timeH+1 {
						t.Fatalf("%s is inaccessible at %gx%g: control=%+v chart=%+v", label, size.Width, size.Height, r, plot)
					}
				}
				drawingWidth := kind != "long" && kind != "text"
				if drawingWidth {
					drawingWidthChoose(t, a, tt, 3)
				}
				click(t, tt, lang.T("画线设置"))
				if !a.drawDialog {
					t.Fatal("settings button is not clickable after resizing")
				}
				click(t, tt, lang.T("取消"))
			}
		})
	}
}
