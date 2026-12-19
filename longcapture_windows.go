package main

import (
	"context"
	"errors"
	"fmt"
	"image"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (picker *screenshotPicker) openLongCapture(display mygo.Display, snapshot *image.RGBA, crop image.Rectangle, restore func()) {
	stitch := newScrollStitch(copyPixels(snapshot, crop))
	area := display.WorkArea
	width, height := min(418, area.Width), min(108, area.Height)
	selected := windowSelectionDIPs(crop, snapshot.Bounds(), ui.Rect{
		W: float32(display.Bounds.Width), H: float32(display.Bounds.Height),
	}).Add(image.Pt(display.Bounds.X, display.Bounds.Y))
	work := image.Rect(area.X, area.Y, area.X+area.Width, area.Y+area.Height)
	position, fits := longPanelPosition(work, selected, image.Pt(width, height))
	ctx, cancel := context.WithCancel(context.Background())
	finished := false
	activityRunning("long", "正在长截图", "向下滚动，浮岛会自动拼接", -1)
	var window *mygo.Window
	var captureNext func(bool)
	var finish func()
	window = mygo.NewWindow(mygo.WindowOptions{
		Title: "浮岛长截图", Position: &mygo.Point{X: position.X, Y: position.Y},
		Width: width, Height: height, AlwaysOnTop: true, Frameless: true, SkipTaskbar: true,
		DisableResize: true, Hidden: true,
		Content: ui.View(func() {
			automatic := ui.NewSignal(fits && localSettings.AutoStitch)
			status := ui.NewSignal("向下滚动，浮岛会自动拼接")
			if !fits {
				status.Set("开启自动采集后工具栏会隐藏，再按截图快捷键完成")
			} else if !localSettings.AutoStitch {
				status.Set("向下滚动后手动加入，或开启自动采集")
			}
			captureNext = func(manual bool) {
				if !manual && !automatic.Peek() {
					return
				}
				covers := !fits && window.IsVisible()
				if covers {
					window.Hide()
					flushDesktop.Call()
				}
				next, err := captureMonitorRegion(uintptr(display.ID), &crop)
				if covers {
					window.ShowInactive()
				}
				if err != nil {
					automatic.Set(false)
					window.ShowInactive()
					status.Set("无法读取原显示器，请结束或重新截图")
					return
				}
				err = stitch.append(next)
				switch {
				case err == nil:
					status.Set(fmt.Sprintf("已拼接 %d 段，%d × %d 像素", len(stitch.chunks), crop.Dx(), stitch.height))
					activityRunning("long", "正在长截图", fmt.Sprintf("已拼接 %d 段", len(stitch.chunks)), -1)
				case errors.Is(err, errSameFrame) && !manual:
				case errors.Is(err, errLongLimit):
					automatic.Set(false)
					window.ShowInactive()
					status.Set(err.Error())
				default:
					status.Set(err.Error())
				}
			}
			finish = func() {
				if automatic.Peek() {
					captureNext(false)
				}
				finished = true
				activityDone("long", "长截图完成", fmt.Sprintf("共拼接 %d 段", len(stitch.chunks)))
				window.Close()
				showScreenshot(stitch.image())
			}
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(10), s.Gap(10),
				s.Background(shellColor), s.BorderColor(edgeColor), s.BorderWidth(1)).Children(func() {
				ui.Text(status).Style(s.TextColor(textColor), s.FontSize(13))
				ui.Row().Style(s.Gap(8)).Children(func() {
					ui.Button(func() string {
						if automatic.Get() {
							return "暂停采集"
						}
						return "自动采集"
					}).Style(buttonBase).OnClick(func() {
						next := !automatic.Peek()
						automatic.Set(next)
						if next {
							status.Set("向下滚动，浮岛会自动拼接")
							if !fits {
								window.Hide()
								flushDesktop.Call()
							}
						} else {
							status.Set("已暂停，可手动加入当前画面")
						}
					})
					ui.Button("手动加入").Style(buttonBase).OnClick(func() { captureNext(true) })
					ui.Button("完成").Style(buttonBase).OnClick(finish)
					ui.Button("取消").Style(buttonBase).OnClick(func() { window.Close() })
				})
			})
			ui.Shortcut(0, ui.KeyEscape, func() { window.Close() })
		}),
	})
	picker.finishLong = func() {
		if finish != nil {
			finish()
		}
	}
	window.OnClosed(func() {
		cancel()
		picker.finishLong = nil
		if !finished {
			activityRemove("long")
		}
		if picker.trayStatus != nil {
			picker.trayStatus(copyCapture)
		}
		restore()
	})
	if picker.trayStatus != nil {
		picker.trayStatus(longCapture)
	}
	window.ShowInactive()
	go func() {
		ticker := time.NewTicker(280 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				mygo.RunOnMain(func() {
					if ctx.Err() == nil && captureNext != nil {
						captureNext(false)
					}
				})
			}
		}
	}()
}

func longPanelPosition(area, selected image.Rectangle, size image.Point) (image.Point, bool) {
	const margin = 6
	center := image.Pt((area.Min.X+area.Max.X-size.X)/2, (area.Min.Y+area.Max.Y-size.Y)/2)
	corners := []image.Point{
		{X: center.X, Y: area.Max.Y - size.Y - margin},
		{X: center.X, Y: area.Min.Y + margin},
		{X: area.Max.X - size.X - margin, Y: center.Y},
		{X: area.Min.X + margin, Y: center.Y},
		{X: area.Max.X - size.X - margin, Y: area.Max.Y - size.Y - margin},
		{X: area.Min.X + margin, Y: area.Max.Y - size.Y - margin},
		{X: area.Max.X - size.X - margin, Y: area.Min.Y + margin},
		{X: area.Min.X + margin, Y: area.Min.Y + margin},
	}
	for _, point := range corners {
		rect := image.Rectangle{Min: point, Max: point.Add(size)}
		if rect.In(area) && !rect.Overlaps(selected.Inset(-margin)) {
			return point, true
		}
	}
	return image.Pt(center.X, max(area.Min.Y, area.Max.Y-size.Y-margin)), false
}
