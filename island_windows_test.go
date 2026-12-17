package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestIslandLeavesWindowCornersTransparent(t *testing.T) {
	tester := ui.NewTester(func() {
		islandView(nil, nil, nil, func(bool) {})
	}, 224, 38)
	tester.Advance(200 * time.Millisecond)
	rendered := tester.Image()
	for _, point := range [][2]int{{0, 0}, {223, 0}, {0, 37}, {223, 37}} {
		if pixel := rendered.RGBAAt(point[0], point[1]); pixel.A != 0 {
			t.Errorf("corner %v is opaque: %v", point, pixel)
		}
	}
	if pixel := rendered.RGBAAt(112, 6); pixel.A != 255 || pixel.R > 24 || pixel.G > 24 || pixel.B > 24 {
		t.Errorf("center of capsule should be opaque and dark: %v", pixel)
	}
}
