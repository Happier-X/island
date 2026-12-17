package main

import (
	"fmt"
	"image"
	"image/color"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func capturePixel(point image.Point, area ui.Rect, pixels image.Rectangle) image.Point {
	if area.W <= 0 || area.H <= 0 || pixels.Empty() {
		return pixels.Min
	}
	x := int(float64(point.X) * float64(pixels.Dx()) / float64(area.W))
	y := int(float64(point.Y) * float64(pixels.Dy()) / float64(area.H))
	return pixels.Min.Add(image.Pt(clamp(x, 0, pixels.Dx()-1), clamp(y, 0, pixels.Dy()-1)))
}

func captureHex(c color.RGBA) string {
	return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B)
}

func magnifierPosition(point image.Point, width, height int, area ui.Rect) image.Point {
	const gap = 18
	x, y := point.X+gap, point.Y+gap
	if x+width > int(area.W) {
		x = point.X - width - gap
	}
	if y+height > int(area.H) {
		y = point.Y - height - gap
	}
	return image.Pt(clamp(x, 0, max(0, int(area.W)-width)), clamp(y, 0, max(0, int(area.H)-height)))
}

func captureMagnifier(snapshot *image.RGBA, cursor *ui.Signal[image.Point], canvas func() ui.Rect) {
	const side, cell = 9, 12
	const size = side * cell
	const width, height = 150, 144
	position := func() image.Point {
		return magnifierPosition(cursor.Get(), width, height, canvas())
	}
	point := func() image.Point { return capturePixel(cursor.Get(), canvas(), snapshot.Bounds()) }
	ui.Column().Style(s.Position(s.Absolute), s.Width(width), s.Height(height),
		s.Left(func() float32 { return float32(position().X) }),
		s.Top(func() float32 { return float32(position().Y) }),
		s.Align(s.Center), s.Padding(5), s.Gap(4), s.Background(shellColor),
		s.BorderColor(edgeColor), s.BorderWidth(1), s.Radius(8)).Children(func() {
		grid := ui.Box().Style(s.Width(size), s.Height(size))
		ui.Watch(cursor.Get, func(_, _ image.Point) { grid.Repaint() })
		grid.Draw(func(p *ui.Painter, r ui.Rect) {
			center := capturePixel(cursor.Peek(), canvas(), snapshot.Bounds())
			for y := 0; y < side; y++ {
				for x := 0; x < side; x++ {
					pixel := center.Add(image.Pt(x-side/2, y-side/2))
					c := snapshot.RGBAAt(pixel.X, pixel.Y)
					p.Fill(ui.Rect{X: r.X + float32(x*cell), Y: r.Y + float32(y*cell), W: cell, H: cell},
						s.RGBA(c.R, c.G, c.B, float32(c.A)/255), 0)
				}
			}
			x, y := r.X+float32(side/2*cell), r.Y+float32(side/2*cell)
			for _, color := range []s.Color{s.Hex("#000000"), s.Hex("#FFFFFF")} {
				p.Line(x, y, x+cell, y, 1, color)
				p.Line(x, y, x, y+cell, 1, color)
				p.Line(x+cell, y, x+cell, y+cell, 1, color)
				p.Line(x, y+cell, x+cell, y+cell, 1, color)
				x, y = x+1, y+1
			}
		})
		ui.Text(func() string {
			p := point()
			return fmt.Sprintf("%d, %d  %s", p.X, p.Y, captureHex(snapshot.RGBAAt(p.X, p.Y)))
		}).Style(s.TextColor(textColor), s.FontSize(12))
	})
}
