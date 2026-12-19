package main

import (
	"fmt"
	"image"
	"math"
	"path/filepath"
	"testing"
)

const circleLabelScript = `//@version=6
indicator("Circle label sizes", overlay=true)
circleSize = input.string(size.tiny, "Circle size", options=[size.tiny, size.small, size.normal, size.huge])
transparency = input.int(0, "Transparency")
if barstate.islast
    dot = label.new(bar_index-20, close, "", style=label.style_circle, color=color.new(color.rgb(255,0,0), transparency), size=size.tiny)
    label.set_size(dot, circleSize)
    label.new(bar_index-10, close, "", style=label.style_square, color=color.rgb(0,0,255), size=size.tiny)
plotshape(barstate.islast ? close : na, style=shape.circle, location=location.absolute, color=color.rgb(0,255,0), size=size.tiny)
`

func markerPixelBounds(img *image.RGBA, x, y, scale float32, channel int) image.Rectangle {
	region := image.Rect(int((x-30)*scale), int((y-30)*scale), int((x+30)*scale), int((y+30)*scale)).Intersect(img.Bounds())
	var bounds image.Rectangle
	for py := region.Min.Y; py < region.Max.Y; py++ {
		for px := region.Min.X; px < region.Max.X; px++ {
			c := img.RGBAAt(px, py)
			rgb := [3]uint8{c.R, c.G, c.B}
			if rgb[channel] > 60 && rgb[(channel+1)%3] < 30 && rgb[(channel+2)%3] < 30 {
				bounds = bounds.Union(image.Rect(px, py, px+1, py+1))
			}
		}
	}
	return bounds
}

func requireMarkerDiameter(t *testing.T, bounds image.Rectangle, x, y, scale, diameter float32) {
	t.Helper()
	if bounds.Empty() {
		t.Fatal("marker was not drawn")
	}
	width, height := float32(bounds.Dx())/scale, float32(bounds.Dy())/scale
	if math.Abs(float64(width-diameter)) > 1 || math.Abs(float64(height-diameter)) > 1 {
		t.Fatalf("marker diameter = %gx%g DIPs, want %g at scale %g", width, height, diameter, scale)
	}
	cx, cy := float32(bounds.Min.X+bounds.Max.X)/2/scale, float32(bounds.Min.Y+bounds.Max.Y)/2/scale
	if math.Abs(float64(cx-x)) > 1 || math.Abs(float64(cy-y)) > 1 {
		t.Fatalf("marker center = (%g,%g), want (%g,%g)", cx, cy, x, y)
	}
}

func TestScriptCircleLabelSize(t *testing.T) {
	for _, tc := range []struct {
		scale, spacing, transparency float32
	}{{1, 6, 0}, {2, 6, 0}, {1, 12, 25}, {2, 12, 25}} {
		t.Run(fmt.Sprintf("%gx/%g/%g", tc.scale, tc.spacing, tc.transparency), func(t *testing.T) {
			a, dir := customApp(t)
			a.interval = "30m"
			a.bars = fakeBars(600, 1_800_000)
			a.view.spacing = tc.spacing
			write(t, filepath.Join(dir, "circles.pine"), circleLabelScript)
			files, _ := readScripts(dir, nil)
			a.takeScripts(files, false)
			ind := findInd(a, "pine:circles")
			if ind == nil {
				t.Fatal("circle indicator did not load")
			}
			ind.Params[1] = float64(tc.transparency)
			tt := newTester(a, true)
			defer tt.Close()
			tt.SetScale(tc.scale)
			for _, size := range []struct {
				input, diameter float32
			}{{0, 22}, {1, 24}, {2, 28}, {3, 44}, {0, 22}} {
				ind.Params[0] = float64(size.input)
				a.cell.repaintData()
				tt.Frame()
				s := a.seriesFor(ind)
				if s.vm == nil || s.vm.Err != nil {
					t.Fatalf("circle indicator failed: %+v", s.vm)
				}
				labels := s.vm.Labels()
				if len(labels) != 2 {
					t.Fatalf("circle labels = %+v", labels)
				}
				m, img := a.mapper(), tt.Image()
				for j, lb := range labels {
					x, y := win(a, m.v.x(lb.X, m.w, len(m.bars)), m.y(lb.Y))
					channel, diameter := 0, size.diameter
					if j == 1 {
						channel, diameter = 2, 6
					}
					requireMarkerDiameter(t, markerPixelBounds(img, x, y, tc.scale, channel), x, y, tc.scale, diameter)
				}
				x, y := win(a, m.v.x(len(m.bars)-1, m.w, len(m.bars)), m.y(m.bars[len(m.bars)-1].C))
				requireMarkerDiameter(t, markerPixelBounds(img, x, y, tc.scale, 1), x, y, tc.scale, 6)
				if size.input == 0 {
					shot(t, tt, fmt.Sprintf("circle-label-%gx-%g", tc.scale, tc.spacing))
				}
			}
		})
	}
}
