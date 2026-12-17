package main

import (
	"fmt"
	"syscall"
	"time"
	"unsafe"
)

const (
	maxCtrlTap = 250 * time.Millisecond
	maxCtrlGap = 380 * time.Millisecond
)

type ctrlTaps struct {
	pressed time.Time
	firstUp time.Time
	key     uint16
	paired  bool
}

func (t *ctrlTaps) input(key uint16, release, blocked bool, now time.Time) bool {
	if blocked || key != 0x11 && key != 0xA2 && key != 0xA3 {
		*t = ctrlTaps{}
		return false
	}
	if !release {
		if t.key != 0 {
			if t.key != key {
				*t = ctrlTaps{}
			}
			return false
		}
		t.key, t.pressed = key, now
		t.paired = !t.firstUp.IsZero() && now.Sub(t.firstUp) <= maxCtrlGap
		return false
	}
	if t.key != key || now.Sub(t.pressed) > maxCtrlTap {
		*t = ctrlTaps{}
		return false
	}
	paired := t.paired
	*t = ctrlTaps{}
	if !paired {
		t.firstUp = now
	}
	return paired
}

var (
	comctl32             = syscall.NewLazyDLL("comctl32.dll")
	setCtrlSubclass      = comctl32.NewProc("SetWindowSubclass")
	removeCtrlSubclass   = comctl32.NewProc("RemoveWindowSubclass")
	defaultCtrlSubclass  = comctl32.NewProc("DefSubclassProc")
	registerCtrlDevice   = user32.NewProc("RegisterRawInputDevices")
	readCtrlInput        = user32.NewProc("GetRawInputData")
	registerCtrlMessage  = user32.NewProc("RegisterWindowMessageW")
	postCtrlMessage      = user32.NewProc("PostMessageW")
	ctrlModifierState    = user32.NewProc("GetAsyncKeyState")
	doubleCtrl           doubleCtrlListener
	ctrlSubclassCallback uintptr
)

type doubleCtrlListener struct {
	window    uintptr
	message   uintptr
	taps      ctrlTaps
	open      func()
	suspended bool
}

type ctrlRawDevice struct {
	usagePage, usage uint16
	flags            uint32
	window           uintptr
}

type ctrlRawHeader struct {
	kind, size    uint32
	device, param uintptr
}

type ctrlRawKeyboard struct {
	header                         ctrlRawHeader
	makeCode, flags, reserved, key uint16
	message, extra                 uint32
}

func (d *doubleCtrlListener) set(window uintptr, enabled bool, open func()) error {
	if (d.window != 0) == enabled {
		return nil
	}
	if !enabled {
		if err := setCtrlRawDevice(0, 1); err != nil {
			return err
		}
		removeCtrlSubclass.Call(d.window, ctrlSubclassCallback, 1)
		*d = doubleCtrlListener{}
		return nil
	}
	if window == 0 {
		return fmt.Errorf("无法绑定双击 Ctrl：浮岛窗口尚未就绪")
	}
	if ctrlSubclassCallback == 0 {
		ctrlSubclassCallback = syscall.NewCallback(ctrlWindowProc)
	}
	name, _ := syscall.UTF16PtrFromString("Happier-X.Island.DoubleCtrl")
	event, _, err := registerCtrlMessage.Call(uintptr(unsafe.Pointer(name)))
	if event == 0 {
		return fmt.Errorf("无法创建双击 Ctrl 消息：%w", err)
	}
	if ok, _, err := setCtrlSubclass.Call(window, ctrlSubclassCallback, 1, 0); ok == 0 {
		return fmt.Errorf("无法绑定双击 Ctrl：%w", err)
	}
	if err := setCtrlRawDevice(window, 0x100); err != nil {
		removeCtrlSubclass.Call(window, ctrlSubclassCallback, 1)
		return err
	}
	*d = doubleCtrlListener{window: window, message: event, open: open}
	return nil
}

func setCtrlRawDevice(window uintptr, flags uint32) error {
	device := ctrlRawDevice{usagePage: 1, usage: 6, flags: flags, window: window}
	if ok, _, err := registerCtrlDevice.Call(uintptr(unsafe.Pointer(&device)), 1, unsafe.Sizeof(device)); ok == 0 {
		return fmt.Errorf("无法更新双击 Ctrl 监听：%w", err)
	}
	return nil
}

func ctrlWindowProc(window, message, wparam, lparam, _, _ uintptr) uintptr {
	if window == doubleCtrl.window {
		switch message {
		case doubleCtrl.message:
			if !doubleCtrl.suspended {
				doubleCtrl.open()
			}
			return 0
		case 0x00FF: // WM_INPUT
			if !doubleCtrl.suspended && doubleCtrl.read(lparam) {
				postCtrlMessage.Call(window, doubleCtrl.message, 0, 0)
			}
		case 0x0082: // WM_NCDESTROY
			_ = doubleCtrl.set(window, false, nil)
		}
	}
	result, _, _ := defaultCtrlSubclass.Call(window, message, wparam, lparam)
	return result
}

func (d *doubleCtrlListener) read(handle uintptr) bool {
	var input ctrlRawKeyboard
	size := uint32(unsafe.Sizeof(input))
	read, _, _ := readCtrlInput.Call(handle, 0x10000003, uintptr(unsafe.Pointer(&input)),
		uintptr(unsafe.Pointer(&size)), unsafe.Sizeof(input.header))
	if read != unsafe.Sizeof(input) || input.header.kind != 1 {
		return false
	}
	key := input.key
	if key == 0x11 {
		key = 0xA2
		if input.flags&2 != 0 {
			key = 0xA3
		}
	}
	if key != 0xA2 && key != 0xA3 {
		d.taps = ctrlTaps{}
		return false
	}
	blocked := false
	for _, modifier := range []uintptr{0x10, 0x12, 0x5B, 0x5C} {
		state, _, _ := ctrlModifierState.Call(modifier)
		blocked = blocked || state&0x8000 != 0
	}
	return d.taps.input(key, input.flags&1 != 0, blocked, time.Now())
}
