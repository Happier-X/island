package main

import (
	"bytes"
	"errors"
	"fmt"
	"image/png"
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
		ui.Button("历史").Style(buttonBase).OnClick(func() {
			run(openScreenshotHistory, "无法打开截图历史")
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
	return showCapture(data, content, true, false)
}

func showCapture(data []byte, content string, pinned, trackHistory bool) error {
	if pinned {
		return showPin(pinSnapshot{data: data, text: content, history: trackHistory})
	}
	var document *markupDocument
	width, height := 360, 240
	if len(data) > 0 {
		original, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			return fmt.Errorf("无法读取图片：%w", err)
		}
		document = newMarkupDocument(original)
		w, h := original.Bounds().Dx(), original.Bounds().Dy()
		scale := min(1, 680/float64(w), 450/float64(h))
		width, height = max(680, int(float64(w)*scale)+12), max(330, int(float64(h)*scale)+145)
	}

	cursor := mygo.Screen.CursorScreenPoint()
	area := mygo.Screen.DisplayNearestPoint(cursor).WorkArea
	width, height = min(width, max(1, area.Width)), min(height, max(1, area.Height))
	position := mygo.Point{
		X: clamp(cursor.X+12, area.X, area.X+area.Width-width),
		Y: clamp(cursor.Y+12, area.Y, area.Y+area.Height-height),
	}
	var pin *mygo.Window
	minWidth, minHeight := 280, 100
	if document != nil {
		minWidth, minHeight = min(680, width), min(230, height)
	}
	pin = mygo.NewWindow(mygo.WindowOptions{
		Title: "浮岛截图预览", Position: &position, Width: width, Height: height,
		MinWidth: minWidth, MinHeight: minHeight, Frameless: true,
		Content: ui.View(func() {
			status := ui.NewSignal("")
			commitEdit := func() {}
			export := func() []byte {
				commitEdit()
				if document.applied == 0 {
					return data
				}
				edited, err := document.png()
				if err != nil {
					log.Print(err)
					status.Set("无法生成 PNG")
				}
				return edited
			}
			copyCapture := func() {
				if document != nil {
					edited := export()
					if len(edited) == 0 {
						return
					}
					if err := mygo.Clipboard.WriteImage(edited); err != nil {
						status.Set("复制失败")
						return
					}
					if trackHistory {
						if err := rememberScreenshotOutput(document.pixels, edited); err != nil {
							status.Set(err.Error())
							return
						}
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
					toolbarIconButton("copy", "复制").Tooltip("复制 (Ctrl+C)").OnClick(copyCapture)
					if document != nil {
						toolbarIconButton("save", "保存").OnClick(func() {
							if edited := export(); len(edited) > 0 {
								saveClipboardPNG(pin, edited, func(message string) {
									if trackHistory && message == "已保存" {
										recordScreenshot(edited)
									}
									status.Set(message)
								})
							}
						})
						toolbarIconButton("ocr", "文字识别").OnClick(func() {
							if edited := export(); len(edited) > 0 {
								showOCR(edited)
							}
						})
					}
					toolbarIconButton("pin", "贴图").OnClick(func() {
						var edited []byte
						if document != nil {
							edited = export()
							if len(edited) == 0 {
								return
							}
						}
						if err := showPin(pinSnapshot{data: edited, text: content, history: trackHistory}); err != nil {
							log.Print(err)
							status.Set("无法贴图")
							return
						}
						if trackHistory && len(edited) > 0 {
							if err := rememberScreenshotOutput(document.pixels, edited); err != nil {
								_, _ = mygo.Dialog.Message(mygo.MessageOptions{Parent: pin, Title: "浮岛截图", Message: err.Error()})
							}
						}
						pin.Close()
					})
					toolbarIconButton("close", "关闭").Tooltip("关闭 (Esc)").OnClick(func() {
						commitEdit()
						pin.Close()
					})
				})
				if document != nil {
					commitEdit = editorView(document, func() *mygo.Window { return pin }, status)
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
