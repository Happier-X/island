package update

import (
	"fmt"
	"os/exec"
	"syscall"
	"time"
	"unsafe"
)

// HoldInstallerMutex lets Setup and the uninstaller detect an active release.
func HoldInstallerMutex() (func(), error) {
	name, err := syscall.UTF16PtrFromString(`Local\HappierX.Island.Release`)
	if err != nil {
		return nil, err
	}
	createMutex := syscall.NewLazyDLL("kernel32.dll").NewProc("CreateMutexW")
	handle, _, err := createMutex.Call(0, 0, uintptr(unsafe.Pointer(name)))
	if handle == 0 {
		return nil, err
	}
	return func() { _ = syscall.CloseHandle(syscall.Handle(handle)) }, nil
}

func configureHelper(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}

func waitParent(pid int, timeout time.Duration) error {
	handle, err := syscall.OpenProcess(syscall.SYNCHRONIZE, false, uint32(pid))
	if err == syscall.Errno(87) {
		return nil
	}
	if err != nil {
		return err
	}
	defer syscall.CloseHandle(handle)
	result, err := syscall.WaitForSingleObject(handle, uint32(timeout/time.Millisecond))
	if err != nil {
		return err
	}
	if result != syscall.WAIT_OBJECT_0 {
		return fmt.Errorf("等待旧版退出超时：PID %d", pid)
	}
	return nil
}
