package main

import (
	"fmt"
	"image"
	"runtime"
	"syscall"
	"unsafe"
)

var (
	user32             = syscall.NewLazyDLL("user32.dll")
	gdi32              = syscall.NewLazyDLL("gdi32.dll")
	flushDesktop       = syscall.NewLazyDLL("dwmapi.dll").NewProc("DwmFlush")
	monitorInfo        = user32.NewProc("GetMonitorInfoW")
	getDesktopDC       = user32.NewProc("GetDC")
	releaseDesktopDC   = user32.NewProc("ReleaseDC")
	createCompatibleDC = gdi32.NewProc("CreateCompatibleDC")
	deleteDC           = gdi32.NewProc("DeleteDC")
	createScreenBitmap = gdi32.NewProc("CreateCompatibleBitmap")
	selectGDIObject    = gdi32.NewProc("SelectObject")
	deleteGDIObject    = gdi32.NewProc("DeleteObject")
	copyScreenPixels   = gdi32.NewProc("BitBlt")
	readScreenBitmap   = gdi32.NewProc("GetDIBits")
)

type screenRect struct{ left, top, right, bottom int32 }

type screenMonitorInfo struct {
	size          uint32
	monitor, work screenRect
	flags         uint32
}

type bitmapInfoHeader struct {
	size               uint32
	width, height      int32
	planes, bits       uint16
	compression, bytes uint32
	xDensity, yDensity int32
	colors, important  uint32
}

func captureMonitor(handle uintptr) (*image.RGBA, error) {
	return captureMonitorRegion(handle, nil)
}

func captureMonitorRegion(handle uintptr, region *image.Rectangle) (*image.RGBA, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	bounds, err := physicalMonitorBounds(handle)
	if err != nil {
		return nil, err
	}
	return captureDesktopRect(bounds, region)
}

func physicalMonitorBounds(handle uintptr) (screenRect, error) {
	info := screenMonitorInfo{size: uint32(unsafe.Sizeof(screenMonitorInfo{}))}
	if ok, _, err := monitorInfo.Call(handle, uintptr(unsafe.Pointer(&info))); ok == 0 {
		return screenRect{}, fmt.Errorf("读取显示器尺寸：%w", err)
	}
	return info.monitor, nil
}

func captureDesktopRect(bounds screenRect, region *image.Rectangle) (*image.RGBA, error) {
	if region != nil {
		monitorSize := image.Rect(0, 0, int(bounds.right-bounds.left), int(bounds.bottom-bounds.top))
		if region.Empty() || !region.In(monitorSize) {
			return nil, fmt.Errorf("显示器尺寸已变化，所选区域不可用")
		}
		bounds.right, bounds.bottom = bounds.left+int32(region.Max.X), bounds.top+int32(region.Max.Y)
		bounds.left, bounds.top = bounds.left+int32(region.Min.X), bounds.top+int32(region.Min.Y)
	}
	width, height := bounds.right-bounds.left, bounds.bottom-bounds.top
	if width <= 0 || height <= 0 {
		return nil, fmt.Errorf("显示器尺寸无效：%d × %d", width, height)
	}
	desktop, _, err := getDesktopDC.Call(0)
	if desktop == 0 {
		return nil, fmt.Errorf("打开桌面设备上下文：%w", err)
	}
	defer releaseDesktopDC.Call(0, desktop)

	memory, _, err := createCompatibleDC.Call(desktop)
	if memory == 0 {
		return nil, fmt.Errorf("创建截图设备上下文：%w", err)
	}
	defer deleteDC.Call(memory)

	bitmap, _, err := createScreenBitmap.Call(desktop, uintptr(width), uintptr(height))
	if bitmap == 0 {
		return nil, fmt.Errorf("创建截图位图：%w", err)
	}
	defer deleteGDIObject.Call(bitmap)
	previous, _, err := selectGDIObject.Call(memory, bitmap)
	if previous == 0 || previous == ^uintptr(0) {
		return nil, fmt.Errorf("选中截图位图：%w", err)
	}
	const sourceCopyWithLayers = 0x40CC0020
	ok, _, err := copyScreenPixels.Call(memory, 0, 0, uintptr(width), uintptr(height),
		desktop, uintptr(bounds.left), uintptr(bounds.top), sourceCopyWithLayers)
	selectGDIObject.Call(memory, previous)
	if ok == 0 {
		return nil, fmt.Errorf("读取桌面像素：%w", err)
	}

	img := image.NewRGBA(image.Rect(0, 0, int(width), int(height)))
	header := bitmapInfoHeader{
		size: uint32(unsafe.Sizeof(bitmapInfoHeader{})), width: width, height: -height, planes: 1, bits: 32,
	}
	rows, _, err := readScreenBitmap.Call(memory, bitmap, 0, uintptr(height),
		uintptr(unsafe.Pointer(&img.Pix[0])), uintptr(unsafe.Pointer(&header)), 0)
	if rows != uintptr(height) {
		return nil, fmt.Errorf("转换截图像素：%w", err)
	}
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+2], img.Pix[i+3] = img.Pix[i+2], img.Pix[i], 255
	}
	return img, nil
}
