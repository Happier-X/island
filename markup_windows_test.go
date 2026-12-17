package main

import (
	"bytes"
	"image"
	"image/color"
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
