package main

import (
	"fmt"
	"syscall"
	"unsafe"
)

var getSystemPowerStatus = syscall.NewLazyDLL("kernel32.dll").NewProc("GetSystemPowerStatus")

type systemPowerStatus struct {
	acLine, flags, percent, saver byte
	remaining, full               uint32
}

func powerLabel() string {
	var status systemPowerStatus
	ok, _, _ := getSystemPowerStatus.Call(uintptr(unsafe.Pointer(&status)))
	switch {
	case ok == 0:
		return "电源状态未知"
	case status.flags != 255 && status.flags&128 != 0:
		if status.acLine == 1 {
			return "接通电源"
		}
		return "无电池"
	case status.percent <= 100 && status.acLine == 1:
		return fmt.Sprintf("接通电源 · %d%%", status.percent)
	case status.percent <= 100:
		return fmt.Sprintf("电池 %d%%", status.percent)
	case status.acLine == 1:
		return "接通电源"
	default:
		return "电池状态未知"
	}
}
