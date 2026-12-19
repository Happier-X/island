package main

import (
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

// Minimal Windows Runtime / COM helpers shared by the media, network and
// volume pollers. Everything runs on one dedicated OS thread in the monitor.

type winGUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

func winGUIDFromString(s string) winGUID {
	hex := func(s string) uint64 {
		var v uint64
		for _, c := range s {
			v <<= 4
			switch {
			case c >= '0' && c <= '9':
				v |= uint64(c - '0')
			case c >= 'a' && c <= 'f':
				v |= uint64(c-'a') + 10
			case c >= 'A' && c <= 'F':
				v |= uint64(c-'A') + 10
			}
		}
		return v
	}
	g := winGUID{Data1: uint32(hex(s[0:8])), Data2: uint16(hex(s[9:13])), Data3: uint16(hex(s[14:18]))}
	g.Data4[0], g.Data4[1] = byte(hex(s[19:21])), byte(hex(s[21:23]))
	for i := 0; i < 6; i++ {
		g.Data4[2+i] = byte(hex(s[24+2*i : 26+2*i]))
	}
	return g
}

var (
	combase = syscall.NewLazyDLL("combase.dll")
	ole32   = syscall.NewLazyDLL("ole32.dll")

	procRoInitialize             = combase.NewProc("RoInitialize")
	procRoUninitialize           = combase.NewProc("RoUninitialize")
	procRoGetActivationFactory   = combase.NewProc("RoGetActivationFactory")
	procWindowsCreateString      = combase.NewProc("WindowsCreateString")
	procWindowsDeleteString      = combase.NewProc("WindowsDeleteString")
	procWindowsGetStringRawValue = combase.NewProc("WindowsGetStringRawBuffer")
	procCoCreateInstance         = ole32.NewProc("CoCreateInstance")
)

var iidAsyncInfo = winGUIDFromString("00000036-0000-0000-c000-000000000046")

func winNative(addr uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&addr)) }

func winComFailed(hr uintptr) bool { return int32(uint32(hr)) < 0 }

//go:uintptrescapes
func winComCall(obj uintptr, index int, args ...uintptr) uintptr {
	vtbl := *(*uintptr)(winNative(obj))
	fn := *(*uintptr)(unsafe.Add(winNative(vtbl), index*int(unsafe.Sizeof(uintptr(0)))))
	var a [16]uintptr
	a[0] = obj
	n := copy(a[1:], args)
	r, _, _ := syscall.SyscallN(fn, a[:n+1]...)
	return r
}

func winComRelease(obj uintptr) {
	if obj != 0 {
		winComCall(obj, 2)
	}
}

func winComQueryInterface(obj uintptr, iid *winGUID) uintptr {
	if obj == 0 {
		return 0
	}
	var out uintptr
	if winComFailed(winComCall(obj, 0, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out)))) {
		return 0
	}
	return out
}

func winHString(s string) uintptr {
	if s == "" {
		return 0
	}
	units := utf16.Encode([]rune(s))
	var h uintptr
	if r, _, _ := procWindowsCreateString.Call(uintptr(unsafe.Pointer(&units[0])), uintptr(len(units)), uintptr(unsafe.Pointer(&h))); winComFailed(r) {
		return 0
	}
	return h
}

func winDeleteHString(h uintptr) {
	if h != 0 {
		procWindowsDeleteString.Call(h)
	}
}

func winWithHString(s string, fn func(uintptr)) {
	h := winHString(s)
	defer winDeleteHString(h)
	fn(h)
}

func winActivationFactory(class string, iid *winGUID) uintptr {
	var factory uintptr
	winWithHString(class, func(h uintptr) {
		r, _, _ := procRoGetActivationFactory.Call(h, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&factory)))
		if winComFailed(r) {
			factory = 0
		}
	})
	return factory
}

func winReadHString(obj uintptr, slot int) string {
	if obj == 0 {
		return ""
	}
	var h uintptr
	if winComFailed(winComCall(obj, slot, uintptr(unsafe.Pointer(&h)))) || h == 0 {
		return ""
	}
	defer winDeleteHString(h)
	var n uint32
	ptr, _, _ := procWindowsGetStringRawValue.Call(h, uintptr(unsafe.Pointer(&n)))
	if ptr == 0 || n == 0 {
		return ""
	}
	return string(utf16.Decode(unsafe.Slice((*uint16)(winNative(ptr)), int(n))))
}

// winWaitAsync waits for an IAsyncOperation and writes its result into out.
// It consumes the operation reference whether it succeeds or not.
func winWaitAsync(op uintptr, out uintptr) bool {
	if op == 0 {
		return false
	}
	defer winComRelease(op)
	info := winComQueryInterface(op, &iidAsyncInfo)
	if info == 0 {
		return false
	}
	defer winComRelease(info)
	deadline := time.Now().Add(2 * time.Second)
	for {
		var status int32
		if winComFailed(winComCall(info, 7, uintptr(unsafe.Pointer(&status)))) {
			return false
		}
		switch status {
		case 1: // Completed
			return !winComFailed(winComCall(op, 8, out))
		case 2, 3: // Canceled, Error
			return false
		}
		if time.Now().After(deadline) {
			winComCall(info, 9) // Cancel
			return false
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func winCallAsyncObject(obj uintptr, slot int) uintptr {
	if obj == 0 {
		return 0
	}
	var op uintptr
	if winComFailed(winComCall(obj, slot, uintptr(unsafe.Pointer(&op)))) {
		return 0
	}
	var result uintptr
	if !winWaitAsync(op, uintptr(unsafe.Pointer(&result))) {
		return 0
	}
	return result
}

func winCallAsyncBool(obj uintptr, slot int) bool {
	if obj == 0 {
		return false
	}
	var op uintptr
	if winComFailed(winComCall(obj, slot, uintptr(unsafe.Pointer(&op)))) {
		return false
	}
	var ok byte
	if !winWaitAsync(op, uintptr(unsafe.Pointer(&ok))) {
		return false
	}
	return ok != 0
}

func winBoolProp(obj uintptr, slot int) bool {
	if obj == 0 {
		return false
	}
	var value byte
	if winComFailed(winComCall(obj, slot, uintptr(unsafe.Pointer(&value)))) {
		return false
	}
	return value != 0
}
