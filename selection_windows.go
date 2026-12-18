package main

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type screenshotPicker struct {
	window        *mygo.Window
	finishLong    func()
	stopRecording func()
	trayStatus    func(captureAction)
}

type captureAction uint8

const (
	copyCapture captureAction = iota
	pinCapture
	saveCapture
	editCapture
	longCapture
	gifCapture
	ocrCapture
	quickSaveCapture
	mp4Capture
)

func (picker *screenshotPicker) open(island *mygo.Window) error {
	if picker.stopRecording != nil {
		picker.stopRecording()
		return nil
	}
	if picker.window != nil {
		picker.window.Focus()
		return nil
	}
	if picker.finishLong != nil {
		picker.finishLong()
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
	var targets captureTargets
	if frame, err := physicalMonitorBounds(uintptr(display.ID)); err == nil {
		targets = windowTargets(frame)
	}
	cursor := mygo.Screen.CursorScreenPoint()
	initial := image.Pt(cursor.X-bounds.X, cursor.Y-bounds.Y)
	action := copyCapture
	finish := func(crop image.Rectangle, edited image.Image, selected captureAction) {
		img := snapshot.SubImage(crop)
		if edited != nil {
			img = edited
		}
		action = selected
		picker.window.Close()
		switch action {
		case longCapture:
			picker.openLongCapture(display, snapshot, crop, restore)
		case gifCapture:
			picker.recordGIF(island, display, crop, restore)
		case mp4Capture:
			picker.recordMP4(island, display, crop, restore)
		case editCapture:
			showScreenshot(img)
		default:
			deliverScreenshot(island, img, action)
		}
	}
	picker.window = mygo.NewWindow(mygo.WindowOptions{
		Title: "浮岛截图", Position: &mygo.Point{X: bounds.X, Y: bounds.Y},
		Width: bounds.Width, Height: bounds.Height, Frameless: true, AlwaysOnTop: true,
		SkipTaskbar: true, DisableResize: true, DisableShadow: true,
		Content: ui.View(func() {
			picker.selectionView(snapshot, targets, initial, finish)
		}),
	})
	picker.window.OnClosed(func() {
		picker.window = nil
		if action != longCapture && action != gifCapture && action != mp4Capture {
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
		err = showCapture(data.Bytes(), "", false, true)
		if err == nil {
			recordScreenshot(data.Bytes())
		}
	}
	if err != nil {
		_, _ = mygo.Dialog.Message(mygo.MessageOptions{Title: "浮岛截图", Message: err.Error()})
	}
}

func deliverScreenshot(parent *mygo.Window, img image.Image, action captureAction) {
	var data bytes.Buffer
	err := png.Encode(&data, img)
	if err == nil {
		switch action {
		case copyCapture:
			err = mygo.Clipboard.WriteImage(data.Bytes())
			if err == nil {
				err = rememberScreenshotOutput(img, data.Bytes())
			}
		case pinCapture:
			err = showCapture(data.Bytes(), "", true, true)
			if err == nil {
				err = rememberScreenshotOutput(img, data.Bytes())
			}
		case saveCapture:
			saveClipboardPNG(parent, data.Bytes(), func(message string) {
				if message == "已保存" {
					recordScreenshot(data.Bytes())
				} else {
					_, _ = mygo.Dialog.Message(mygo.MessageOptions{Parent: parent, Title: "浮岛截图", Message: message})
				}
			})
		case ocrCapture:
			showOCR(data.Bytes())
		case quickSaveCapture:
			if err = quickSaveScreenshot(img, data.Bytes()); err == nil {
				recordScreenshot(data.Bytes())
			}
		}
	}
	if err != nil {
		_, _ = mygo.Dialog.Message(mygo.MessageOptions{Parent: parent, Title: "浮岛截图", Message: err.Error()})
	}
}

func (picker *screenshotPicker) selectionView(snapshot *image.RGBA, targets captureTargets, initial image.Point, finish func(image.Rectangle, image.Image, captureAction)) {
	pixels, bitmap := snapshot.Bounds(), ui.NewBitmap(snapshot)
	selection := ui.NewSignal(image.Rectangle{})
	toolbar := ui.NewSignal(false)
	status := ui.NewSignal("")
	var gesture selectionGesture
	var active bool
	var canvas ui.Element
	cursor := ui.NewSignal(initial)
	pointerKnown := ui.NewSignal(false)
	autoWindow := ui.NewSignal(localSettings.WindowSnap)
	showMagnifier := ui.NewSignal(localSettings.Magnifier)
	targetDepth := 0
	editing := ui.NewSignal(false)
	tool := ui.NewSignal(penTool)
	ink := ui.NewSignal(0)
	textEditing := ui.NewSignal(false)
	textValue := ui.NewSignal("")
	var textPoint image.Point
	var commitText, cancelText func()
	var annotations *inlineMarkup
	var snappedPixels, snappedSelection image.Rectangle
	targetAt := func(point image.Point, area ui.Rect) image.Rectangle {
		if !autoWindow.Peek() || area.W <= 0 || area.H <= 0 {
			return image.Rectangle{}
		}
		return targets.at(capturePixel(point, area, pixels), targetDepth)
	}
	selectedPixels := func() image.Rectangle {
		r := selection.Peek()
		if !r.Empty() && r == snappedSelection {
			return snappedPixels
		}
		return selectionPixels(ui.Point{X: float32(r.Min.X), Y: float32(r.Min.Y)},
			ui.Point{X: float32(r.Max.X), Y: float32(r.Max.Y)}, canvas.Bounds(), pixels)
	}
	perform := func(action captureAction) {
		if textEditing.Peek() && commitText != nil {
			commitText()
		}
		crop := selectedPixels()
		if crop.Empty() || active || annotations != nil && len(annotations.active.points) > 0 {
			return
		}
		if action == longCapture && (crop.Dx() < 16 || crop.Dy() < 48) {
			status.Set("请扩大选区后再开始长截图")
			return
		}
		if action == mp4Capture && (crop.Dx() < 16 || crop.Dy() < 16) {
			status.Set("请扩大选区后再录制 MP4")
			return
		}
		var edited image.Image
		if annotations != nil && annotations.doc.applied > 0 {
			if action == longCapture || action == gifCapture || action == mp4Capture {
				status.Set("长截图与录制需要重新框选")
				return
			}
			edited = annotations.doc.pixels
		}
		finish(crop, edited, action)
	}
	startMarkup := func() {
		crop := selectedPixels()
		if crop.Empty() || active || editing.Peek() {
			return
		}
		annotations = newInlineMarkup(snapshot, crop)
		textEditing.Set(false)
		textValue.Set("")
		editing.Set(true)
		status.Set("")
		canvas.Repaint()
	}
	commitText = func() {
		if !textEditing.Peek() {
			return
		}
		value, point := textValue.Peek(), textPoint
		textEditing.Set(false)
		textValue.Set("")
		status.Set("")
		if annotations != nil && strings.TrimSpace(value) != "" {
			annotations.doc.add(markup{
				tool: textTool, points: []image.Point{point}, text: value,
				fontSize: markupTextSize(defaultMarkupBrush), ink: markupColors[ink.Peek()].ink,
			})
			annotations.refresh()
		}
		canvas.Repaint()
	}
	cancelText = func() {
		if !textEditing.Peek() {
			return
		}
		textEditing.Set(false)
		textValue.Set("")
		status.Set("")
		canvas.Repaint()
	}
	deleteMarkup := func(cancelDraft bool) {
		if textEditing.Peek() {
			if cancelDraft {
				cancelText()
			}
			return
		}
		if annotations != nil && annotations.doc.removeLast() {
			annotations.refresh()
			canvas.Repaint()
		}
	}
	stepMarkup := func(delta int) func() {
		return func() {
			if textEditing.Peek() {
				commitText()
			}
			if annotations != nil {
				annotations.step(delta)
				canvas.Repaint()
			}
		}
	}
	copySelection := func() { perform(copyCapture) }
	ui.Shortcut(0, ui.KeyEscape, func() {
		if textEditing.Peek() {
			cancelText()
			return
		}
		picker.window.Close()
	})
	ui.Shortcut(0, ui.KeyEnter, func() {
		if textEditing.Peek() {
			commitText()
			return
		}
		if !active && selection.Peek().Empty() {
			target := targetAt(cursor.Peek(), canvas.Bounds())
			if target.Empty() {
				target = pixels
			}
			finish(target, nil, copyCapture)
			return
		}
		copySelection()
	})
	ui.Shortcut(ui.Shift, ui.KeyEnter, func() { finish(pixels, nil, copyCapture) })
	ui.Shortcut(0, ui.KeyTab, func() {
		autoWindow.Set(!autoWindow.Peek())
		targetDepth = 0
		canvas.Repaint()
	})
	ui.Shortcut(0, ui.KeyM, func() { showMagnifier.Set(!showMagnifier.Peek()) })
	ui.Shortcut(0, ui.KeyC, func() {
		point := capturePixel(cursor.Peek(), canvas.Bounds(), pixels)
		mygo.Clipboard.WriteText(captureHex(snapshot.RGBAAt(point.X, point.Y)))
	})
	ui.Shortcut(ui.Ctrl, ui.KeyC, copySelection)
	ui.Shortcut(ui.Ctrl, ui.KeyT, func() { perform(pinCapture) })
	ui.Shortcut(ui.Ctrl, ui.KeyS, func() { perform(saveCapture) })
	ui.Shortcut(ui.Ctrl|ui.Shift, ui.KeyS, func() { perform(quickSaveCapture) })
	ui.Shortcut(ui.Shift, ui.KeyC, func() { perform(ocrCapture) })
	ui.Shortcut(0, ui.KeyE, startMarkup)
	ui.Shortcut(ui.Ctrl, ui.KeyZ, stepMarkup(-1))
	ui.Shortcut(ui.Ctrl, ui.KeyY, stepMarkup(1))
	ui.Shortcut(ui.Ctrl|ui.Shift, ui.KeyZ, stepMarkup(1))
	ui.Shortcut(0, ui.KeyDelete, func() { deleteMarkup(false) })
	ui.Shortcut(0, ui.KeyBackspace, func() { deleteMarkup(false) })
	ui.Shortcut(0, ui.KeyL, func() { perform(longCapture) })
	ui.Shortcut(0, ui.KeyR, func() { perform(gifCapture) })
	ui.Shortcut(ui.Ctrl, ui.KeyR, func() { perform(mp4Capture) })
	canvas = ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center),
		s.PaddingTop(20), s.Cursor(s.CursorCrosshair))
	canvas.Draw(func(p *ui.Painter, area ui.Rect) {
		p.Image(bitmap, area, ui.FillBox)
		p.Fill(area, s.RGBA(0, 0, 0, 0.45), 0)
		r := selection.Peek()
		if r.Empty() {
			if !active {
				r = windowSelectionDIPs(targetAt(cursor.Peek(), area), pixels, area)
			}
			if r.Empty() {
				return
			}
		}
		selected := selectionViewport(r, area)
		if selected.W < 1 || selected.H < 1 {
			return
		}
		if annotations != nil {
			annotations.draw(p, selected)
		} else {
			p.Clip(selected, 0, func() { p.Image(bitmap, area, ui.FillBox) })
		}
		p.Fill(ui.Rect{X: selected.X, Y: selected.Y, W: selected.W, H: 1}, accent, 0)
		p.Fill(ui.Rect{X: selected.X, Y: selected.Y + selected.H - 1, W: selected.W, H: 1}, accent, 0)
		p.Fill(ui.Rect{X: selected.X, Y: selected.Y, W: 1, H: selected.H}, accent, 0)
		p.Fill(ui.Rect{X: selected.X + selected.W - 1, Y: selected.Y, W: 1, H: selected.H}, accent, 0)
		if toolbar.Peek() && !editing.Peek() {
			for _, x := range []float32{selected.X, selected.X + selected.W/2, selected.X + selected.W} {
				for _, y := range []float32{selected.Y, selected.Y + selected.H/2, selected.Y + selected.H} {
					if x != selected.X+selected.W/2 || y != selected.Y+selected.H/2 {
						p.Fill(ui.Rect{X: x - 3, Y: y - 3, W: 6, H: 6}, accent, 2)
					}
				}
			}
		}
	}).OnPointerMove(func(x, y float32) {
		pointerKnown.Set(true)
		cursor.Set(image.Pt(int(x), int(y)))
		if selection.Peek().Empty() {
			canvas.Repaint()
		}
	}).OnScroll(func(event ui.ScrollEvent) bool {
		if active || !autoWindow.Peek() || !selection.Peek().Empty() || event.DY == 0 {
			return false
		}
		point := capturePixel(image.Pt(int(event.X), int(event.Y)), canvas.Bounds(), pixels)
		if event.DY < 0 {
			if targets.at(point, targetDepth+1) != targets.at(point, targetDepth) {
				targetDepth++
			}
		} else if targetDepth > 0 {
			targetDepth--
		}
		canvas.Repaint()
		return true
	}).OnPointer(func(event ui.PointerEvent) {
		area := canvas.Bounds()
		if annotations != nil {
			selected := selectionViewport(selection.Peek(), area)
			if textEditing.Peek() {
				if event.Kind == ui.PointerPress && event.Button == 0 {
					commitText()
					point, inside := editorPixel(event.Window, selected, annotations.doc.pixels.Bounds())
					if tool.Peek() == textTool && inside {
						textPoint = point
						textValue.Set("")
						status.Set("输入文字 · Enter 确认 · Esc 取消")
						textEditing.Set(true)
					}
				}
				canvas.Repaint()
				return
			}
			if tool.Peek() == textTool {
				if event.Kind == ui.PointerPress && event.Button == 0 {
					if point, inside := editorPixel(event.Window, selected, annotations.doc.pixels.Bounds()); inside {
						textPoint = point
						textValue.Set("")
						status.Set("输入文字 · Enter 确认 · Esc 取消")
						textEditing.Set(true)
					}
				}
				return
			}
			annotations.pointer(event, selected, tool.Peek(), ink.Peek())
			canvas.Repaint()
			return
		}
		limits := image.Rect(0, 0, int(area.W), int(area.H))
		point := image.Pt(clamp(int(event.X), 0, limits.Max.X), clamp(int(event.Y), 0, limits.Max.Y))
		pointerKnown.Set(true)
		cursor.Set(point)
		switch event.Kind {
		case ui.PointerPress:
			if point.In(selection.Peek()) && (event.Button == 2 || event.Button == 0 && event.Clicks >= 2) {
				if event.Button == 2 {
					perform(pinCapture)
				} else {
					copySelection()
				}
				return
			}
			if event.Button == 0 {
				gesture = beginSelection(selection.Peek(), point)
				active = true
				toolbar.Set(false)
				status.Set("")
				selection.Set(gesture.update(point, limits))
			}
		case ui.PointerMove:
			if active {
				selection.Set(gesture.update(point, limits))
			}
		case ui.PointerRelease:
			if active && event.Button == 0 {
				active = false
				next := gesture.update(point, limits)
				delta := point.Sub(gesture.start)
				if !gesture.moving && gesture.xEdge == 0 && gesture.yEdge == 0 &&
					delta.X*delta.X+delta.Y*delta.Y <= 9 {
					target := targetAt(point, area)
					if !target.Empty() {
						snappedPixels = target
						snappedSelection = windowSelectionDIPs(target, pixels, area)
						next = snappedSelection
					}
				}
				if next != snappedSelection {
					snappedSelection, snappedPixels = image.Rectangle{}, image.Rectangle{}
				}
				selection.Set(next)
				toolbar.Set(!selection.Peek().Empty())
			}
		case ui.PointerCancel:
			if active {
				active = false
				selection.Set(gesture.original)
				toolbar.Set(!selection.Peek().Empty())
			}
		}
		canvas.Repaint()
	}).Children(func() {
		ui.Show(func() bool { return pointerKnown.Get() && showMagnifier.Get() && !toolbar.Get() }, func() {
			captureMagnifier(snapshot, cursor, canvas.Bounds)
		})
		ui.Show(func() bool { return selection.Get().Empty() }, func() {
			ui.Text(func() string {
				if autoWindow.Get() {
					return "单击选窗或拖动框选  ·  滚轮切换控件  ·  C 取色  ·  Esc 取消"
				}
				return "拖动框选  ·  Tab 开启窗口预选  ·  C 取色  ·  Esc 取消"
			}).
				Style(s.Padding(8, 14), s.Radius(12), s.Background(shellColor), s.TextColor(textColor))
		})
		ui.Show(textEditing.Get, func() {
			overlayWidth := func() float32 {
				selected := selectionViewport(selection.Get(), canvas.Bounds())
				return max(80, min(260, selected.W))
			}
			overlayLeft := func() float32 {
				selected := selectionViewport(selection.Get(), canvas.Bounds())
				width := overlayWidth()
				x := selected.X
				if annotations != nil {
					x += float32(textPoint.X) * selected.W / float32(max(1, annotations.doc.pixels.Bounds().Dx()))
					if x+width > selected.X+selected.W {
						x = selected.X + selected.W - width
					}
				}
				return max(selected.X, x)
			}
			overlayTop := func() float32 {
				selected := selectionViewport(selection.Get(), canvas.Bounds())
				y := selected.Y
				if annotations != nil {
					y += float32(textPoint.Y) * selected.H / float32(max(1, annotations.doc.pixels.Bounds().Dy()))
					if y > selected.Y+selected.H-120 {
						y = selected.Y + selected.H - 120
					}
				}
				return max(selected.Y, y)
			}
			field := ui.TextArea(textValue).
				Placeholder("输入标注文字，Enter 确认，Shift+Enter 换行").
				Lines(1, 4).
				OnTextKey(func(k ui.TextKey) bool {
					switch k.Key {
					case ui.KeyEnter:
						if k.Mods&ui.Shift != 0 {
							return false
						}
						commitText()
						return true
					case ui.KeyEscape:
						if k.Mods == 0 {
							cancelText()
							return true
						}
					case ui.KeyTab:
						return true
					}
					return false
				}).
				Style(s.Position(s.Absolute), s.Left(overlayLeft), s.Top(overlayTop),
					s.Width(overlayWidth), s.MinWidth(0), s.MinHeight(36), s.MaxHeight(120),
					s.Padding(6, 8), s.Radius(6), s.Background(s.RGBA(20, 20, 24, 0.94)),
					s.BorderColor(accent), s.BorderWidth(1),
					s.TextColor(func() s.Color {
						c := markupColors[ink.Get()].ink
						return s.RGBA(c.R, c.G, c.B, 1)
					}), s.FontSize(14)).
				Label("标注文字")
			field.Focus(ui.FocusOptions{PreventScroll: true})
		})
		ui.Show(toolbar.Get, func() {
			panelWidth := func() int {
				if editing.Get() {
					return 412
				}
				return 340
			}
			panelHeight := func() int {
				if editing.Get() {
					return 98
				}
				return 62
			}
			ui.Column().Style(s.Position(s.Absolute), s.Width(func() float32 { return float32(panelWidth()) }), s.Height(func() float32 { return float32(panelHeight()) }),
				s.Left(func() float32 {
					width := panelWidth()
					return float32(clamp(selection.Get().Max.X-width, 0, max(0, int(canvas.Bounds().W)-width)))
				}), s.Top(func() float32 {
					r := selection.Get()
					limit := int(canvas.Bounds().H)
					height := panelHeight()
					if r.Max.Y+height+8 <= limit {
						return float32(r.Max.Y + 8)
					}
					return float32(clamp(r.Min.Y-height-8, 0, max(0, limit-height)))
				}), s.Padding(6), s.Gap(3), s.Radius(11), s.Background(shellColor),
				s.BorderColor(edgeColor), s.BorderWidth(1)).Children(func() {
				ui.Text(func() string {
					if message := status.Get(); message != "" {
						return message
					}
					selection.Get()
					crop := selectedPixels()
					return strconv.Itoa(crop.Dx()) + " × " + strconv.Itoa(crop.Dy())
				}).Style(s.TextColor(mutedColor), s.FontSize(11))
				ui.Row().Style(s.Gap(4), s.Justify(s.Center)).Children(func() {
					for _, button := range []struct {
						icon, label, tip string
						action           captureAction
					}{
						{"copy", "复制", "复制 (Ctrl+C)", copyCapture},
						{"pin", "贴图", "贴图 (Ctrl+T)", pinCapture},
						{"save", "保存", "保存 (Ctrl+S)", saveCapture},
						{"quickSave", "快存", "快存 (Ctrl+Shift+S)", quickSaveCapture},
						{"ocr", "文字识别", "文字识别 (Shift+C)", ocrCapture},
					} {
						toolbarIconButton(button.icon, button.label).Tooltip(button.tip).OnClick(func() { perform(button.action) })
					}
					ui.Show(editing.Get, func() {
						toolbarIconButton("editWindow", "更多编辑").OnClick(func() { perform(editCapture) })
						toolbarIconButton("crop", "重选").OnClick(func() {
							if textEditing.Peek() {
								cancelText()
							}
							annotations = nil
							editing.Set(false)
							toolbar.Set(false)
							selection.Set(image.Rectangle{})
							snappedPixels, snappedSelection = image.Rectangle{}, image.Rectangle{}
							canvas.Repaint()
						})
					}, func() {
						toolbarIconButton("annotate", "标注").Tooltip("标注 (E)").OnClick(startMarkup)
						toolbarIconButton("longCapture", "长截图").Tooltip("长截图 (L)").OnClick(func() { perform(longCapture) })
						toolbarIconButton("video", "录制").Tooltip("录制 GIF / MP4").Menu(func(menu *ui.Menu) {
							menu.Item("录制 GIF (R)").OnClick(func() { perform(gifCapture) })
							menu.Item("录制 MP4 (Ctrl+R)").OnClick(func() { perform(mp4Capture) })
						})
					})
					toolbarIconButton("close", "关闭").Tooltip("关闭 (Esc)").OnClick(func() { picker.window.Close() })
				})
				ui.Show(editing.Get, func() {
					ui.Row().Style(s.Gap(4), s.Justify(s.Center)).Children(func() {
						for _, item := range []markupTool{penTool, highlighterTool, arrowTool, boxTool, ellipseTool, mosaicTool, textTool} {
							toolbarToolButton(item, func() bool { return tool.Get() == item }).OnClick(func() {
								if textEditing.Peek() {
									commitText()
								}
								tool.Set(item)
							})
						}
						toolbarColorButton("切换标注颜色", "标注颜色", ink)
						toolbarIconButton("undo", "撤销").Tooltip("撤销 (Ctrl+Z)").OnClick(stepMarkup(-1))
						toolbarIconButton("redo", "重做").Tooltip("重做 (Ctrl+Y)").OnClick(stepMarkup(1))
						toolbarIconButton("trash", "删除").Tooltip("删除最后一条标注 (Delete)").OnClick(func() { deleteMarkup(true) })
					})
				})
			})
		})
	})
}

func selectionViewport(r image.Rectangle, area ui.Rect) ui.Rect {
	return ui.Rect{X: area.X + float32(r.Min.X), Y: area.Y + float32(r.Min.Y), W: float32(r.Dx()), H: float32(r.Dy())}
}

func windowSelectionDIPs(target, pixels image.Rectangle, area ui.Rect) image.Rectangle {
	if target.Empty() || pixels.Empty() {
		return image.Rectangle{}
	}
	target = target.Sub(pixels.Min)
	sx := float64(area.W) / float64(pixels.Dx())
	sy := float64(area.H) / float64(pixels.Dy())
	return image.Rect(int(math.Floor(float64(target.Min.X)*sx)), int(math.Floor(float64(target.Min.Y)*sy)),
		int(math.Ceil(float64(target.Max.X)*sx)), int(math.Ceil(float64(target.Max.Y)*sy)))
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
