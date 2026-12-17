package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func captureToolbar(window func() *mygo.Window, screenshot func() error, status *ui.Signal[string]) {
	run := func(action func() error, failure string) {
		status.Set("")
		if err := action(); err != nil {
			log.Print(err)
			status.Set(failure)
		}
	}
	ui.Row().Style(s.Gap(8)).Children(func() {
		ui.Button("截图").Style(buttonBase).OnClick(func() {
			run(screenshot, "无法开始截图")
		})
		ui.Button("贴剪贴板").Style(buttonBase).OnClick(func() {
			run(pinClipboard, "请先复制一张图片或一段文字")
		})
		ui.Button("另存 PNG").Style(buttonBase).OnClick(func() {
			status.Set("")
			saveClipboardPNG(window(), mygo.Clipboard.ReadImage(), status.Set)
		})
	})
	ui.Show(func() bool { return status.Get() != "" }, func() {
		ui.Text(status).Style(s.TextColor(mutedColor), s.FontSize(12))
	})
}

func pinClipboard() error {
	data := mygo.Clipboard.ReadImage()
	var content string
	if len(data) == 0 {
		content = mygo.Clipboard.ReadText()
		if strings.TrimSpace(content) == "" {
			return errors.New("剪贴板里没有图片或文字")
		}
	}
	return showCapture(data, content, true)
}

func showCapture(data []byte, content string, pinned bool) error {
	var bitmap *ui.Bitmap
	width, height := 360, 240
	if len(data) > 0 {
		var err error
		bitmap, err = ui.DecodeBitmap(data)
		if err != nil {
			return fmt.Errorf("无法读取图片：%w", err)
		}
		w, h := bitmap.Size()
		scale := min(1, 640/float64(w), 450/float64(h))
		width, height = max(280, int(float64(w)*scale)+12), max(104, int(float64(h)*scale)+52)
	}

	cursor := mygo.Screen.CursorScreenPoint()
	area := mygo.Screen.DisplayNearestPoint(cursor).WorkArea
	width, height = min(width, max(1, area.Width)), min(height, max(1, area.Height))
	position := mygo.Point{
		X: clamp(cursor.X+12, area.X, area.X+area.Width-width),
		Y: clamp(cursor.Y+12, area.Y, area.Y+area.Height-height),
	}
	var pin *mygo.Window
	title := "浮岛截图预览"
	if pinned {
		title = "浮岛贴图"
	}
	pin = mygo.NewWindow(mygo.WindowOptions{
		Title: title, Position: &position, Width: width, Height: height,
		MinWidth: 280, MinHeight: 100, AlwaysOnTop: pinned, Frameless: true,
		Content: ui.View(func() {
			status := ui.NewSignal("")
			onTop := ui.NewSignal(pinned)
			copyCapture := func() {
				if bitmap != nil {
					if err := mygo.Clipboard.WriteImage(data); err != nil {
						status.Set("复制失败")
						return
					}
				} else {
					mygo.Clipboard.WriteText(content)
				}
				status.Set("已复制")
			}
			ui.Shortcut(0, ui.KeyEscape, func() { pin.Close() })
			ui.Shortcut(ui.Ctrl, ui.KeyC, copyCapture)
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(6), s.Gap(6),
				s.Background(shellColor), s.BorderColor(edgeColor), s.BorderWidth(1)).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
					ui.Box().Style(s.Grow(1), s.Height(30)).DragWindow().Children(func() {
						ui.Text("预览").Style(s.Padding(5), s.TextColor(mutedColor), s.FontSize(12))
					})
					ui.Button("复制").Style(buttonBase).OnClick(copyCapture)
					if bitmap != nil {
						ui.Button("保存").Style(buttonBase).OnClick(func() {
							saveClipboardPNG(pin, data, status.Set)
						})
					}
					ui.Button(func() string {
						if onTop.Get() {
							return "取消置顶"
						}
						return "贴图"
					}).Style(buttonBase).OnClick(func() {
						next := !onTop.Peek()
						pin.SetAlwaysOnTop(next)
						onTop.Set(next)
					})
					ui.Button("关闭").Style(buttonBase).OnClick(func() { pin.Close() })
				})
				if bitmap != nil {
					ui.Image(bitmap).Fit(ui.Contain).Style(s.Width(s.Fill), s.Grow(1)).
						Label("截图预览")
				} else {
					ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Padding(6)).Children(func() {
						ui.Text(content).Style(s.TextColor(textColor))
					})
				}
				ui.Show(func() bool { return status.Get() != "" }, func() {
					ui.Text(status).Style(s.TextColor(mutedColor), s.FontSize(12))
				})
			})
		}),
	})
	return nil
}

func saveClipboardPNG(parent *mygo.Window, data []byte, report func(string)) {
	if len(data) == 0 {
		report("剪贴板里没有图片")
		return
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent: parent, Title: "保存截图",
		DefaultPath: "浮岛-" + time.Now().Format("20060102-150405") + ".png",
		Filters:     []mygo.FileFilter{{Name: "PNG 图片", Extensions: []string{"png"}}},
	})
	if err != nil {
		report("无法打开保存窗口")
		return
	}
	if path == "" {
		return
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		report("保存失败，请检查目标位置")
		return
	}
	report("已保存")
}
