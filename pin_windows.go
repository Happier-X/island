package main

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"log"
	"math"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type pinSnapshot struct {
	data    []byte
	text    string
	history bool
	bounds  mygo.Rectangle
	opacity float64
}

var (
	lastClosedPin    *pinSnapshot
	clickThroughPins = map[*mygo.Window]struct{}{}
)

func reopenLastPin() error {
	if lastClosedPin == nil {
		return errors.New("还没有关闭过贴图")
	}
	state := *lastClosedPin
	if err := showPin(state); err != nil {
		return err
	}
	lastClosedPin = nil
	return nil
}

func unlockPins() {
	for window := range clickThroughPins {
		window.SetIgnoreMouseEvents(false)
		delete(clickThroughPins, window)
	}
}

func showPin(state pinSnapshot) error {
	var bitmap *ui.Bitmap
	nativeSize := image.Pt(340, 200)
	if len(state.data) > 0 {
		info, err := png.DecodeConfig(bytes.NewReader(state.data))
		if err != nil {
			return err
		}
		bitmap, err = ui.DecodeBitmapScaled(state.data, 1600)
		if err != nil {
			return err
		}
		nativeSize = image.Pt(info.Width, info.Height)
	}
	cursor := mygo.Screen.CursorScreenPoint()
	work := mygo.Screen.DisplayNearestPoint(cursor).WorkArea
	initial := state.bounds
	if initial.Width > 0 && initial.Height > 0 {
		center := mygo.Point{X: initial.X + initial.Width/2, Y: initial.Y + initial.Height/2}
		work = mygo.Screen.DisplayNearestPoint(center).WorkArea
	} else {
		longest := float64(max(nativeSize.X, nativeSize.Y))
		scale := max(48/longest, min(1.0, 480/longest))
		initial = mygo.Rectangle{X: cursor.X + 12, Y: cursor.Y + 12,
			Width: max(1, int(float64(nativeSize.X)*scale)), Height: max(1, int(float64(nativeSize.Y)*scale))}
	}
	initial = fitPinBounds(initial, work)
	opacity := state.opacity
	if opacity == 0 {
		opacity = localSettings.PinOpacity
	}
	var window *mygo.Window
	window = mygo.NewWindow(mygo.WindowOptions{
		Title: "浮岛贴图", Position: &mygo.Point{X: initial.X, Y: initial.Y},
		Width: initial.Width, Height: initial.Height, Frameless: true, AlwaysOnTop: true,
		DisableResize: true, SkipTaskbar: true,
		Content: ui.View(func() {
			var dragCursor mygo.Point
			var dragBounds mygo.Rectangle
			dragging := false
			copyPin := func() {
				if bitmap == nil {
					mygo.Clipboard.WriteText(state.text)
					return
				}
				if err := mygo.Clipboard.WriteImage(state.data); err != nil {
					log.Print(err)
				}
			}
			ui.Shortcut(0, ui.KeyEscape, func() { window.Close() })
			ui.Shortcut(ui.Ctrl, ui.KeyC, copyPin)
			body := ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(shellColor), s.Cursor(s.CursorMove))
			body.OnPointer(func(event ui.PointerEvent) {
				switch event.Kind {
				case ui.PointerPress:
					if event.Button == 0 {
						if event.Clicks >= 2 {
							window.Close()
							return
						}
						dragCursor = mygo.Screen.CursorScreenPoint()
						dragBounds = window.Bounds()
						dragging = true
					}
				case ui.PointerMove:
					if dragging {
						point := mygo.Screen.CursorScreenPoint()
						window.SetPosition(dragBounds.X+point.X-dragCursor.X, dragBounds.Y+point.Y-dragCursor.Y)
					}
				case ui.PointerRelease, ui.PointerCancel:
					dragging = false
				}
			}).OnScroll(func(event ui.ScrollEvent) bool {
				if dragging || event.DY == 0 {
					return false
				}
				point := mygo.Screen.CursorScreenPoint()
				work := mygo.Screen.DisplayNearestPoint(point).WorkArea
				window.SetBounds(scalePinBounds(window.Bounds(), work, point, math.Exp(-float64(event.DY)/330)))
				return true
			}).ContextMenu(func(menu *ui.Menu) {
				menu.Item("复制").OnClick(copyPin)
				if bitmap != nil {
					menu.Item("保存 PNG").OnClick(func() {
						saveClipboardPNG(window, state.data, func(message string) {
							if message != "已保存" {
								_, _ = mygo.Dialog.Message(mygo.MessageOptions{Parent: window, Message: message})
							}
						})
					})
					menu.Item("文字识别").OnClick(func() { showOCR(state.data) })
				}
				menu.Item("展开预览").OnClick(func() {
					if err := showCapture(state.data, state.text, false, state.history); err != nil {
						log.Print(err)
					}
				})
				menu.Separator()
				menu.Submenu("透明度", func(sub *ui.Menu) {
					for _, item := range []struct {
						label string
						value float64
					}{{"100%", 1}, {"75%", 0.75}, {"50%", 0.5}, {"30%", 0.3}} {
						sub.Item(item.label).OnClick(func() {
							opacity = item.value
							window.SetOpacity(opacity)
						})
					}
				})
				menu.Item("鼠标穿透").OnClick(func() {
					clickThroughPins[window] = struct{}{}
					window.SetIgnoreMouseEvents(true)
				})
				menu.Item("关闭贴图").OnClick(func() { window.Close() })
			}).Children(func() {
				if bitmap != nil {
					ui.Image(bitmap).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Fill)).Label("置顶贴图")
				} else {
					ui.Text(state.text).Style(s.Width(s.Fill), s.Padding(12), s.TextColor(textColor))
				}
			})
		}),
	})
	window.SetOpacity(opacity)
	window.OnClosed(func() {
		delete(clickThroughPins, window)
		state.bounds = initial
		state.opacity = opacity
		lastClosedPin = &state
	})
	window.OnMove(func() { initial = window.Bounds() })
	window.OnResize(func() { initial = window.Bounds() })
	return nil
}

func fitPinBounds(bounds, work mygo.Rectangle) mygo.Rectangle {
	scale := min(1.0, float64(max(1, work.Width))/float64(bounds.Width),
		float64(max(1, work.Height))/float64(bounds.Height))
	bounds.Width, bounds.Height = max(1, int(float64(bounds.Width)*scale)), max(1, int(float64(bounds.Height)*scale))
	bounds.X = clamp(bounds.X, work.X, work.X+max(0, work.Width-bounds.Width))
	bounds.Y = clamp(bounds.Y, work.Y, work.Y+max(0, work.Height-bounds.Height))
	return bounds
}

func scalePinBounds(bounds, work mygo.Rectangle, point mygo.Point, scale float64) mygo.Rectangle {
	oldW, oldH := bounds.Width, bounds.Height
	minScale := 48.0 / float64(max(oldW, oldH))
	maxScale := min(float64(max(1, work.Width))/float64(oldW), float64(max(1, work.Height))/float64(oldH))
	scale = min(maxScale, max(minScale, scale))
	bounds.Width, bounds.Height = max(1, int(math.Round(float64(oldW)*scale))), max(1, int(math.Round(float64(oldH)*scale)))
	bounds.X = point.X - (point.X-bounds.X)*bounds.Width/oldW
	bounds.Y = point.Y - (point.Y-bounds.Y)*bounds.Height/oldH
	return fitPinBounds(bounds, work)
}
