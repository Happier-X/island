package main

import (
	"fmt"
	"image"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

var (
	createFontW           = gdi32.NewProc("CreateFontW")
	createDIBSection      = gdi32.NewProc("CreateDIBSection")
	setBkMode             = gdi32.NewProc("SetBkMode")
	setTextColor          = gdi32.NewProc("SetTextColor")
	textOutW              = gdi32.NewProc("TextOutW")
	getTextExtentPoint32W = gdi32.NewProc("GetTextExtentPoint32W")
)

type dibBitmapInfo struct {
	header bitmapInfoHeader
	colors [1]uint32
}

type textSize struct {
	width, height int32
}

func renderTextMask(text string, fontSize int) (*image.Alpha, error) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = strings.TrimRight(text, "\n")
	if strings.TrimSpace(text) == "" {
		return nil, nil
	}
	fontSize = clamp(fontSize, 8, 256)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	desktop, _, err := getDesktopDC.Call(0)
	if desktop == 0 {
		return nil, fmt.Errorf("打开文字渲染设备上下文：%w", err)
	}
	defer releaseDesktopDC.Call(0, desktop)
	memory, _, err := createCompatibleDC.Call(desktop)
	if memory == 0 {
		return nil, fmt.Errorf("创建文字渲染设备上下文：%w", err)
	}
	defer deleteDC.Call(memory)

	font, err := createTextFont(fontSize)
	if err != nil {
		return nil, err
	}
	defer deleteGDIObject.Call(font)
	previousFont, _, err := selectGDIObject.Call(memory, font)
	if previousFont == 0 || previousFont == ^uintptr(0) {
		return nil, fmt.Errorf("选择文字字体：%w", err)
	}
	defer selectGDIObject.Call(memory, previousFont)

	lines := strings.Split(text, "\n")
	_, lineHeight := measureTextLine(memory, "国Ag")
	if lineHeight <= 0 {
		lineHeight = int32(fontSize)
	}
	maxWidth := int32(0)
	for _, line := range lines {
		if line == "" {
			continue
		}
		width, _ := measureTextLine(memory, line)
		maxWidth = max(maxWidth, width)
	}

	const padding = 4
	width := int(maxWidth) + padding*2
	height := int(lineHeight)*len(lines) + padding*2
	if width > 8192 || height > 8192 {
		return nil, fmt.Errorf("文字标注过大")
	}
	info := dibBitmapInfo{header: bitmapInfoHeader{
		size: uint32(unsafe.Sizeof(bitmapInfoHeader{})), width: int32(width), height: int32(-height),
		planes: 1, bits: 32,
	}}
	var bits unsafe.Pointer
	bitmap, _, err := createDIBSection.Call(memory, uintptr(unsafe.Pointer(&info)), 0,
		uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bitmap == 0 || bits == nil {
		return nil, fmt.Errorf("创建文字位图：%w", err)
	}
	defer deleteGDIObject.Call(bitmap)
	previousBitmap, _, err := selectGDIObject.Call(memory, bitmap)
	if previousBitmap == 0 || previousBitmap == ^uintptr(0) {
		return nil, fmt.Errorf("选择文字位图：%w", err)
	}
	defer selectGDIObject.Call(memory, previousBitmap)

	setBkMode.Call(memory, 1)
	setTextColor.Call(memory, 0x00FFFFFF)
	for i, line := range lines {
		if line == "" {
			continue
		}
		encoded, err := syscall.UTF16FromString(line)
		if err != nil {
			continue
		}
		textOutW.Call(memory, uintptr(padding), uintptr(padding+int(int32(i)*lineHeight)),
			uintptr(unsafe.Pointer(&encoded[0])), uintptr(len(encoded)-1))
	}

	pixels := unsafe.Slice((*byte)(bits), width*height*4)
	mask := image.NewAlpha(image.Rect(0, 0, width, height))
	for i := range mask.Pix {
		offset := i * 4
		mask.Pix[i] = max(pixels[offset], max(pixels[offset+1], pixels[offset+2]))
	}
	return mask, nil
}

func createTextFont(fontSize int) (uintptr, error) {
	height := uintptr(uint32(-int32(fontSize)))
	for _, name := range []string{"Microsoft YaHei UI", "Microsoft YaHei"} {
		face, err := syscall.UTF16PtrFromString(name)
		if err != nil {
			continue
		}
		font, _, err := createFontW.Call(height, 0, 0, 0, 600, 0, 0, 0, 1, 0, 0, 4, 0,
			uintptr(unsafe.Pointer(face)))
		if font != 0 {
			return font, nil
		}
	}
	return 0, fmt.Errorf("创建文字字体失败")
}

func measureTextLine(hdc uintptr, text string) (int32, int32) {
	encoded, err := syscall.UTF16FromString(text)
	if err != nil || len(encoded) == 0 {
		return 0, 0
	}
	var size textSize
	getTextExtentPoint32W.Call(hdc, uintptr(unsafe.Pointer(&encoded[0])),
		uintptr(len(encoded)-1), uintptr(unsafe.Pointer(&size)))
	return size.width, size.height
}
