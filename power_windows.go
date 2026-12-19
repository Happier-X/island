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

type powerStatus struct {
	Known      bool
	ACLine     bool
	HasBattery bool
	Percent    int
	Label      string
}

func readPowerStatus() powerStatus {
	var status systemPowerStatus
	ok, _, _ := getSystemPowerStatus.Call(uintptr(unsafe.Pointer(&status)))
	if ok == 0 {
		return powerStatus{Label: "电源状态未知"}
	}
	acLine := status.acLine == 1
	hasBattery := status.percent <= 100 && status.acLine != 255
	percent := -1
	if status.percent <= 100 {
		percent = int(status.percent)
	}
	result := powerStatus{Known: status.acLine != 255, ACLine: acLine, HasBattery: hasBattery, Percent: percent}
	switch {
	case status.flags != 255 && status.flags&128 != 0:
		result.HasBattery = false
		if acLine {
			result.Label = "接通电源"
		} else {
			result.Label = "无电池"
		}
	case status.percent <= 100 && acLine:
		result.Label = fmt.Sprintf("接通电源 · %d%%", status.percent)
	case status.percent <= 100:
		result.Label = fmt.Sprintf("电池 %d%%", status.percent)
	case acLine:
		result.Label = "接通电源"
	default:
		result.Label = "电池状态未知"
	}
	return result
}

func powerLabel() string {
	return readPowerStatus().Label
}
