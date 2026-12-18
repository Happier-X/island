package main

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var markupColors = []struct {
	name string
	ink  color.RGBA
}{
	{"红色", color.RGBA{R: 255, G: 59, B: 80, A: 255}},
	{"黄色", color.RGBA{R: 255, G: 211, B: 55, A: 255}},
	{"蓝色", color.RGBA{R: 40, G: 135, B: 255, A: 255}},
	{"白色", color.RGBA{R: 255, G: 255, B: 255, A: 255}},
	{"黑色", color.RGBA{A: 255}},
}

func editorView(doc *markupDocument, window func() *mygo.Window, status *ui.Signal[string]) func() {
	tool := ui.NewSignal(penTool)
	ink := ui.NewSignal(0)
	brush := ui.NewSignal(4)
	zoom := ui.NewSignal(1.0)
	opacity := ui.NewSignal(1.0)
	applied := ui.NewSignal(0)
	count := ui.NewSignal(0)
	textEditing := ui.NewSignal(false)
	textValue := ui.NewSignal("")
	var textPoint image.Point
	var commitText, cancelText func()
	var active markup
	bitmap := previewBitmap(doc.pixels)
	var canvas ui.Element
	refresh := func() {
		active = markup{}
		bitmap = previewBitmap(doc.pixels)
		applied.Set(doc.applied)
		count.Set(len(doc.edits))
		canvas.Repaint()
	}
	commitText = func() {
		if !textEditing.Peek() {
			return
		}
		value, point, inkIndex, brushSize := textValue.Peek(), textPoint, ink.Peek(), brush.Peek()
		textEditing.Set(false)
		textValue.Set("")
		status.Set("")
		if strings.TrimSpace(value) != "" {
			doc.add(markup{
				tool: textTool, points: []image.Point{point}, text: value,
				fontSize: markupTextSize(brushSize), ink: markupColors[inkIndex].ink,
			})
			refresh()
		} else {
			canvas.Repaint()
		}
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
	deleteLast := func(cancelDraft bool) {
		if textEditing.Peek() {
			if cancelDraft {
				cancelText()
			}
			return
		}
		if doc.removeLast() {
			refresh()
		}
	}
	step := func(delta int) {
		if textEditing.Peek() {
			commitText()
		}
		if next := clamp(doc.applied+delta, 0, len(doc.edits)); next != doc.applied {
			doc.applied = next
			doc.rebuild()
			refresh()
		}
	}
	changeZoom := func(value float64) {
		zoom.Set(math.Max(0.25, math.Min(4, value)))
		canvas.Repaint()
	}
	ui.Shortcut(ui.Ctrl, ui.KeyZ, func() { step(-1) })
	ui.Shortcut(ui.Ctrl, ui.KeyY, func() { step(1) })
	ui.Shortcut(ui.Ctrl|ui.Shift, ui.KeyZ, func() { step(1) })
	ui.Shortcut(0, ui.KeyDelete, func() { deleteLast(false) })
	ui.Shortcut(0, ui.KeyBackspace, func() { deleteLast(false) })

	ui.Row().Style(s.Gap(4)).Children(func() {
		compact := s.Padding(5, 9)
		for _, item := range []markupTool{penTool, highlighterTool, arrowTool, boxTool, ellipseTool, mosaicTool, textTool, cropTool, sampleTool} {
			ui.Button(string(item)).Style(buttonBase, compact, s.BorderWidth(1),
				s.BorderColor(func() s.Color {
					if tool.Get() == item {
						return accent
					}
					return buttonFill
				})).OnClick(func() {
				if textEditing.Peek() {
					commitText()
				}
				tool.Set(item)
			})
		}
		ui.Button("旋转").Style(buttonBase, compact).OnClick(func() {
			if textEditing.Peek() {
				commitText()
			}
			doc.add(markup{tool: rotateTool})
			refresh()
		})
		ui.Button("撤销").Style(buttonBase, compact).Disabled(func() bool { return applied.Get() == 0 }).
			OnClick(func() { step(-1) })
		ui.Button("重做").Style(buttonBase, compact).Disabled(func() bool { return applied.Get() == count.Get() }).
			OnClick(func() { step(1) })
		ui.Button("删除").Style(buttonBase, compact).Disabled(func() bool { return applied.Get() == 0 }).
			OnClick(func() { deleteLast(true) })
	})
	ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
		ui.Button(func() string { return markupColors[ink.Get()].name }).Label("切换画笔颜色").
			Style(buttonBase).OnClick(func() { ink.Set((ink.Peek() + 1) % len(markupColors)) })
		ui.Button(func() string { return fmt.Sprintf("线宽 %d", brush.Get()) }).Style(buttonBase).
			OnClick(func() { brush.Set(brush.Peek()%12 + 4) })
		ui.Button(func() string { return fmt.Sprintf("%d%%", int(math.Round(zoom.Get()*100))) }).
			Label("重置缩放").Style(buttonBase).OnClick(func() { changeZoom(1) })
		ui.Text("透明度").Style(s.TextColor(mutedColor), s.FontSize(12))
		ui.Slider(opacity, 0.30, 1).Label("窗口透明度").Style(s.Grow(1)).OnChange(func() {
			window().SetOpacity(opacity.Peek())
		})
	})
	canvas = ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(48),
		s.Background(s.Hex("#161619")), s.Cursor(s.CursorCrosshair))
	canvas.Draw(func(p *ui.Painter, area ui.Rect) {
		destination := fittedImage(area, doc.pixels.Bounds(), zoom.Peek())
		p.Clip(area, 0, func() {
			p.Image(bitmap, destination, ui.FillBox)
			if len(active.points) > 0 {
				drawMarkupPreview(p, destination, doc.pixels.Bounds(), active)
			}
		})
	}).OnScroll(func(event ui.ScrollEvent) bool {
		if len(active.points) > 0 || event.DY == 0 {
			return false
		}
		changeZoom(zoom.Peek() * math.Exp(-float64(event.DY)/320))
		return true
	}).OnPointer(func(event ui.PointerEvent) {
		area := canvas.Bounds()
		destination := fittedImage(area, doc.pixels.Bounds(), zoom.Peek())
		point, inside := editorPixel(event.Window, destination, doc.pixels.Bounds())
		if textEditing.Peek() {
			if event.Kind == ui.PointerPress && event.Button == 0 {
				commitText()
			}
			canvas.Repaint()
			return
		}
		if tool.Peek() == textTool {
			if event.Kind == ui.PointerPress && event.Button == 0 && inside {
				textPoint = point
				textValue.Set("")
				status.Set("输入文字 · Enter 确认 · Esc 取消")
				textEditing.Set(true)
			}
			return
		}
		switch event.Kind {
		case ui.PointerPress:
			if event.Button == 0 && inside {
				if tool.Peek() == sampleTool {
					c := color.NRGBAModel.Convert(doc.pixels.At(point.X, point.Y)).(color.NRGBA)
					hex := fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B)
					mygo.Clipboard.WriteText(hex)
					status.Set("已复制 " + hex)
					return
				}
				active = markup{tool: tool.Peek(), points: []image.Point{point},
					ink: markupColors[ink.Peek()].ink, width: markupBrushWidth(tool.Peek(), brush.Peek())}
				status.Set("")
			}
		case ui.PointerMove:
			if len(active.points) > 0 {
				if active.tool == penTool || active.tool == highlighterTool || len(active.points) == 1 {
					active.points = append(active.points, point)
				} else {
					active.points[1] = point
				}
			}
		case ui.PointerRelease:
			if event.Button == 0 && len(active.points) > 0 {
				active.points = append(active.points, point)
				start := active.points[0]
				if active.tool == penTool || active.tool == highlighterTool ||
					start.X != point.X && start.Y != point.Y ||
					active.tool == arrowTool && start != point {
					doc.add(active)
					refresh()
				}
				active = markup{}
			}
		case ui.PointerCancel:
			active = markup{}
		}
		canvas.Repaint()
	})
	canvas.Children(func() {
		ui.Show(textEditing.Get, func() {
			overlayWidth := func() float32 {
				area := canvas.Bounds()
				destination := fittedImage(area, doc.pixels.Bounds(), zoom.Get())
				return max(80, min(260, destination.W))
			}
			overlayLeft := func() float32 {
				area := canvas.Bounds()
				destination := fittedImage(area, doc.pixels.Bounds(), zoom.Peek())
				width := overlayWidth()
				x := destination.X + float32(textPoint.X)*destination.W/float32(max(1, doc.pixels.Bounds().Dx()))
				if x+width > area.X+area.W {
					x = area.X + area.W - width
				}
				return max(area.X, x)
			}
			overlayTop := func() float32 {
				area := canvas.Bounds()
				destination := fittedImage(area, doc.pixels.Bounds(), zoom.Peek())
				y := destination.Y + float32(textPoint.Y)*destination.H/float32(max(1, doc.pixels.Bounds().Dy()))
				if y > area.Y+area.H-120 {
					y = area.Y + area.H - 120
				}
				return max(area.Y, y)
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
	})
	return commitText
}

func previewBitmap(pixels *image.RGBA) *ui.Bitmap {
	const maxSide = 4096
	w, h := pixels.Bounds().Dx(), pixels.Bounds().Dy()
	side := max(w, h)
	if side <= maxSide {
		return ui.NewBitmap(copyPixels(pixels, pixels.Bounds()))
	}
	width, height := max(1, w*maxSide/side), max(1, h*maxSide/side)
	preview := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			preview.SetRGBA(x, y, pixels.RGBAAt(x*w/width, y*h/height))
		}
	}
	return ui.NewBitmap(preview)
}

