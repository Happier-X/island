package main

import (
	"errors"
	"image"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"github.com/egoist/mygo/ui"
)

type launcherIconProvider interface {
	get(appID string) *ui.Bitmap
	request(appID string, done func())
}

var launchIconCache = newLauncherIconCache()

type launcherIconCache struct {
	mu      sync.Mutex
	icons   map[string]*ui.Bitmap
	failed  map[string]bool
	queued  map[string]bool
	pending map[string][]func()
	jobs    chan string
	once    sync.Once
}

func newLauncherIconCache() *launcherIconCache {
	return &launcherIconCache{
		icons:   make(map[string]*ui.Bitmap),
		failed:  make(map[string]bool),
		queued:  make(map[string]bool),
		pending: make(map[string][]func()),
		jobs:    make(chan string, 256),
	}
}

func (cache *launcherIconCache) start() {
	cache.once.Do(func() {
		for range 4 {
			go cache.worker()
		}
	})
}

func (cache *launcherIconCache) get(appID string) *ui.Bitmap {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	return cache.icons[appID]
}

func (cache *launcherIconCache) request(appID string, done func()) {
	cache.mu.Lock()
	if _, ok := cache.icons[appID]; ok || cache.failed[appID] {
		cache.mu.Unlock()
		return
	}
	if done != nil {
		cache.pending[appID] = append(cache.pending[appID], done)
	}
	if cache.queued[appID] {
		cache.mu.Unlock()
		return
	}
	cache.queued[appID] = true
	cache.mu.Unlock()
	cache.start()
	select {
	case cache.jobs <- appID:
	default:
		go func() { cache.jobs <- appID }()
	}
}

func (cache *launcherIconCache) worker() {
	runtime.LockOSThread()
	coInitializeProc.Call(0, 2)
	for appID := range cache.jobs {
		bitmap, err := loadLaunchIcon(appID)
		cache.mu.Lock()
		if err == nil && bitmap != nil {
			cache.icons[appID] = bitmap
		} else {
			cache.failed[appID] = true
		}
		callbacks := cache.pending[appID]
		delete(cache.pending, appID)
		delete(cache.queued, appID)
		cache.mu.Unlock()
		for _, done := range callbacks {
			done()
		}
	}
}

func loadLaunchIcon(appID string) (*ui.Bitmap, error) {
	img, err := extractLaunchIcon(appID)
	if err != nil {
		return nil, err
	}
	return ui.NewBitmap(img), nil
}

var (
	launchShell32 = syscall.NewLazyDLL("shell32.dll")
	launchUser32  = syscall.NewLazyDLL("user32.dll")
	launchGDI32   = syscall.NewLazyDLL("gdi32.dll")
	launchOle32   = syscall.NewLazyDLL("ole32.dll")

	shParseDisplayNameProc = launchShell32.NewProc("SHParseDisplayName")
	shGetFileInfoProc      = launchShell32.NewProc("SHGetFileInfoW")
	coInitializeProc       = launchOle32.NewProc("CoInitializeEx")
	coTaskMemFreeProc      = launchOle32.NewProc("CoTaskMemFree")
	getIconInfoProc        = launchUser32.NewProc("GetIconInfo")
	destroyIconProc        = launchUser32.NewProc("DestroyIcon")
	getDCProc              = launchUser32.NewProc("GetDC")
	releaseDCProc          = launchUser32.NewProc("ReleaseDC")
	getObjectProc          = launchGDI32.NewProc("GetObjectW")
	getDIBitsProc          = launchGDI32.NewProc("GetDIBits")
	deleteObjectProc       = launchGDI32.NewProc("DeleteObject")
)

const (
	shgfiIcon = 0x100
	shgfiPIDL = 0x008
)

type launchShFileInfo struct {
	icon        uintptr
	iconIndex   int32
	attributes  uint32
	displayName [260]uint16
	typeName    [80]uint16
}

