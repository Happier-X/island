package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Set to "development" by the linker for local builds.
var buildMode = "release"

func islandBounds(expanded bool) mygo.Rectangle {
	width, height := 224, 38
	if expanded {
		width, height = 374, 328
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

func main() {
	appName, shortcut, snipShortcut := "浮岛", "CmdOrCtrl+Alt+I", "CmdOrCtrl+Alt+S"
	pinShortcut := "CmdOrCtrl+Alt+T"
	historyShortcut := "CmdOrCtrl+Alt+H"
	reopenPinShortcut := "CmdOrCtrl+Alt+R"
	if buildMode == "development" {
		appName, shortcut = "浮岛（开发版）", "CmdOrCtrl+Alt+Shift+I"
		snipShortcut = "CmdOrCtrl+Alt+Shift+S"
		pinShortcut = "CmdOrCtrl+Alt+Shift+T"
		historyShortcut = "CmdOrCtrl+Alt+Shift+H"
		reopenPinShortcut = "CmdOrCtrl+Alt+Shift+R"
	}
	mygo.App.SetName(appName)
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}

	var window *mygo.Window
	var picker screenshotPicker
	screenshot := func() error { return picker.open(window) }
	var expanded bool
	show := func() {
		if window != nil {
			window.SetBounds(islandBounds(expanded))
			window.Show()
			window.Focus()
		}
	}
	mygo.App.OnSecondInstance(func([]string, string) { show() })
	mygo.App.WhenReady(func() {
		bounds := islandBounds(false)
		window = mygo.NewWindow(mygo.WindowOptions{
			Title: appName, Position: &mygo.Point{X: bounds.X, Y: bounds.Y},
			Width: bounds.Width, Height: bounds.Height,
			Frameless: true, Transparent: true, AlwaysOnTop: true, SkipTaskbar: true,
			DisableResize: true, DisableShadow: true,
			Content: ui.View(func() {
				islandView(func() *mygo.Window { return window }, screenshot, func(open bool) {
					expanded = open
					window.SetBounds(islandBounds(expanded))
				})
			}),
		})
		window.OnClosed(func() { mygo.App.Quit() })
		runTool := func(action func() error) {
			if err := action(); err != nil {
				log.Print(err)
				_, _ = mygo.Dialog.Message(mygo.MessageOptions{
					Parent: window, Title: appName, Message: err.Error(),
				})
			}
		}
		screenshotItem := &mygo.MenuItem{Label: "截图", Click: func(*mygo.MenuItem, *mygo.Window) { runTool(screenshot) }}
		tray, err := mygo.NewTray(mygo.TrayOptions{
			Icon: trayIcon(false), ToolTip: appName,
			Menu: mygo.NewMenu([]*mygo.MenuItem{
				{Label: "显示浮岛", Click: func(*mygo.MenuItem, *mygo.Window) { show() }},
				{Label: "隐藏浮岛", Click: func(*mygo.MenuItem, *mygo.Window) { window.Hide() }},
				screenshotItem,
				{Label: "贴剪贴板", Click: func(*mygo.MenuItem, *mygo.Window) { runTool(pinClipboard) }},
				{Label: "恢复上次关闭的贴图", Click: func(*mygo.MenuItem, *mygo.Window) { runTool(reopenLastPin) }},
				{Label: "解除贴图鼠标穿透", Click: func(*mygo.MenuItem, *mygo.Window) { unlockPins() }},
				{Label: "截图历史", Click: func(*mygo.MenuItem, *mygo.Window) { runTool(openScreenshotHistory) }},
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
				case longCapture:
					label, tip = "完成长截图", appName+" · 正在采集长截图"
				}
				screenshotItem.SetLabel(label)
				tray.SetToolTip(tip)
				if err := tray.SetIcon(trayIcon(action == gifCapture), false); err != nil {
					log.Print(err)
				}
			}
		}
		if err := mygo.GlobalShortcut.Register(shortcut, show); err != nil {
			log.Print(err)
		}
		if err := mygo.GlobalShortcut.Register(snipShortcut, func() { runTool(screenshot) }); err != nil {
			log.Print(err)
		}
		if err := mygo.GlobalShortcut.Register(pinShortcut, func() { runTool(pinClipboard) }); err != nil {
			log.Print(err)
		}
		if err := mygo.GlobalShortcut.Register(historyShortcut, func() { runTool(openScreenshotHistory) }); err != nil {
			log.Print(err)
		}
		if err := mygo.GlobalShortcut.Register(reopenPinShortcut, func() { runTool(reopenLastPin) }); err != nil {
			log.Print(err)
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
