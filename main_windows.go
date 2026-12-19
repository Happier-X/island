package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"log"

	"island/internal/update"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Set to "development" by the linker for local builds.
var buildMode = "release"

func islandBounds(expanded bool) mygo.Rectangle {
	width, height := 320, 38
	if expanded {
		width, height = 400, 440
	}
	area := mygo.Screen.PrimaryDisplay().WorkArea
	y := area.Y + 8
	if buildMode == "development" {
		y = area.Y + max(0, area.Height-height-8)
	}
	return mygo.Rectangle{
		X: area.X + max(0, (area.Width-width)/2),
		Y: y, Width: width, Height: height,
	}
}

func islandWakeZone(bounds, area mygo.Rectangle) mygo.Rectangle {
	width := min(bounds.Width, area.Width)
	x := bounds.X + (bounds.Width-width)/2
	bottom := min(area.Y+area.Height, bounds.Y+bounds.Height)
	top := area.Y
	if buildMode == "development" {
		top = max(area.Y, bounds.Y)
		bottom = area.Y + area.Height
	}
	return mygo.Rectangle{X: x, Y: top, Width: width, Height: max(0, bottom-top)}
}

func islandPointIn(point mygo.Point, bounds mygo.Rectangle) bool {
	return point.X >= bounds.X && point.X < bounds.X+bounds.Width &&
		point.Y >= bounds.Y && point.Y < bounds.Y+bounds.Height
}

