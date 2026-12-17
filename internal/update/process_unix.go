//go:build darwin || linux

package update

import (
	"errors"
	"fmt"
	"os/exec"
	"syscall"
	"time"
)

func configureHelper(*exec.Cmd) {}

func waitParent(pid int, timeout time.Duration) error {
	until := time.Now().Add(timeout)
	for time.Now().Before(until) {
		err := syscall.Kill(pid, 0)
		if errors.Is(err, syscall.ESRCH) {
			return nil
		}
		if err != nil {
			return err
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("等待旧版退出超时：PID %d", pid)
}
