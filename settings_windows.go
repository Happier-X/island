package main

import (
	"errors"
	"fmt"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func applySettings(path string, next appSettings, history historyStore, recordHistory bool, bindings *shortcutBindings, setDoubleCtrl func(bool) error) error {
	if err := next.validate(); err != nil {
		return err
	}
	recorded, err := history.enabled()
	if err != nil {
		return err
	}
	priorKeys := bindings.active
	changedKeys := next.Shortcuts != localSettings.Shortcuts
	if changedKeys {
		if err := bindings.replace(next.Shortcuts); err != nil {
			return err
		}
	}
	rollbackKeys := func(err error) error {
		if changedKeys {
			return errors.Join(err, bindings.replace(priorKeys))
		}
		return err
	}
	changedDoubleCtrl := next.DoubleCtrlLauncher != localSettings.DoubleCtrlLauncher
	if changedDoubleCtrl {
		if err := setDoubleCtrl(next.DoubleCtrlLauncher); err != nil {
			return rollbackKeys(err)
		}
	}
	rollback := func(err error) error {
		if changedDoubleCtrl {
			err = errors.Join(err, setDoubleCtrl(localSettings.DoubleCtrlLauncher))
		}
		return rollbackKeys(err)
	}
	if recordHistory != recorded {
		if err := history.setEnabled(recordHistory); err != nil {
			return rollback(err)
		}
	}
	if err := writeSettings(path, next); err != nil {
		if recordHistory != recorded {
			err = errors.Join(err, history.setEnabled(recorded))
		}
		return rollback(err)
	}
	localSettings = next
	return nil
}

func settingsOpener(bindings *shortcutBindings, setDoubleCtrl func(bool) error, checkUpdate, updateSettingsChanged func()) func() error {
	var window *mygo.Window
	var resume func()
	return func() error {
		if window != nil {
			window.Focus()
			return nil
		}
		path, err := settingsPath()
		if err != nil {
			return err
		}
		history, err := newHistoryStore()
		if err != nil {
			return err
		}
		recording, err := history.enabled()
		if err != nil {
			return err
		}
		window = mygo.NewWindow(mygo.WindowOptions{
			Title: "浮岛设置", Width: 626, Height: 590, MinWidth: 480, MinHeight: 400,
			Content: ui.View(func() {
				var shortcuts [shortcutCount]*ui.Signal[ui.KeyShortcut]
				for i, raw := range localSettings.Shortcuts {
					key, _ := ui.ParseKeyShortcut(raw)
					shortcuts[i] = ui.NewSignal(key)
				}
				magnifier := ui.NewSignal(localSettings.Magnifier)
				windowSnap := ui.NewSignal(localSettings.WindowSnap)
				autoStitch := ui.NewSignal(localSettings.AutoStitch)
				pinOpacity := ui.NewSignal(localSettings.PinOpacity)
				autoSave := ui.NewSignal(localSettings.AutoSave)
				saveFolder := ui.NewSignal(localSettings.SaveFolder)
				saveFormat := ui.NewSignal(localSettings.SaveFormat)
				recordHistory := ui.NewSignal(recording)
				doubleCtrlLauncher := ui.NewSignal(localSettings.DoubleCtrlLauncher)
				autoUpdate := ui.NewSignal(localSettings.AutoUpdate)
				autoHide := ui.NewSignal(localSettings.AutoHide)
				mediaCapsule := ui.NewSignal(localSettings.MediaCapsule)
				systemNotices := ui.NewSignal(localSettings.SystemNotices)
				liveActivities := ui.NewSignal(localSettings.LiveActivities)
				status := ui.NewSignal("")
				suspend := func(on bool) {
					if on && resume == nil {
						keys := bindings.unbind()
						doubleCtrl.suspended = true
						doubleCtrl.taps = ctrlTaps{}
						resume = func() {
							doubleCtrl.suspended = false
							if err := bindings.bind(keys); err != nil {
								status.Set(err.Error())
							}
							resume = nil
						}
					} else if !on && resume != nil {
						resume()
					}
				}
				save := func() {
					suspend(false)
					next := appSettings{
						Magnifier: magnifier.Peek(), WindowSnap: windowSnap.Peek(), AutoStitch: autoStitch.Peek(),
						PinOpacity: pinOpacity.Peek(),
						AutoSave:   autoSave.Peek(), SaveFolder: saveFolder.Peek(), SaveFormat: saveFormat.Peek(),
						DoubleCtrlLauncher: doubleCtrlLauncher.Peek(),
						AutoUpdate:         autoUpdate.Peek(),
						AutoHide:           autoHide.Peek(),
						MediaCapsule:       mediaCapsule.Peek(),
						SystemNotices:      systemNotices.Peek(),
						LiveActivities:     liveActivities.Peek(),
					}
					for i, key := range shortcuts {
						next.Shortcuts[i] = key.Peek().Accelerator()
					}
					if err := applySettings(path, next, history, recordHistory.Peek(), bindings, setDoubleCtrl); err != nil {
						status.Set(err.Error())
						return
					}
					status.Set("设置已保存")
					updateSettingsChanged()
				}
				defaults := func() {
					value := defaultSettings()
					for i, raw := range value.Shortcuts {
						key, _ := ui.ParseKeyShortcut(raw)
						shortcuts[i].Set(key)
					}
					magnifier.Set(value.Magnifier)
					windowSnap.Set(value.WindowSnap)
					autoStitch.Set(value.AutoStitch)
					pinOpacity.Set(value.PinOpacity)
					autoSave.Set(value.AutoSave)
					saveFolder.Set(value.SaveFolder)
					saveFormat.Set(value.SaveFormat)
					recordHistory.Set(true)
					doubleCtrlLauncher.Set(value.DoubleCtrlLauncher)
					autoUpdate.Set(value.AutoUpdate)
					autoHide.Set(value.AutoHide)
					mediaCapsule.Set(value.MediaCapsule)
					systemNotices.Set(value.SystemNotices)
					liveActivities.Set(value.LiveActivities)
					status.Set("已填入默认值，点击保存后应用")
				}
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16), s.Gap(12), s.Background(shellColor)).
					Children(func() {
						ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Gap(12)).Children(func() {
							settingsHeading("全局快捷键")
							for i, label := range shortcutLabels {
								ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
									ui.Text(label).Style(s.Grow(1), s.TextColor(textColor))
									ui.ShortcutRecorder(shortcuts[i]).Label(label).Placeholder("未设置").
										OnRecording(suspend).Style(s.Width(186))
								})
							}
							ui.Switch(doubleCtrlLauncher, "双击 Ctrl 打开应用启动器").Style(s.TextColor(textColor))
							settingsHeading("截图与贴图")
							ui.Switch(windowSnap, "截图时预选窗口").Style(s.TextColor(textColor))
							ui.Switch(magnifier, "截图时显示放大镜").Style(s.TextColor(textColor))
							ui.Switch(autoStitch, "长截图默认自动采集").Style(s.TextColor(textColor))
							ui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
								ui.Text(func() string { return fmt.Sprintf("新贴图透明度 %.0f%%", pinOpacity.Get()*100) }).
									Style(s.TextColor(textColor))
								ui.Slider(pinOpacity, 0.3, 1).Label("新贴图透明度").Style(s.Width(170))
							})
							settingsHeading("截图保存")
							ui.Switch(autoSave, "截图复制或贴图后自动保存副本").Style(s.TextColor(textColor))
							defaultFolder, _ := screenshotFolder("")
							ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
								ui.TextInput(saveFolder).Placeholder(defaultFolder).Label("截图保存目录").
									Style(s.Grow(1))
								ui.Button("选择目录").Style(buttonBase).OnClick(func() {
									chosen, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
										Parent: window, Title: "选择截图保存目录", Directory: true,
										DefaultPath: saveFolder.Peek(),
									})
									if err != nil {
										status.Set("无法打开目录选择器")
									} else if len(chosen) > 0 {
										saveFolder.Set(chosen[0])
									}
								})
							})
							ui.Row().Style(s.Gap(6)).Children(func() {
								for _, option := range []struct{ label, value string }{{"PNG", "png"}, {"JPEG", "jpeg"}} {
									ui.Button(option.label).Style(buttonBase, s.BorderWidth(1), s.BorderColor(func() s.Color {
										if saveFormat.Get() == option.value {
											return accent
										}
										return buttonFill
									})).OnClick(func() { saveFormat.Set(option.value) })
								}
								ui.Text("Ctrl+Shift+S 快速保存").Style(s.TextColor(mutedColor), s.FontSize(12))
							})
							settingsHeading("通用")
							ui.Switch(recordHistory, "在本机保存截图历史").Style(s.TextColor(textColor))
							ui.Switch(autoHide, "空闲时自动收起浮岛").Style(s.TextColor(textColor))
							ui.Text("空闲 5 秒后自动隐藏，鼠标移到浮岛停靠位置可再次显示，也可使用「显示浮岛」快捷键。").
								Style(s.TextColor(mutedColor), s.FontSize(12))
							settingsHeading("灵动岛")
							ui.Switch(mediaCapsule, "显示媒体播放胶囊和控制按钮").Style(s.TextColor(textColor))
							ui.Switch(systemNotices, "显示音量、电源和网络状态提示").Style(s.TextColor(textColor))
							ui.Switch(liveActivities, "显示实时活动与录制进度").Style(s.TextColor(textColor))
							settingsHeading("应用更新")
							ui.Switch(autoUpdate, "自动下载并在空闲时安装更新").Style(s.TextColor(textColor))
							ui.Button("检查更新").Style(buttonBase).OnClick(checkUpdate)
						})
						ui.Text(status).Style(s.TextColor(mutedColor), s.FontSize(12))
						ui.Row().Style(s.Gap(8)).Children(func() {
							ui.Button("恢复默认值").Style(buttonBase).OnClick(defaults)
							ui.Box().Style(s.Grow(1))
							ui.Button("关闭").Style(buttonBase).OnClick(func() { window.Close() })
							ui.Button("保存设置").Style(buttonBase, s.Background(accent), s.TextColor(shellColor)).OnClick(save)
						})
					})
			}),
		})
		window.OnClosed(func() {
			if resume != nil {
				resume()
			}
			window = nil
		})
		return nil
	}
}

func settingsHeading(title string) {
	ui.Text(title).Style(s.TextColor(accent), s.FontSize(15), s.FontWeight(s.Bold))
}
