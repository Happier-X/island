package main

import (
	"testing"

	"github.com/egoist/mygo"
)

func TestPinZoomKeepsCursorAnchor(t *testing.T) {
	work := mygo.Rectangle{X: -1920, Y: 0, Width: 1920, Height: 1040}
	bounds := mygo.Rectangle{X: -1200, Y: 180, Width: 400, Height: 200}
	point := mygo.Point{X: -1100, Y: 230}
	want := mygo.Rectangle{X: -1300, Y: 130, Width: 800, Height: 400}
	if got := scalePinBounds(bounds, work, point, 2); got != want {
		t.Fatalf("zoomed pin = %v, want %v", got, want)
	}
}

func TestPinZoomFitsWorkArea(t *testing.T) {
	work := mygo.Rectangle{X: -800, Y: 0, Width: 800, Height: 600}
	bounds := mygo.Rectangle{X: -400, Y: 280, Width: 300, Height: 150}
	point := mygo.Point{X: -250, Y: 350}
	got := scalePinBounds(bounds, work, point, 10)
	if got.Width != 800 || got.Height != 400 || got.X != -800 || got.Y < 0 || got.Y+got.Height > 600 {
		t.Fatalf("pin escaped its work area or lost its aspect ratio: %v", got)
	}
}
