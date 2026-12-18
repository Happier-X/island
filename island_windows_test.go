package main

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestIslandLeavesWindowCornersTransparent(t *testing.T) {
	tester := ui.NewTester(func() {
		islandView(nil, nil, nil, nil, islandHooks{})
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
	visible := true
	var island *islandController
	tester := ui.NewTester(func() {
		island = islandView(nil, nil, nil, nil, islandHooks{
			resize:   func(open bool) { expanded = open },
			setShown: func(shown bool) { visible = shown },
		})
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
	tester.Advance(idleHideDelay * 2)
	if !visible {
		t.Fatal("focus timer should keep the capsule visible")
	}
	if err := tester.Click("展开浮岛"); err != nil {
		t.Fatal(err)
	}
	island.Collapse()
	tester.Frame()
	if expanded {
		t.Fatal("immediate collapse should close the expanded panel")
	}
}

func TestIslandAutoHidesIdleCapsuleAndWakesOnHover(t *testing.T) {
	visible := true
	pointInZone := false
	var island *islandController
	tester := ui.NewTester(func() {
		island = islandView(nil, nil, nil, nil, islandHooks{
			setShown:  func(shown bool) { visible = shown },
			wakePoint: func() bool { return pointInZone },
		})
	}, 224, 38)
	tester.Advance(idleHideDelay + time.Millisecond)
	if visible {
		t.Fatal("idle capsule should auto-hide")
	}
	tester.Advance(wakePollInterval * 4)
	if visible {
		t.Fatal("capsule should stay hidden while the pointer is away")
	}
	pointInZone = true
	tester.Advance(wakePollInterval + time.Millisecond)
	if visible {
		t.Fatal("capsule should wait for the pointer to dwell in the wake zone")
	}
	tester.Advance(wakePollInterval + time.Millisecond)
	if !visible {
		t.Fatal("moving the pointer into the wake zone should show the capsule")
	}
	pointInZone = false
	island.Hide()
	if visible {
		t.Fatal("manual hide should hide the capsule")
	}
	tester.Advance(wakePollInterval * 4)
	if visible {
		t.Fatal("manually hidden capsule should not wake on hover")
	}
	island.Show()
	if !visible {
		t.Fatal("show should restore the capsule")
	}
}

func TestIslandWakeZoneCoversTopCenter(t *testing.T) {
	area := mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1040}
	bounds := mygo.Rectangle{X: 848, Y: 8, Width: 224, Height: 38}
	zone := islandWakeZone(bounds, area)
	for _, point := range []mygo.Point{{X: 960, Y: 0}, {X: 848, Y: 8}, {X: 1071, Y: 45}} {
		if !islandPointIn(point, zone) {
			t.Fatalf("point %v should be inside wake zone %+v", point, zone)
		}
	}
	if islandPointIn(mygo.Point{X: 100, Y: 0}, zone) {
		t.Fatalf("distant point should be outside wake zone %+v", zone)
	}
}
