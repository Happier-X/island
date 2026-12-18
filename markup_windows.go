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
	penTool         markupTool = "画笔"
	highlighterTool markupTool = "荧光笔"
	arrowTool       markupTool = "箭头"
	boxTool         markupTool = "矩形"
	ellipseTool     markupTool = "椭圆"
	mosaicTool      markupTool = "马赛克"
	textTool        markupTool = "文字"
	cropTool        markupTool = "裁剪"
	sampleTool      markupTool = "取色"
	rotateTool      markupTool = "旋转"
)

type markup struct {
	tool     markupTool
	points   []image.Point
	ink      color.RGBA
	width    int
	text     string
	fontSize int
}

const defaultMarkupBrush = 4

func markupBrushWidth(tool markupTool, brush int) int {
	if tool == highlighterTool {
		return max(22, brush*4)
	}
	return brush
}

func markupTextSize(brush int) int {
	return max(20, 16+brush*2)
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

func (doc *markupDocument) removeLast() bool {
	if doc.applied == 0 {
		return false
	}
	doc.edits = doc.edits[:doc.applied-1]
	doc.applied--
	doc.rebuild()
	return true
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
	case highlighterTool:
		drawHighlighter(dst, edit.points, edit.width, edit.ink)
	case boxTool, arrowTool:
		for _, line := range edit.lines() {
			drawStroke(dst, line[0], line[1], edit.width, edit.ink)
		}
	case ellipseTool:
		points := edit.ellipsePoints()
		for i := 1; i < len(points); i++ {
			drawStroke(dst, points[i-1], points[i], edit.width, edit.ink)
		}
		if len(points) > 1 {
			drawStroke(dst, points[len(points)-1], points[0], edit.width, edit.ink)
		}
	case textTool:
		drawText(dst, a, edit.text, edit.fontSize, edit.ink)
	}
	return dst
}

func (edit markup) ellipsePoints() []image.Point {
	if len(edit.points) < 2 {
		return nil
	}
	a, b := edit.points[0], edit.points[len(edit.points)-1]
	area := image.Rectangle{Min: a, Max: b}.Canon()
	rx, ry := float64(area.Dx())/2, float64(area.Dy())/2
	if rx < 1 || ry < 1 {
		return nil
	}
	cx, cy := float64(area.Min.X)+rx, float64(area.Min.Y)+ry
	circumference := math.Pi * (3*(rx+ry) - math.Sqrt((3*rx+ry)*(rx+3*ry)))
	steps := clamp(int(math.Ceil(circumference*1.5)), 48, 4096)
	points := make([]image.Point, steps)
	for i := range points {
		angle := 2 * math.Pi * float64(i) / float64(steps)
		points[i] = image.Pt(
			int(math.Round(cx+rx*math.Cos(angle))),
			int(math.Round(cy+ry*math.Sin(angle))),
		)
	}
	return points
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

func drawHighlighter(dst *image.RGBA, points []image.Point, width int, ink color.RGBA) {
	if len(points) == 0 {
		return
	}
	radius := float64(max(2, width)) / 2
	minX, minY := points[0].X, points[0].Y
	maxX, maxY := minX, minY
	for _, point := range points[1:] {
		minX, maxX = min(minX, point.X), max(maxX, point.X)
		minY, maxY = min(minY, point.Y), max(maxY, point.Y)
	}
	reach := int(math.Ceil(radius + 1))
	area := image.Rect(minX-reach, minY-reach, maxX+reach+1, maxY+reach+1).Intersect(dst.Bounds())
	if area.Empty() {
		return
	}
	mask := make([]uint8, area.Dx()*area.Dy())
	for i, a := range points {
		b := a
		if i+1 < len(points) {
			b = points[i+1]
		}
		segment := image.Rect(min(a.X, b.X)-reach, min(a.Y, b.Y)-reach,
			max(a.X, b.X)+reach+1, max(a.Y, b.Y)+reach+1).Intersect(area)
		for y := segment.Min.Y; y < segment.Max.Y; y++ {
			for x := segment.Min.X; x < segment.Max.X; x++ {
				distance := pointSegmentDistance(float64(x)+0.5, float64(y)+0.5, a, b)
				if distance >= radius+0.5 {
					continue
				}
				coverage := min(1.0, radius+0.5-distance)
				index := (y-area.Min.Y)*area.Dx() + x - area.Min.X
				value := uint8(math.Round(coverage * 255))
				if value > mask[index] {
					mask[index] = value
				}
			}
		}
	}
	const highlightOpacity = 0.38
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			value := mask[(y-area.Min.Y)*area.Dx()+x-area.Min.X]
			if value == 0 {
				continue
			}
			alpha := float64(value) / 255 * highlightOpacity
			blendPixel(dst, x, y, color.RGBA{R: ink.R, G: ink.G, B: ink.B, A: 255}, alpha)
		}
	}
}

func pointSegmentDistance(x, y float64, a, b image.Point) float64 {
	ax, ay := float64(a.X)+0.5, float64(a.Y)+0.5
	bx, by := float64(b.X)+0.5, float64(b.Y)+0.5
	dx, dy := bx-ax, by-ay
	lengthSquared := dx*dx + dy*dy
	if lengthSquared == 0 {
		return math.Hypot(x-ax, y-ay)
	}
	t := ((x-ax)*dx + (y-ay)*dy) / lengthSquared
	t = min(1, max(0, t))
	return math.Hypot(x-(ax+t*dx), y-(ay+t*dy))
}

func drawText(dst *image.RGBA, point image.Point, text string, fontSize int, ink color.RGBA) {
	mask, err := renderTextMask(text, fontSize)
	if err != nil || mask == nil {
		return
	}
	for y := 0; y < mask.Bounds().Dy(); y++ {
		for x := 0; x < mask.Bounds().Dx(); x++ {
			alpha := mask.AlphaAt(x, y).A
			if alpha == 0 {
				continue
			}
			blendPixel(dst, point.X+x, point.Y+y, ink, float64(alpha)/255)
		}
	}
}

func blendPixel(dst *image.RGBA, x, y int, src color.RGBA, opacity float64) {
	if !image.Pt(x, y).In(dst.Bounds()) || opacity <= 0 {
		return
	}
	index := dst.PixOffset(x, y)
	opacity = min(1, opacity)
	sa := float64(src.A) / 255 * opacity
	if sa <= 0 {
		return
	}
	da := float64(dst.Pix[index+3])
	outAlpha := float64(src.A)*opacity + da*(1-sa)
	dst.Pix[index] = uint8(math.Round(float64(src.R)*sa + float64(dst.Pix[index])*(1-sa)))
	dst.Pix[index+1] = uint8(math.Round(float64(src.G)*sa + float64(dst.Pix[index+1])*(1-sa)))
	dst.Pix[index+2] = uint8(math.Round(float64(src.B)*sa + float64(dst.Pix[index+2])*(1-sa)))
	dst.Pix[index+3] = uint8(math.Round(outAlpha))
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
