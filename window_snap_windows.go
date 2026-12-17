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
	mapWindowPoints  = user32.NewProc("MapWindowPoints")
	childWindowAt    = user32.NewProc("ChildWindowFromPointEx")
	dwmAttribute     = syscall.NewLazyDLL("dwmapi.dll").NewProc("DwmGetWindowAttribute")

	// Screenshots begin on the MyGo UI thread. Keep one synchronous callback
	// for EnumWindows rather than allocating one on every screenshot.
	windowCollector func(uintptr)
	windowCallback  = syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		windowCollector(hwnd)
		return 1
	})
)

type windowTarget struct {
	handle uintptr
	rect   image.Rectangle
}

type captureTargets struct {
	origin  image.Point
	windows []windowTarget
}

func windowTargets(monitor screenRect) captureTargets {
	origin := image.Pt(int(monitor.left), int(monitor.top))
	area := image.Rect(int(monitor.left), int(monitor.top), int(monitor.right), int(monitor.bottom))
	shell, _, _ := getShellWindow.Call()
	desktop, _, _ := getDesktopWindow.Call()
	targets := captureTargets{origin: origin}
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
			targets.windows = append(targets.windows, windowTarget{handle: hwnd, rect: rect.Sub(origin)})
		}
	}
	defer func() { windowCollector = nil }()
	enumTopWindows.Call(windowCallback, 0)
	return targets
}

func (targets captureTargets) at(point image.Point, depth int) image.Rectangle {
	for _, target := range targets.windows {
		if point.In(target.rect) {
			return target.childAt(point.Add(targets.origin), targets.origin, depth)
		}
	}
	return image.Rectangle{}
}

func (target windowTarget) childAt(screen, origin image.Point, depth int) image.Rectangle {
	const skipInvisibleOrTransparent = 0x0001 | 0x0004
	for level := 0; level < 16 && depth > 0 && target.handle != 0; level++ {
		client := struct{ x, y int32 }{int32(screen.X), int32(screen.Y)}
		mapWindowPoints.Call(0, target.handle, uintptr(unsafe.Pointer(&client)), 1)
		var child uintptr
		if unsafe.Sizeof(uintptr(0)) == 8 {
			packed := uint64(uint32(client.x)) | uint64(uint32(client.y))<<32
			child, _, _ = childWindowAt.Call(target.handle, uintptr(packed), skipInvisibleOrTransparent)
		} else {
			child, _, _ = childWindowAt.Call(target.handle, uintptr(client.x), uintptr(client.y), skipInvisibleOrTransparent)
		}
		if child == 0 || child == target.handle {
			break
		}
		var bounds screenRect
		if ok, _, _ := getWindowRect.Call(child, uintptr(unsafe.Pointer(&bounds))); ok == 0 {
			break
		}
		rect := image.Rect(int(bounds.left), int(bounds.top), int(bounds.right), int(bounds.bottom)).
			Sub(origin).Intersect(target.rect)
		if !screen.Sub(origin).In(rect) {
			break
		}
		if rect != target.rect {
			depth--
		}
		target = windowTarget{handle: child, rect: rect}
	}
	return target.rect
}
