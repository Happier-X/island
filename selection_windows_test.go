package main

import (
	"image"
	"image/color"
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

func TestSelectionToolbarAndShortcuts(t *testing.T) {
	picker := &screenshotPicker{}
	pixels := image.Rect(0, 0, 960, 540)
	var crop image.Rectangle
	var action captureAction
	done := 0
	tester := ui.NewTester(func() {
		picker.selectionView(image.NewRGBA(pixels), captureTargets{}, image.Point{}, func(r image.Rectangle, _ image.Image, a captureAction) {
			crop, action = r, a
			done++
		})
	}, 960, 540)
	tester.Drag(ui.Point{X: 200, Y: 120}, ui.Point{X: 420, Y: 260})
	if done != 0 {
		t.Fatal("releasing a drag completed the screenshot before an action was chosen")
	}
	tester.Drag(ui.Point{X: 300, Y: 200}, ui.Point{X: 350, Y: 220})
	tester.Drag(ui.Point{X: 470, Y: 280}, ui.Point{X: 510, Y: 310})
	if err := tester.Click("贴图"); err != nil {
		t.Fatal(err)
	}
	if want := image.Rect(250, 140, 510, 310); done != 1 || action != pinCapture || crop != want {
		t.Fatalf("pin action=%v, crop=%v, calls=%d; want %v", action, crop, done, want)
	}
	tester.Key(ui.Ctrl, ui.KeyC)
	if done != 2 || action != copyCapture {
		t.Fatalf("Ctrl+C action=%v, calls=%d", action, done)
	}
	tester.Key(ui.Ctrl|ui.Shift, ui.KeyS)
	if done != 3 || action != quickSaveCapture {
		t.Fatalf("Ctrl+Shift+S action=%v, calls=%d", action, done)
	}
}

func TestWindowSnapClickCopiesExactPixels(t *testing.T) {
	picker := &screenshotPicker{}
	pixels := image.Rect(0, 0, 1440, 900)
	front := image.Rect(151, 131, 779, 639)
	back := image.Rect(0, 0, 1140, 700)
	var crop image.Rectangle
	calls := 0
	tester := ui.NewTester(func() {
		picker.selectionView(image.NewRGBA(pixels), captureTargets{windows: []windowTarget{{rect: front}, {rect: back}}},
			image.Pt(300, 200), func(r image.Rectangle, _ image.Image, action captureAction) {
				if action != copyCapture {
					t.Fatalf("expected copy action, got %v", action)
				}
				crop, calls = r, calls+1
			})
	}, 960, 600)
	at := ui.Point{X: 300, Y: 200}
	tester.MoveTo(at)
	tester.ClickAt(at)
	if calls != 0 {
		t.Fatal("single click should lock the window without copying")
	}
	tester.ClickCount(at, 2)
	if calls != 1 || crop != front {
		t.Fatalf("double-click captured %v, calls=%d; want front window %v", crop, calls, front)
	}
}

func TestInlineMarkupCopiesEditedSelection(t *testing.T) {
	picker := &screenshotPicker{}
	snapshot := image.NewRGBA(image.Rect(0, 0, 1200, 900))
	const selectedColor = 0
	var copied image.Image
	tester := ui.NewTester(func() {
		picker.selectionView(snapshot, captureTargets{}, image.Point{}, func(_ image.Rectangle, img image.Image, action captureAction) {
			if action != copyCapture {
				t.Fatalf("expected copy, got %v", action)
			}
			copied = img
		})
	}, 800, 600)
	tester.Drag(ui.Point{X: 100, Y: 100}, ui.Point{X: 420, Y: 280})
	if err := tester.Click("标注"); err != nil {
		t.Fatal(err)
	}
	tester.Drag(ui.Point{X: 140, Y: 140}, ui.Point{X: 190, Y: 155})
	tester.Key(ui.Ctrl, ui.KeyZ)
	tester.Key(ui.Ctrl, ui.KeyC)
	if copied != nil {
		t.Fatal("undo should export the original selection")
	}
	tester.Key(ui.Ctrl, ui.KeyY)
	tester.Key(ui.Ctrl, ui.KeyC)
	if copied == nil || copied.Bounds().Size() != image.Pt(480, 270) {
		t.Fatalf("expected edited original-resolution selection, got %v", copied)
	}
	if got := color.RGBAModel.Convert(copied.At(60, 60)); got != markupColors[selectedColor].ink {
		t.Fatalf("expected the stroke at its scaled origin, got %v", got)
	}
}

func TestMagnifierTracksPhysicalPixels(t *testing.T) {
	picker := &screenshotPicker{}
	snapshot := image.NewRGBA(image.Rect(0, 0, 1200, 900))
	snapshot.SetRGBA(300, 150, color.RGBA{R: 17, G: 34, B: 51, A: 255})
	tester := ui.NewTester(func() {
		picker.selectionView(snapshot, captureTargets{}, image.Point{}, func(image.Rectangle, image.Image, captureAction) {})
	}, 800, 600)
	tester.MoveTo(ui.Point{X: 200, Y: 100})
	found := false
	for _, text := range tester.Texts() {
		found = found || text == "300, 150  #112233"
	}
	if !found {
		t.Fatalf("expected pixel and color at 150%% scale, got %v", tester.Texts())
	}
	tester.Key(0, ui.KeyM)
	for _, text := range tester.Texts() {
		if text == "300, 150  #112233" {
			t.Fatal("M should hide the magnifier")
		}
	}
}
