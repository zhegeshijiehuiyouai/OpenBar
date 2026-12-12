package main

import (
	"image"
	"testing"

	"candle/lang"
)

func TestSettingsIconHexagonAndClick(t *testing.T) {
	for _, theme := range []struct {
		name string
		dark bool
	}{{"dark", true}, {"light", false}} {
		t.Run(theme.name, func(t *testing.T) {
			a := testApp()
			tt := newTester(a, theme.dark)
			r, ok := tt.Find(lang.T("图表设置"))
			if !ok {
				t.Fatal("settings button is missing")
			}
			shot(t, tt, "settings-icon-"+theme.name)
			shotOf(t, tt, "settings-icon-"+theme.name+"-button", image.Rect(int(r.X), int(r.Y), int(r.X+r.W), int(r.Y+r.H)))
			img := tt.Image()
			bg := img.RGBAAt(int(r.X)+2, int(r.Y)+2)
			ink := func(x, y int) bool {
				c := img.RGBAAt(x, y)
				diff := func(a, b uint8) int { return max(int(a)-int(b), int(b)-int(a)) }
				return diff(c.R, bg.R)+diff(c.G, bg.G)+diff(c.B, bg.B) > 90
			}
			// Probe the rendered 19px icon in its 16-unit viewBox.
			for _, p := range []struct {
				name string
				x, y float32
				ink  bool
			}{
				{"hexagon top", 8, 2, true},
				{"hexagon bottom", 8, 14, true},
				{"hexagon left vertex", 1, 8, true},
				{"hexagon right vertex", 15, 8, true},
				{"circle top", 8, 5.5, true},
				{"circle bottom", 8, 10.5, true},
				{"circle left", 5.5, 8, true},
				{"circle right", 10.5, 8, true},
				{"central hole", 8, 8, false},
				{"outside upper left", 2, 2, false},
				{"outside upper right", 14, 2, false},
				{"outside lower left", 2, 14, false},
				{"outside lower right", 14, 14, false},
			} {
				x := r.X + r.W/2 + (p.x-8)*19/16
				y := r.Y + r.H/2 + (p.y-8)*19/16
				got := ink(int(x), int(y))
				if p.ink {
					// Allow subpixel placement and antialiasing at the stroke.
					for yy := int(y - 0.5); yy <= int(y+0.5); yy++ {
						for xx := int(x - 0.5); xx <= int(x+0.5); xx++ {
							got = got || ink(xx, yy)
						}
					}
				}
				if got != p.ink {
					t.Errorf("%s: rendered ink = %v, want %v", p.name, got, p.ink)
				}
			}
			click(t, tt, lang.T("图表设置"))
			if !a.dialog || !a.editing || !tt.HasText(lang.T("恢复默认")) {
				t.Error("clicking the settings icon did not show the settings dialog")
			}
		})
	}
}