func main() {
	if runUpdateHelper() {
		return
	}
	appName := "浮岛"
	if buildMode == "development" {
		appName = "浮岛（开发版）"
	}
	mygo.App.SetName(appName)
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	if buildMode == "release" {
		releaseMutex, err := update.HoldInstallerMutex()
		if err != nil {
			log.Print(err)
		} else {
			defer releaseMutex()
		}
	}
	if path, err := settingsPath(); err == nil {
		localSettings, err = readSettings(path)
		if err != nil {
			log.Print(err)
		}
	}

	var window *mygo.Window
	var picker screenshotPicker
	screenshot := func() error { return picker.open(window) }
	var expanded bool
	var island *islandController
	show := func() {
		if window != nil {
			island.Show()
			window.SetBounds(islandBounds(expanded))
			window.Show()
			window.Focus()
		}
	}
	mygo.App.OnSecondInstance(func([]string, string) { show() })
	mygo.App.WhenReady(func() {
		runTool := func(action func() error) {
			if err := action(); err != nil {
				log.Print(err)
				_, _ = mygo.Dialog.Message(mygo.MessageOptions{
					Parent: window, Title: appName, Message: err.Error(),
				})
			}
		}
		openLauncher := launcherOpener()
		setDoubleCtrl := func(enabled bool) error { return doubleCtrl.set(window.NativeHandle(), enabled, openLauncher) }
		bindings := &shortcutBindings{
			register: mygo.GlobalShortcut.Register, unregister: mygo.GlobalShortcut.Unregister,
			actions: [shortcutCount]func(){
				show, func() { runTool(screenshot) }, func() { runTool(pinClipboard) },
				func() { runTool(openScreenshotHistory) }, func() { runTool(reopenLastPin) }, openLauncher,
			},
		}
		var updater *appUpdater
		openSettings := settingsOpener(bindings, setDoubleCtrl, func() { updater.open() }, func() {
			updater.settingChanged()
			island.SettingsChanged()
		})
		monitor := startSystemMonitor()
		activityServer, err := startActivityServer(defaultActivities)
		if err != nil {
			log.Print(err)
		}
		mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
			monitor.close()
			activityServer.close()
		})
		bounds := islandBounds(false)
		window = mygo.NewWindow(mygo.WindowOptions{
			Title: appName, Position: &mygo.Point{X: bounds.X, Y: bounds.Y},
			Width: bounds.Width, Height: bounds.Height,
			Frameless: true, Transparent: true, AlwaysOnTop: true, SkipTaskbar: true,
			DisableResize: true, DisableShadow: true,
			Content: ui.View(func() {
				island = islandView(func() *mygo.Window { return window }, screenshot, func() { runTool(openSettings) }, openLauncher, islandHooks{
					resize: func(open bool) {
						expanded = open
						if window != nil {
							window.SetBounds(islandBounds(expanded))
						}
					},
					setShown: func(visible bool) {
						if window == nil {
							return
						}
						if visible {
							window.ShowInactive()
						} else {
							window.Hide()
						}
					},
					wakePoint: func() bool {
						zone := islandWakeZone(islandBounds(false), mygo.Screen.PrimaryDisplay().WorkArea)
						return islandPointIn(mygo.Screen.CursorScreenPoint(), zone)
					},
					canWake: func() bool {
						return picker.window == nil && picker.finishLong == nil && picker.stopRecording == nil
					},
					monitor:    monitor,
					activities: defaultActivities,
					runOnMain:  mygo.RunOnMain,
				})
			}),
		})
		window.OnBlur(func() { island.Collapse() })
		window.OnHide(func() { island.WindowHidden() })
		window.OnShow(func() { island.WindowShown() })
		window.OnClosed(func() { mygo.App.Quit() })
		updater = startAppUpdater(window, func() bool {
			return expanded || focusTimerRunning || picker.window != nil || picker.finishLong != nil ||
				picker.stopRecording != nil || len(mygo.Windows()) > 1 || defaultActivities.hasRunning()
		})
		screenshotItem := &mygo.MenuItem{Label: "截图", Click: func(*mygo.MenuItem, *mygo.Window) { runTool(screenshot) }}
		tray, err := mygo.NewTray(mygo.TrayOptions{
			Icon: trayIcon(false), ToolTip: appName,
			Menu: mygo.NewMenu([]*mygo.MenuItem{
				{Label: "显示浮岛", Click: func(*mygo.MenuItem, *mygo.Window) { show() }},
				{Label: "隐藏浮岛", Click: func(*mygo.MenuItem, *mygo.Window) { island.Hide() }},
				screenshotItem,
				{Label: "贴剪贴板", Click: func(*mygo.MenuItem, *mygo.Window) { runTool(pinClipboard) }},
				{Label: "恢复上次关闭的贴图", Click: func(*mygo.MenuItem, *mygo.Window) { runTool(reopenLastPin) }},
				{Label: "解除贴图鼠标穿透", Click: func(*mygo.MenuItem, *mygo.Window) { unlockPins() }},
				{Label: "截图历史", Click: func(*mygo.MenuItem, *mygo.Window) { runTool(openScreenshotHistory) }},
				{Label: "应用启动器", Click: func(*mygo.MenuItem, *mygo.Window) { openLauncher() }},
				{Label: "设置", Click: func(*mygo.MenuItem, *mygo.Window) { runTool(openSettings) }},
				{Label: "检查更新", Click: func(*mygo.MenuItem, *mygo.Window) { updater.open() }},
				{Label: "退出", Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
			}),
		})
		if err != nil {
			log.Print(err)
		} else {
			picker.trayStatus = func(action captureAction) {
				label, tip := "截图", appName
				switch action {
				case gifCapture:
					label, tip = "停止 GIF 录制", appName+" · 正在录制 GIF"
				case mp4Capture:
					label, tip = "停止 MP4 录制", appName+" · 正在录制 MP4"
				case longCapture:
					label, tip = "完成长截图", appName+" · 正在采集长截图"
				}
				screenshotItem.SetLabel(label)
				tray.SetToolTip(tip)
				if err := tray.SetIcon(trayIcon(action == gifCapture || action == mp4Capture), false); err != nil {
					log.Print(err)
				}
			}
		}
		if err := bindings.bind(localSettings.Shortcuts); err != nil {
			log.Print(err)
		}
		if localSettings.DoubleCtrlLauncher {
			if err := setDoubleCtrl(true); err != nil {
				log.Print(err)
			}
		}
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func trayIcon(recording bool) []byte {
	icon := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	background := color.NRGBA{A: 255}
	accent := color.NRGBA{R: 195, G: 177, B: 255, A: 255}
	if buildMode == "development" {
		accent = color.NRGBA{R: 255, G: 192, B: 111, A: 255}
	}
	if recording {
		accent = color.NRGBA{R: 255, G: 75, B: 92, A: 255}
	}
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			dx, dy := x-clamp(x, 8, 23), y-16
			if dx*dx+dy*dy <= 56 {
				icon.SetNRGBA(x, y, background)
			}
			dx = x - 16
			if dx*dx+dy*dy <= 16 {
				icon.SetNRGBA(x, y, accent)
			}
		}
	}
	var data bytes.Buffer
	_ = png.Encode(&data, icon)
	return data.Bytes()
}

func clamp(value, low, high int) int {
	return min(max(value, low), high)
}
