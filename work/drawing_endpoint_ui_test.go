package main

import (
	"fmt"
	"image/color"
	"path/filepath"
	"testing"

	"candle/lang"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestDrawingEndpointGlyph(t *testing.T) {
	for _, scale := range []float32{1, 2} {
		for _, start := range []bool{false, true} {
			for _, arrow := range []bool{false, true} {
				t.Run(fmt.Sprintf("scale%g/start%t/arrow%t", scale, start, arrow), func(t *testing.T) {
					_ = testApp()
					tt := ui.NewTester(func() {
						ui.Box().Style(s.Width(28), s.Height(16)).Draw(func(p *ui.Painter, r ui.Rect) {
							p.Fill(r, s.Hex("#000000"), 0)
							drawingEndpointGlyph(p, r, s.Hex("#FFFFFF"), arrow, start)
						})
					}, 28, 16)
					t.Cleanup(tt.Close)
					tt.SetScale(scale)
					tt.Frame()
					x := float32(19)
					if start {
						x = 6
					}
					for _, y := range []float32{4, 10} {
						r := ui.Rect{X: x * scale, Y: y * scale, W: 2 * scale, H: 2 * scale}
						n := countPixels(tt.Image(), r, func(c color.RGBA) bool { return c.R > 80 && c.G > 80 && c.B > 80 })
						if (n > 0) != arrow {
							t.Fatalf("glyph wing at y=%g: %d pixels, want arrow %t", y, n, arrow)
						}
					}
				})
			}
		}
	}
}

func pathEndpointApp(t *testing.T, dark bool) (*application, *ui.Tester) {
	t.Helper()
	a := testApp()
	a.file = filepath.Join(t.TempDir(), "settings.json")
	tt := newTester(a, dark)
	t.Cleanup(tt.Close)
	m := a.mapper()
	a.set.Drawings = map[string][]drawing{a.symbol: {{
		ID: 1, Kind: "path", Width: 2, Color: hx("#F23645"),
		Pts: []point{m.snap(200, 300, false), m.snap(400, 200, false), m.snap(620, 320, false)},
	}}}
	a.sel, a.nextID = 1, 1
	a.publishUI()
	a.cell.repaintData()
	tt.Frame()
	tt.Frame()
	return a, tt
}

func choosePathEndpoint(t *testing.T, tt *ui.Tester, name string, arrow bool) {
	t.Helper()
	click(t, tt, lang.T(name))
	label := "普通|端点"
	if arrow {
		label = "箭头"
	}
	click(t, tt, lang.T(label))
}

func TestPathEndpointControls(t *testing.T) {
	for _, locale := range []string{"zh-CN", "en"} {
		for _, dark := range []bool{false, true} {
			name := locale + map[bool]string{false: "-light", true: "-dark"}[dark]
			t.Run(name, func(t *testing.T) {
				lang.Set(locale)
				t.Cleanup(func() { lang.Set("") })
				a, tt := pathEndpointApp(t, dark)
				for _, want := range [][2]bool{{true, true}, {true, false}, {false, false}, {false, true}} {
					choosePathEndpoint(t, tt, "起点", want[0])
					choosePathEndpoint(t, tt, "终点", want[1])
					d := a.selected()
					if d.StartHead.on(false) != want[0] || d.EndHead.on(true) != want[1] {
						t.Fatalf("endpoint selection did not apply: %+v, want %v", d, want)
					}
					kept := loadSettings(a.file).Drawings[a.symbol][0]
					if kept.StartHead.on(false) != want[0] || kept.EndHead.on(true) != want[1] {
						t.Fatalf("saved endpoints %+v, want %v", kept, want)
					}
				}
				click(t, tt, lang.T("起点"))
				shot(t, tt, "path-endpoint-menu-"+name)
				if locale == "en" {
					for _, text := range tt.Texts() {
						if han(text) {
							t.Errorf("Chinese in English endpoint menu: %q", text)
						}
					}
				}
				press(tt, 0, ui.KeyEscape)
				choosePathEndpoint(t, tt, "起点", true)
				click(t, tt, lang.T("撤销画线"))
				if a.selected().StartHead.on(false) {
					t.Fatal("undo did not restore normal start")
				}
				click(t, tt, lang.T("重做画线"))
				choosePathEndpoint(t, tt, "终点", false)
				if !a.selected().StartHead.on(false) || a.selected().EndHead.on(true) {
					t.Fatal("edit after redo used a stale drawing")
				}
				click(t, tt, lang.T("画线设置"))
				choosePathEndpoint(t, tt, "起点", false)
				choosePathEndpoint(t, tt, "终点", true)
				shot(t, tt, "path-endpoint-dialog-"+name)
				click(t, tt, lang.T("取消"))
				if !a.selected().StartHead.on(false) || a.selected().EndHead.on(true) {
					t.Fatal("cancel kept endpoint preview")
				}
				click(t, tt, lang.T("画线设置"))
				choosePathEndpoint(t, tt, "起点", false)
				choosePathEndpoint(t, tt, "终点", true)
				click(t, tt, lang.T("存为默认"))
				click(t, tt, lang.T("确认"))
				if a.selected().StartHead.on(false) || !a.selected().EndHead.on(true) {
					t.Fatal("confirm lost endpoint selection")
				}
				fresh := a.newDrawing("path", 2, 3)
				if fresh.StartHead.on(false) || !fresh.EndHead.on(true) {
					t.Fatal("saved default lost endpoints")
				}
				choosePathEndpoint(t, tt, "起点", true)
				choosePathEndpoint(t, tt, "终点", false)
				if !a.selected().StartHead.on(false) || a.selected().EndHead.on(true) {
					t.Fatal("toolbar retained endpoint state from before dialog confirmation")
				}
			})
		}
	}
}

func TestDrawingColorPen(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(map[bool]string{false: "light", true: "dark"}[dark], func(t *testing.T) {
			a, tt := pathEndpointApp(t, dark)
			r, ok := tt.Find(lang.T("画线颜色"))
			if !ok {
				t.Fatal("missing pen color trigger")
			}
			upper := ui.Rect{X: r.X, Y: r.Y, W: r.W, H: r.H - 7}
			stripe := ui.Rect{X: r.X, Y: r.Y + r.H - 7, W: r.W, H: 7}
			if inkIn(tt, upper, paletteFor(dark).text) < 8 {
				t.Fatal("no pen icon above color underline")
			}
			count := func(box ui.Rect, hex string) int {
				return countPixels(tt.Image(), box, func(p color.RGBA) bool { return near8(p, s.Hex(hex), 20) })
			}
			if count(upper, "#F23645") > 0 || count(stripe, "#F23645") < 40 {
				t.Fatal("color trigger must show a narrow underline below the pen")
			}
			openDrawingColors(t, tt, lang.T("画线颜色"))
			click(t, tt, "#2962FF")
			if count(stripe, "#2962FF") < 40 || a.selected().Color != hx("#2962FF") {
				t.Fatal("pen underline did not follow palette selection")
			}
			shot(t, tt, "drawing-color-pen-"+map[bool]string{false: "light", true: "dark"}[dark])
		})
	}
}
