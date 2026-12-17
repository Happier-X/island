package main

import (
	"image"
	"syscall"
	"unsafe"
)

var (
	enumTopWindows   = user32.NewProc("EnumWindows")
	isWindowVisible  = user32.NewProc("IsWindowVisible")
	isWindowIconic   = user32.NewProc("IsIconic")
	getShellWindow   = user32.NewProc("GetShellWindow")
	getDesktopWindow = user32.NewProc("GetDesktopWindow")
	getWindowRect    = user32.NewProc("GetWindowRect")
	dwmAttribute     = syscall.NewLazyDLL("dwmapi.dll").NewProc("DwmGetWindowAttribute")

	// Screenshots begin on the MyGo UI thread. Keep one synchronous callback
	// for EnumWindows rather than allocating one on every screenshot.
	windowCollector func(uintptr)
	windowCallback  = syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		windowCollector(hwnd)
		return 1
	})
)

func windowTargets(monitor screenRect) []image.Rectangle {
	origin := image.Pt(int(monitor.left), int(monitor.top))
	area := image.Rect(int(monitor.left), int(monitor.top), int(monitor.right), int(monitor.bottom))
	shell, _, _ := getShellWindow.Call()
	desktop, _, _ := getDesktopWindow.Call()
	var targets []image.Rectangle
	windowCollector = func(hwnd uintptr) {
		if hwnd == shell || hwnd == desktop {
			return
		}
		if shown, _, _ := isWindowVisible.Call(hwnd); shown == 0 {
			return
		}
		if minimized, _, _ := isWindowIconic.Call(hwnd); minimized != 0 {
			return
		}
		const dwmCloaked, dwmFrameBounds = 14, 9
		var cloaked uint32
		hr, _, _ := dwmAttribute.Call(hwnd, dwmCloaked, uintptr(unsafe.Pointer(&cloaked)), unsafe.Sizeof(cloaked))
		if hr == 0 && cloaked != 0 {
			return
		}
		var bounds screenRect
		if hr, _, _ := dwmAttribute.Call(hwnd, dwmFrameBounds, uintptr(unsafe.Pointer(&bounds)), unsafe.Sizeof(bounds)); hr != 0 {
			if ok, _, _ := getWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&bounds))); ok == 0 {
				return
			}
		}
		rect := image.Rect(int(bounds.left), int(bounds.top), int(bounds.right), int(bounds.bottom)).Intersect(area)
		if rect.Dx() >= 16 && rect.Dy() >= 16 {
			targets = append(targets, rect.Sub(origin))
		}
	}
	defer func() { windowCollector = nil }()
	enumTopWindows.Call(windowCallback, 0)
	return targets
}

func windowAt(targets []image.Rectangle, point image.Point) image.Rectangle {
	for _, target := range targets {
		if point.In(target) {
			return target
		}
	}
	return image.Rectangle{}
}
