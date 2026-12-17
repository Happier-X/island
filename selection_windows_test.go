package main

import (
	"image"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSelectionPixels(t *testing.T) {
	area := ui.Rect{W: 1280, H: 720}
	pixels := image.Rect(0, 0, 1920, 1080)
	start, end := ui.Point{X: 901, Y: 801}, ui.Point{X: 101, Y: 101}
	want := image.Rect(151, 151, 1352, 1080)
	if crop := selectionPixels(start, end, area, pixels); crop != want {
		t.Fatalf("reverse drag on a 150%% display = %v; want %v", crop, want)
	}
	if crop := selectionPixels(start, start, area, pixels); !crop.Empty() {
		t.Fatalf("click without a drag created a crop: %v", crop)
	}
}
