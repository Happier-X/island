package main

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
)

type markupTool string

const (
	penTool    markupTool = "画笔"
	arrowTool  markupTool = "箭头"
	boxTool    markupTool = "矩形"
	mosaicTool markupTool = "马赛克"
	cropTool   markupTool = "裁剪"
	sampleTool markupTool = "取色"
	rotateTool markupTool = "旋转"
)

type markup struct {
	tool   markupTool
	points []image.Point
	ink    color.RGBA
	width  int
}

type markupDocument struct {
	original image.Image
	pixels   *image.RGBA
	edits    []markup
	applied  int
}

func newMarkupDocument(original image.Image) *markupDocument {
	doc := &markupDocument{original: original}
	doc.rebuild()
	return doc
}

func (doc *markupDocument) add(edit markup) {
	doc.edits = append(doc.edits[:doc.applied], edit)
	doc.applied++
	doc.pixels = edit.apply(doc.pixels)
}

func (doc *markupDocument) rebuild() {
	doc.pixels = copyPixels(doc.original, doc.original.Bounds())
	for _, edit := range doc.edits[:doc.applied] {
		doc.pixels = edit.apply(doc.pixels)
	}
}

func (doc *markupDocument) png() ([]byte, error) {
	var out bytes.Buffer
	err := png.Encode(&out, doc.pixels)
	return out.Bytes(), err
}

func copyPixels(src image.Image, area image.Rectangle) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, area.Dx(), area.Dy()))
	draw.Draw(dst, dst.Bounds(), src, area.Min, draw.Src)
	return dst
}

func (edit markup) apply(dst *image.RGBA) *image.RGBA {
	if edit.tool == rotateTool {
		original := dst.Bounds()
		rotated := image.NewRGBA(image.Rect(0, 0, original.Dy(), original.Dx()))
		for y := 0; y < original.Dy(); y++ {
			for x := 0; x < original.Dx(); x++ {
				rotated.SetRGBA(original.Dy()-1-y, x, dst.RGBAAt(x, y))
			}
		}
		return rotated
	}
	a, b := edit.points[0], edit.points[len(edit.points)-1]
	area := image.Rectangle{Min: a, Max: b}.Canon().Intersect(dst.Bounds())
	switch edit.tool {
	case cropTool:
		if !area.Empty() {
			return copyPixels(dst, area)
		}
	case mosaicTool:
		mosaicPixels(dst, area, max(8, edit.width*4))
	case penTool:
		drawStroke(dst, a, a, edit.width, edit.ink)
		for i := 1; i < len(edit.points); i++ {
			drawStroke(dst, edit.points[i-1], edit.points[i], edit.width, edit.ink)
		}
	case boxTool, arrowTool:
		for _, line := range edit.lines() {
			drawStroke(dst, line[0], line[1], edit.width, edit.ink)
		}
	}
	return dst
}

func (edit markup) lines() [][2]image.Point {
	a, b := edit.points[0], edit.points[len(edit.points)-1]
	if edit.tool == arrowTool {
		dx, dy := float64(b.X-a.X), float64(b.Y-a.Y)
		length := math.Hypot(dx, dy)
		if length == 0 {
			return nil
		}
		size := min(length*0.45, float64(max(12, edit.width*5)))
		x, y := dx/length*size, dy/length*size
		return [][2]image.Point{
			{a, b},
			{b, image.Pt(b.X-int(x+y*0.55), b.Y-int(y-x*0.55))},
			{b, image.Pt(b.X-int(x-y*0.55), b.Y-int(y+x*0.55))},
		}
	}
	return [][2]image.Point{{a, {X: b.X, Y: a.Y}}, {{X: b.X, Y: a.Y}, b},
		{b, {X: a.X, Y: b.Y}}, {{X: a.X, Y: b.Y}, a}}
}

func drawStroke(dst *image.RGBA, a, b image.Point, width int, ink color.RGBA) {
	dx, dy := b.X-a.X, b.Y-a.Y
	steps := max(1, int(math.Ceil(math.Hypot(float64(dx), float64(dy)))))
	radius := max(1, width/2)
	for i := 0; i <= steps; i++ {
		x, y := a.X+dx*i/steps, a.Y+dy*i/steps
		area := image.Rect(x-radius, y-radius, x+radius+1, y+radius+1).Intersect(dst.Bounds())
		for py := area.Min.Y; py < area.Max.Y; py++ {
			for px := area.Min.X; px < area.Max.X; px++ {
				if (px-x)*(px-x)+(py-y)*(py-y) <= radius*radius {
					dst.SetRGBA(px, py, ink)
				}
			}
		}
	}
}

func mosaicPixels(dst *image.RGBA, area image.Rectangle, step int) {
	for y := area.Min.Y; y < area.Max.Y; y += step {
		for x := area.Min.X; x < area.Max.X; x += step {
			tile := image.Rect(x, y, min(x+step, area.Max.X), min(y+step, area.Max.Y))
			var r, g, b, a int
			for py := tile.Min.Y; py < tile.Max.Y; py++ {
				for px := tile.Min.X; px < tile.Max.X; px++ {
					c := dst.RGBAAt(px, py)
					r, g, b, a = r+int(c.R), g+int(c.G), b+int(c.B), a+int(c.A)
				}
			}
			n := tile.Dx() * tile.Dy()
			c := color.RGBA{R: uint8(r / n), G: uint8(g / n), B: uint8(b / n), A: uint8(a / n)}
			draw.Draw(dst, tile, image.NewUniform(c), image.Point{}, draw.Src)
		}
	}
}
