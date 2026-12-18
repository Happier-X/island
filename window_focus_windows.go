package main

import "syscall"

var (
	getForegroundWindow      = user32.NewProc("GetForegroundWindow")
	getWindowThreadProcessID = user32.NewProc("GetWindowThreadProcessId")
	attachThreadInput        = user32.NewProc("AttachThreadInput")
	bringWindowToTop         = user32.NewProc("BringWindowToTop")
	setForegroundWindow      = user32.NewProc("SetForegroundWindow")
	setFocus                 = user32.NewProc("SetFocus")
	switchToThisWindow       = user32.NewProc("SwitchToThisWindow")
	getCurrentThreadID       = syscall.NewLazyDLL("kernel32.dll").NewProc("GetCurrentThreadId")
)

// activateWindow brings hwnd to the foreground even when it was opened
// from a background raw-input or shortcut event. Windows ignores a plain
// SetForegroundWindow then, leaving the window visible but without the
// keyboard, so attaching to the foreground thread and falling back to
// SwitchToThisWindow makes the launcher accept typing right away.
func activateWindow(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	foreground, _, _ := getForegroundWindow.Call()
	if foreground == hwnd {
		setFocus.Call(hwnd)
		return
	}
	current, _, _ := getCurrentThreadID.Call()
	foregroundThread, _, _ := getWindowThreadProcessID.Call(foreground, 0)
	attached := false
	if foregroundThread != 0 && foregroundThread != current {
		if ok, _, _ := attachThreadInput.Call(current, foregroundThread, 1); ok != 0 {
			attached = true
		}
	}
	bringWindowToTop.Call(hwnd)
	setForegroundWindow.Call(hwnd)
	setFocus.Call(hwnd)
	if active, _, _ := getForegroundWindow.Call(); active != hwnd {
		switchToThisWindow.Call(hwnd, 1)
		setForegroundWindow.Call(hwnd)
		setFocus.Call(hwnd)
	}
	if attached {
		attachThreadInput.Call(current, foregroundThread, 0)
	}
}