type launchIconInfo struct {
	isIcon   int32
	xHotspot uint32
	yHotspot uint32
	mask     uintptr
	color    uintptr
}

type launchBitmap struct {
	kind       int32
	width      int32
	height     int32
	widthBytes int32
	planes     uint16
	bitsPixel  uint16
	bits       uintptr
}

type launchBitmapInfoHeader struct {
	size          uint32
	width         int32
	height        int32
	planes        uint16
	bitCount      uint16
	compression   uint32
	sizeImage     uint32
	xPelsPerMeter int32
	yPelsPerMeter int32
	clrUsed       uint32
	clrImportant  uint32
}

type launchBitmapInfo struct {
	header launchBitmapInfoHeader
	colors [1]uint32
}

func extractLaunchIcon(appID string) (image.Image, error) {
	target, err := syscall.UTF16PtrFromString(`shell:AppsFolder\` + appID)
	if err != nil {
		return nil, err
	}
	var pidl uintptr
	var attributes uint32
	hr, _, _ := shParseDisplayNameProc.Call(uintptr(unsafe.Pointer(target)), 0,
		uintptr(unsafe.Pointer(&pidl)), 0, uintptr(unsafe.Pointer(&attributes)))
	if hr != 0 || pidl == 0 {
		return nil, errors.New("无法解析应用位置")
	}
	defer coTaskMemFreeProc.Call(pidl)

	var info launchShFileInfo
	result, _, _ := shGetFileInfoProc.Call(pidl, 0, uintptr(unsafe.Pointer(&info)), unsafe.Sizeof(info), shgfiPIDL|shgfiIcon)
	if result == 0 || info.icon == 0 {
		return nil, errors.New("无法读取应用图标")
	}
	defer destroyIconProc.Call(info.icon)

	var iconInfo launchIconInfo
	if ok, _, _ := getIconInfoProc.Call(info.icon, uintptr(unsafe.Pointer(&iconInfo))); ok == 0 {
		return nil, errors.New("无法解析应用图标")
	}
	if iconInfo.mask != 0 {
		defer deleteObjectProc.Call(iconInfo.mask)
	}
	if iconInfo.color == 0 {
		return nil, errors.New("应用图标没有颜色信息")
	}
	defer deleteObjectProc.Call(iconInfo.color)

	var bitmap launchBitmap
	if n, _, _ := getObjectProc.Call(iconInfo.color, unsafe.Sizeof(bitmap), uintptr(unsafe.Pointer(&bitmap))); n == 0 ||
		bitmap.width <= 0 || bitmap.height <= 0 {
		return nil, errors.New("应用图标尺寸无效")
	}
	width, height := int(bitmap.width), int(bitmap.height)
	pixels := make([]byte, width*height*4)
	header := launchBitmapInfo{}
	header.header.size = uint32(unsafe.Sizeof(header.header))
	header.header.width = int32(width)
	header.header.height = -int32(height)
	header.header.planes = 1
	header.header.bitCount = 32
	dc, _, _ := getDCProc.Call(0)
	lines, _, _ := getDIBitsProc.Call(dc, iconInfo.color, 0, uintptr(height),
		uintptr(unsafe.Pointer(&pixels[0])), uintptr(unsafe.Pointer(&header)), 0)
	releaseDCProc.Call(0, dc)
	if lines == 0 {
		return nil, errors.New("无法读取应用图标像素")
	}

	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	allTransparent := true
	for i := 0; i < width*height; i++ {
		b, g, r, a := pixels[i*4], pixels[i*4+1], pixels[i*4+2], pixels[i*4+3]
		if a != 0 {
			allTransparent = false
		}
		img.Pix[i*4] = r
		img.Pix[i*4+1] = g
		img.Pix[i*4+2] = b
		img.Pix[i*4+3] = a
	}
	if allTransparent {
		for i := 3; i < len(img.Pix); i += 4 {
			img.Pix[i] = 255
		}
	}
	return img, nil
}
