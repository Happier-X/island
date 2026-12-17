package main

import (
	"fmt"
	"log"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	historyWindow  *mygo.Window
	refreshHistory func()
)

func recordScreenshot(data []byte) {
	store, err := newHistoryStore()
	if err == nil {
		err = store.add(data)
	}
	if err != nil {
		log.Print(err)
	}
}

func openScreenshotHistory() error {
	if historyWindow != nil {
		if refreshHistory != nil {
			refreshHistory()
		}
		historyWindow.Focus()
		return nil
	}
	store, err := newHistoryStore()
	if err != nil {
		return err
	}
	entries, err := store.entries()
	if err != nil {
		return err
	}
	enabled, err := store.enabled()
	if err != nil {
		return err
	}
	historyWindow = mygo.NewWindow(mygo.WindowOptions{
		Title: "浮岛截图历史", Width: 780, Height: 520, MinWidth: 620, MinHeight: 360,
		Content: ui.View(func() {
			historyView(store, entries, enabled)
		}),
	})
	historyWindow.OnClosed(func() {
		historyWindow = nil
		refreshHistory = nil
	})
	return nil
}

func historyView(store historyStore, initial []historyEntry, recording bool) {
	entries := ui.NewSignalFunc(initial, nil)
	selected := ui.NewSignal("")
	preview := ui.NewSignal[ui.ImageSource](nil)
	enabled := ui.NewSignal(recording)
	status := ui.NewSignal("")
	var data []byte
	selectEntry := func(name string) {
		selected.Set(name)
		data = nil
		preview.Set(nil)
		status.Set("")
		if name == "" {
			return
		}
		raw, err := store.load(name)
		if err == nil {
			var bitmap *ui.Bitmap
			bitmap, err = ui.DecodeBitmapScaled(raw, 1000)
			if err == nil {
				data = raw
				preview.Set(bitmap)
				return
			}
		}
		log.Print(err)
		status.Set("无法读取这张截图")
	}
	refreshHistory = func() {
		updated, err := store.entries()
		if err != nil {
			status.Set("无法读取截图历史")
			return
		}
		entries.Set(updated)
		for _, entry := range updated {
			if entry.name == selected.Peek() {
				return
			}
		}
		if len(updated) > 0 {
			selectEntry(updated[0].name)
		} else {
			selectEntry("")
		}
	}
	if len(initial) > 0 {
		selectEntry(initial[0].name)
	}
	openSelected := func(pinned bool) {
		if len(data) > 0 {
			if err := showCapture(data, "", pinned, true); err != nil {
				log.Print(err)
				status.Set("无法打开这张截图")
			}
		}
	}
	ui.Shortcut(0, ui.KeyEscape, func() { historyWindow.Close() })
	ui.Shortcut(0, ui.KeyEnter, func() { openSelected(false) })
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(14), s.Gap(10), s.Background(shellColor)).
		Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.Text(func() string { return fmt.Sprintf("%d / %d 张", len(entries.Get()), historyMaxItems) }).
					Style(s.Grow(1), s.TextColor(mutedColor))
				ui.Button("刷新").Style(buttonBase).OnClick(refreshHistory)
				ui.Button(func() string {
					if enabled.Get() {
						return "暂停记录"
					}
					return "继续记录"
				}).Style(buttonBase).OnClick(func() {
					next := !enabled.Peek()
					if err := store.setEnabled(next); err != nil {
						status.Set("无法修改历史设置")
						return
					}
					enabled.Set(next)
					if next {
						status.Set("已继续记录")
					} else {
						status.Set("已暂停记录")
					}
				})
			})
			ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.Gap(12)).Children(func() {
				ui.ScrollView().Style(s.Width(170), s.Height(s.Fill), s.Gap(4)).Children(func() {
					ui.Dynamic(func() {
						for _, entry := range entries.Get() {
							ui.Button(entry.when.Local().Format("01-02  15:04:05")).
								Style(buttonBase, s.Width(s.Fill), s.BorderWidth(1), s.BorderColor(func() s.Color {
									if selected.Get() == entry.name {
										return accent
									}
									return buttonFill
								})).OnClick(func() { selectEntry(entry.name) })
						}
					})
				})
				ui.Column().Style(s.Grow(1), s.Height(s.Fill), s.Gap(8)).Children(func() {
					ui.Show(func() bool { return preview.Get() != nil }, func() {
						ui.Image(preview).Fit(ui.Contain).Style(s.Width(s.Fill), s.Grow(1), s.Background(buttonFill)).
							Label("历史截图预览")
						ui.Row().Style(s.Gap(6)).Children(func() {
							ui.Button("编辑").Style(buttonBase).OnClick(func() { openSelected(false) })
							ui.Button("贴图").Style(buttonBase).OnClick(func() { openSelected(true) })
							ui.Button("复制").Style(buttonBase).OnClick(func() {
								if err := mygo.Clipboard.WriteImage(data); err != nil {
									status.Set("复制失败")
								} else {
									status.Set("已复制")
								}
							})
							ui.Button("删除").Style(buttonBase).OnClick(func() {
								entry := selected.Peek()
								result, err := mygo.Dialog.Message(mygo.MessageOptions{
									Parent: historyWindow, Type: mygo.MessageQuestion, Title: "删除历史截图",
									Message: "删除所选历史截图？", Buttons: []string{"取消", "删除"},
									DestructiveButtons: []int{1},
								})
								if err == nil && result.Button == 1 {
									if err := store.remove(entry); err != nil {
										status.Set("删除失败")
										return
									}
									refreshHistory()
								}
							})
						})
					}, func() {
						ui.Text("暂无可预览的截图").Style(s.TextColor(mutedColor), s.Padding(8))
					})
				})
			})
			ui.Text(status).Style(s.TextColor(mutedColor), s.FontSize(12))
		})
}
