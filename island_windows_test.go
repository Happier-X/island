package main

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestIslandLeavesWindowCornersTransparent(t *testing.T) {
	tester := ui.NewTester(func() {
		islandView(nil, nil, nil, nil, func(bool) {})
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

func TestIslandAutoCollapseCancelsWhenPointerReturns(t *testing.T) {
	expanded := false
	var collapse func()
	tester := ui.NewTester(func() {
		collapse = islandView(nil, nil, nil, nil, func(open bool) { expanded = open })
	}, 374, 328)
	if err := tester.Click("展开浮岛"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("开始"); err != nil {
		t.Fatal(err)
	}
	tester.MoveTo(ui.Point{X: -10, Y: -10})
	tester.Advance(collapseDelay / 2)
	if !expanded {
		t.Fatal("island collapsed before the pointer-left delay")
	}
	tester.MoveTo(ui.Point{X: 100, Y: 70})
	tester.Advance(collapseDelay)
	if !expanded {
		t.Fatal("returning pointer did not cancel the scheduled collapse")
	}
	tester.MoveTo(ui.Point{X: -10, Y: -10})
	tester.Advance(collapseDelay + time.Millisecond)
	if expanded || !slices.Contains(tester.Texts(), "专注中") {
		t.Fatalf("auto-collapse should leave the focus timer running: expanded=%v, texts=%v", expanded, tester.Texts())
	}
	if err := tester.Click("展开浮岛"); err != nil {
		t.Fatal(err)
	}
	collapse()
	tester.Frame()
	if expanded {
		t.Fatal("immediate collapse should close the expanded panel")
	}
}
