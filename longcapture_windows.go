package main

import (
	"fmt"
	"image"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (picker *screenshotPicker) openLongCapture(display mygo.Display, snapshot *image.RGBA, crop image.Rectangle, restore func()) {
	stitch := newScrollStitch(copyPixels(snapshot, crop))
	fullSize := snapshot.Bounds()
	bounds, area := display.Bounds, display.WorkArea
	width, height := min(400, area.Width), min(104, area.Height)
	top := bounds.Y + crop.Min.Y*bounds.Height/fullSize.Dy()
	bottom := bounds.Y + crop.Max.Y*bounds.Height/fullSize.Dy()
	y := area.Y + 6
	if top-area.Y < area.Y+area.Height-bottom {
		y = area.Y + area.Height - height - 6
	}
	position := mygo.Point{
		X: area.X + (area.Width-width)/2,
		Y: clamp(y, area.Y, area.Y+area.Height-height),
	}
	var window *mygo.Window
	window = mygo.NewWindow(mygo.WindowOptions{
		Title: "浮岛长截图", Position: &position, Width: width, Height: height,
		AlwaysOnTop: true, Frameless: true, SkipTaskbar: true, DisableResize: true,
		Content: ui.View(func() {
			status := ui.NewSignal("先向下滚动，保留至少四分之一的重叠内容")
			appendFrame := func() {
				window.Hide()
				flushDesktop.Call()
				next, err := captureMonitor(uintptr(display.ID))
				window.ShowInactive()
				if err != nil || next.Bounds() != fullSize {
					status.Set("无法读取原显示器，请结束或重新截图")
					return
				}
				if err := stitch.append(copyPixels(next, crop)); err != nil {
					status.Set(err.Error())
					return
				}
				status.Set(fmt.Sprintf("已拼接 %d 段，%d × %d 像素", len(stitch.chunks), crop.Dx(), stitch.height))
			}
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(10), s.Gap(10),
				s.Background(shellColor), s.BorderColor(edgeColor), s.BorderWidth(1)).Children(func() {
				ui.Text(status).Style(s.TextColor(textColor), s.FontSize(13))
				ui.Row().Style(s.Gap(8)).Children(func() {
					ui.Button("加入当前画面").Style(buttonBase).OnClick(appendFrame)
					ui.Button("完成").Style(buttonBase).OnClick(func() {
						window.Close()
						showScreenshot(stitch.image())
					})
					ui.Button("取消").Style(buttonBase).OnClick(func() { window.Close() })
				})
			})
			ui.Shortcut(0, ui.KeyEscape, func() { window.Close() })
		}),
	})
	picker.longWindow = window
	window.OnClosed(func() {
		picker.longWindow = nil
		restore()
	})
}