func fittedImage(area ui.Rect, bounds image.Rectangle, zoom float64) ui.Rect {
	factor := min(float64(area.W)/float64(bounds.Dx()), float64(area.H)/float64(bounds.Dy())) * zoom
	width := float32(float64(bounds.Dx()) * factor)
	height := float32(float64(bounds.Dy()) * factor)
	return ui.Rect{X: area.X + (area.W-width)/2, Y: area.Y + (area.H-height)/2, W: width, H: height}
}

func editorPixel(point ui.Point, destination ui.Rect, bounds image.Rectangle) (image.Point, bool) {
	if destination.W <= 0 || destination.H <= 0 {
		return image.Point{}, false
	}
	x := (point.X - destination.X) / destination.W
	y := (point.Y - destination.Y) / destination.H
	return image.Pt(clamp(int(x*float32(bounds.Dx())), 0, bounds.Dx()-1),
		clamp(int(y*float32(bounds.Dy())), 0, bounds.Dy()-1)), x >= 0 && x < 1 && y >= 0 && y < 1
}

func drawMarkupPreview(p *ui.Painter, destination ui.Rect, pixels image.Rectangle, edit markup) {
	sx, sy := destination.W/float32(pixels.Dx()), destination.H/float32(pixels.Dy())
	c := s.RGBA(edit.ink.R, edit.ink.G, edit.ink.B, 1)
	if edit.tool == cropTool || edit.tool == mosaicTool {
		c = accent
	} else if edit.tool == highlighterTool {
		c = s.RGBA(edit.ink.R, edit.ink.G, edit.ink.B, 0.38)
	}
	line := func(a, b image.Point) {
		p.Line(destination.X+float32(a.X)*sx, destination.Y+float32(a.Y)*sy,
			destination.X+float32(b.X)*sx, destination.Y+float32(b.Y)*sy,
			max(1, float32(edit.width)*sx), c)
	}
	if edit.tool == penTool || edit.tool == highlighterTool {
		for i := 1; i < len(edit.points); i++ {
			line(edit.points[i-1], edit.points[i])
		}
		return
	}
	if edit.tool == ellipseTool {
		points := edit.ellipsePoints()
		for i := 1; i < len(points); i++ {
			line(points[i-1], points[i])
		}
		if len(points) > 1 {
			line(points[len(points)-1], points[0])
		}
		return
	}
	for _, edge := range edit.lines() {
		line(edge[0], edge[1])
	}
}
