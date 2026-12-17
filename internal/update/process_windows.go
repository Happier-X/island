package update

import (
	"fmt"
	"os/exec"
	"syscall"
	"time"
)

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
