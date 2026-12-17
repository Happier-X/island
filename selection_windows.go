package main

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"math"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type screenshotPicker struct {
	window     *mygo.Window
	longWindow *mygo.Window
	stopGIF    func()
	gifStatus  func(bool)
}

type captureMode uint8

const (
	stillCapture captureMode = iota
	longCapture
	gifCapture
)

func (picker *screenshotPicker) open(island *mygo.Window) error {
	if picker.stopGIF != nil {
		picker.stopGIF()
		return nil
	}
	if picker.window != nil {
		picker.window.Focus()
		return nil
	}
	if picker.longWindow != nil {
		picker.longWindow.Focus()
		return nil
	}
	display := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint())
	bounds := display.Bounds
	if display.ID == 0 || bounds.Width <= 0 || bounds.Height <= 0 {
		return errors.New("找不到可截图的显示器")
	}

	restore := func() {}
	if island != nil && island.IsVisible() {
		island.Hide()
		flushDesktop.Call()
		restore = island.ShowInactive
	}
	snapshot, err := captureMonitor(uintptr(display.ID))
	if err != nil {
		restore()
		return err
	}
	bitmap := ui.NewBitmap(snapshot)
	mode := stillCapture
	finish := func(crop image.Rectangle, selected captureMode) {
		mode = selected
		picker.window.Close()
		switch mode {
		case longCapture:
			picker.openLongCapture(display, snapshot, crop, restore)
		case gifCapture:
			picker.recordGIF(island, display, crop, restore)
		default:
			showScreenshot(snapshot.SubImage(crop))
		}
	}
	picker.window = mygo.NewWindow(mygo.WindowOptions{
		Title: "浮岛截图", Position: &mygo.Point{X: bounds.X, Y: bounds.Y},
		Width: bounds.Width, Height: bounds.Height, Frameless: true, AlwaysOnTop: true,
		SkipTaskbar: true, DisableResize: true, DisableShadow: true,
		Content: ui.View(func() {
			picker.selectionView(snapshot.Bounds(), bitmap, finish)
		}),
	})
	picker.window.OnClosed(func() {
		picker.window = nil
		if mode == stillCapture {
			restore()
		}
	})
	picker.window.Focus()
	return nil
}

func showScreenshot(img image.Image) {
	var data bytes.Buffer
	err := png.Encode(&data, img)
	if err == nil {
		err = showCapture(data.Bytes(), "", false)
	}
	if err != nil {
		_, _ = mygo.Dialog.Message(mygo.MessageOptions{Title: "浮岛截图", Message: err.Error()})
	}
}

func (picker *screenshotPicker) selectionView(pixels image.Rectangle, bitmap *ui.Bitmap, finish func(image.Rectangle, captureMode)) {
	var start, end ui.Point
	dragging := false
	mode := ui.NewSignal(stillCapture)
	selectMode := func(next captureMode) func() {
		return func() {
			if mode.Peek() == next {
				mode.Set(stillCapture)
			} else {
				mode.Set(next)
			}
		}
	}

	ui.Shortcut(0, ui.KeyEscape, func() { picker.window.Close() })
	ui.Shortcut(0, ui.KeyEnter, func() { finish(pixels, stillCapture) })
	ui.Shortcut(0, ui.KeyL, selectMode(longCapture))
	ui.Shortcut(0, ui.KeyR, selectMode(gifCapture))
	canvas := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center),
		s.PaddingTop(20), s.Cursor(s.CursorCrosshair))
	canvas.Draw(func(p *ui.Painter, area ui.Rect) {
		p.Image(bitmap, area, ui.FillBox)
		p.Fill(area, s.RGBA(0, 0, 0, 0.45), 0)
		if !dragging {
			return
		}
		x, y := min(start.X, end.X), min(start.Y, end.Y)
		selected := ui.Rect{X: area.X + x, Y: area.Y + y, W: max(start.X, end.X) - x, H: max(start.Y, end.Y) - y}
		if selected.W < 1 || selected.H < 1 {
			return
		}
		p.Clip(selected, 0, func() { p.Image(bitmap, area, ui.FillBox) })
		p.Fill(ui.Rect{X: selected.X, Y: selected.Y, W: selected.W, H: 1}, accent, 0)
		p.Fill(ui.Rect{X: selected.X, Y: selected.Y + selected.H - 1, W: selected.W, H: 1}, accent, 0)
		p.Fill(ui.Rect{X: selected.X, Y: selected.Y, W: 1, H: selected.H}, accent, 0)
		p.Fill(ui.Rect{X: selected.X + selected.W - 1, Y: selected.Y, W: 1, H: selected.H}, accent, 0)
	}).OnPointer(func(event ui.PointerEvent) {
		area := canvas.Bounds()
		point := ui.Point{X: min(max(event.X, 0), area.W), Y: min(max(event.Y, 0), area.H)}
		switch event.Kind {
		case ui.PointerPress:
			if event.Button == 0 {
				start, end, dragging = point, point, true
			}
		case ui.PointerMove:
			if dragging {
				end = point
			}
		case ui.PointerRelease:
			if dragging && event.Button == 0 {
				dragging = false
				if crop := selectionPixels(start, point, area, pixels); !crop.Empty() {
					if mode.Peek() == longCapture && (crop.Dx() < 16 || crop.Dy() < 48) {
						canvas.Repaint()
						return
					}
					finish(crop, mode.Peek())
					return
				}
			}
		case ui.PointerCancel:
			dragging = false
		}
		canvas.Repaint()
	}).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Padding(6, 10), s.Radius(12), s.Background(shellColor)).Children(func() {
			ui.Text(func() string {
				switch mode.Get() {
				case longCapture:
					return "拖动框选可滚动的内容  ·  Esc 取消"
				case gifCapture:
					return "拖动框选录制区域  ·  Esc 取消"
				default:
					return "拖动框选  ·  Enter 截当前屏幕  ·  Esc 取消"
				}
			}).Style(s.TextColor(textColor))
			ui.Button(func() string {
				if mode.Get() == longCapture {
					return "切回普通截图"
				}
				return "长截图"
			}).Style(buttonBase).OnClick(selectMode(longCapture))
			ui.Button(func() string {
				if mode.Get() == gifCapture {
					return "取消录制模式"
				}
				return "录制 GIF"
			}).Style(buttonBase).OnClick(selectMode(gifCapture))
		})
	})
}

func selectionPixels(start, end ui.Point, area ui.Rect, pixels image.Rectangle) image.Rectangle {
	if area.W <= 0 || area.H <= 0 || start.X == end.X || start.Y == end.Y {
		return image.Rectangle{}
	}
	sx, sy := float64(pixels.Dx())/float64(area.W), float64(pixels.Dy())/float64(area.H)
	return image.Rect(
		int(math.Floor(float64(min(start.X, end.X))*sx)),
		int(math.Floor(float64(min(start.Y, end.Y))*sy)),
		int(math.Ceil(float64(max(start.X, end.X))*sx)),
		int(math.Ceil(float64(max(start.Y, end.Y))*sy)),
	).Add(pixels.Min).Intersect(pixels)
}
