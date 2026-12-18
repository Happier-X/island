package main

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"testing"
)

func TestMarkupExportAndRebuild(t *testing.T) {
	source := image.NewRGBA(image.Rect(0, 0, 24, 16))
	red := color.RGBA{R: 255, A: 255}
	doc := newMarkupDocument(source)
	doc.add(markup{tool: penTool, points: []image.Point{{X: 4, Y: 4}}, ink: red, width: 4})
	doc.add(markup{tool: cropTool, points: []image.Point{{X: 2, Y: 2}, {X: 12, Y: 10}}})
	doc.add(markup{tool: rotateTool})

	data, err := doc.png()
	if err != nil {
		t.Fatal(err)
	}
	exported, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if exported.Bounds().Size() != image.Pt(8, 10) || color.RGBAModel.Convert(exported.At(5, 2)) != red {
		t.Fatalf("unexpected edited PNG: %v, pixel %v", exported.Bounds(), exported.At(5, 2))
	}

	doc.applied = 0
	doc.rebuild()
	if doc.pixels.Bounds() != source.Bounds() || doc.pixels.RGBAAt(4, 4) != (color.RGBA{}) {
		t.Fatal("undo failed to restore the original pixels")
	}
	doc.applied = len(doc.edits)
	doc.rebuild()
	if doc.pixels.RGBAAt(5, 2) != red {
		t.Fatal("redo failed to restore the marked pixel")
	}
}

func TestMarkupEllipseOutline(t *testing.T) {
	source := image.NewRGBA(image.Rect(0, 0, 64, 48))
	ink := color.RGBA{R: 255, G: 59, B: 80, A: 255}
	doc := newMarkupDocument(source)
	doc.add(markup{tool: ellipseTool, points: []image.Point{{X: 4, Y: 4}, {X: 60, Y: 44}}, ink: ink, width: 3})

	if got := doc.pixels.RGBAAt(32, 4); got != ink {
		t.Fatalf("ellipse outline missing at top: %v", got)
	}
	if got := doc.pixels.RGBAAt(32, 24); got != (color.RGBA{}) {
		t.Fatalf("ellipse center should stay unfilled: %v", got)
	}
	if got := doc.pixels.RGBAAt(5, 5); got != (color.RGBA{}) {
		t.Fatalf("ellipse corner should stay untouched: %v", got)
	}
}

func TestMarkupHighlighterBlends(t *testing.T) {
	base := color.RGBA{R: 20, G: 60, B: 200, A: 255}
	source := image.NewRGBA(image.Rect(0, 0, 64, 40))
	draw.Draw(source, source.Bounds(), image.NewUniform(base), image.Point{}, draw.Src)
	ink := color.RGBA{R: 255, G: 211, B: 55, A: 255}
	doc := newMarkupDocument(source)
	doc.add(markup{
		tool: highlighterTool, points: []image.Point{{X: 4, Y: 20}, {X: 32, Y: 20}, {X: 60, Y: 20}},
		ink: ink, width: 24,
	})

	blended := doc.pixels.RGBAAt(15, 20)
	if blended == base || blended == ink || blended.A != 255 {
		t.Fatalf("highlighter should blend translucently: %v", blended)
	}
	if blended.R <= base.R || blended.B >= base.B {
		t.Fatalf("highlighter should mix both colors: base %v, blended %v", base, blended)
	}
	if joint := doc.pixels.RGBAAt(32, 20); joint != blended {
		t.Fatalf("stroke joint should not double blend: %v vs %v", joint, blended)
	}
	if outside := doc.pixels.RGBAAt(32, 2); outside != base {
		t.Fatalf("pixels outside the highlighter should stay untouched: %v", outside)
	}
}

func TestMarkupTextRendering(t *testing.T) {
	source := image.NewRGBA(image.Rect(0, 0, 240, 100))
	doc := newMarkupDocument(source)
	ink := color.RGBA{R: 255, A: 255}
	doc.add(markup{
		tool: textTool, points: []image.Point{{X: 4, Y: 4}},
		text: "浮岛\nIsland", fontSize: 28, ink: ink,
	})

	firstLine, secondLine := 0, 0
	for y := 0; y < doc.pixels.Bounds().Dy(); y++ {
		for x := 0; x < doc.pixels.Bounds().Dx(); x++ {
			if doc.pixels.RGBAAt(x, y).A != 0 {
				if y < 42 {
					firstLine++
				} else {
					secondLine++
				}
			}
		}
	}
	if firstLine < 40 || secondLine < 40 {
		t.Fatalf("text was not rasterized on both lines: first=%d second=%d", firstLine, secondLine)
	}
}

func TestMarkupRemoveLast(t *testing.T) {
	source := image.NewRGBA(image.Rect(0, 0, 20, 20))
	red := color.RGBA{R: 255, A: 255}
	green := color.RGBA{G: 255, A: 255}
	doc := newMarkupDocument(source)
	doc.add(markup{tool: penTool, points: []image.Point{{X: 2, Y: 2}}, ink: red, width: 2})
	doc.add(markup{tool: penTool, points: []image.Point{{X: 10, Y: 10}}, ink: green, width: 2})

	if !doc.removeLast() || doc.applied != 1 || len(doc.edits) != 1 {
		t.Fatalf("removeLast should drop the last annotation: applied=%d edits=%d", doc.applied, len(doc.edits))
	}
	if doc.pixels.RGBAAt(2, 2) != red || doc.pixels.RGBAAt(10, 10) != (color.RGBA{}) {
		t.Fatal("removeLast did not rebuild the remaining annotations")
	}

	doc.add(markup{tool: penTool, points: []image.Point{{X: 5, Y: 5}}, ink: green, width: 2})
	doc.applied = 1
	doc.rebuild()
	if !doc.removeLast() || doc.applied != 0 || len(doc.edits) != 0 {
		t.Fatalf("removeLast should discard redo edits too: applied=%d edits=%d", doc.applied, len(doc.edits))
	}
	if doc.pixels.RGBAAt(2, 2) != (color.RGBA{}) {
		t.Fatal("removeLast should restore the original pixels")
	}
	if doc.removeLast() {
		t.Fatal("removeLast should report false when nothing is applied")
	}
}
