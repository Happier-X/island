package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"unicode"
	"unsafe"
)

type launchApp struct {
	Name  string
	AppID string
}

func listLaunchApps(ctx context.Context) ([]launchApp, error) {
	root := os.Getenv("SystemRoot")
	if root == "" {
		return nil, errors.New("找不到 Windows 应用索引")
	}
	const query = `$ErrorActionPreference='Stop'; [Console]::OutputEncoding=[Text.UTF8Encoding]::new($false); ConvertTo-Json -InputObject @(Get-StartApps | Select-Object Name, AppID) -Compress`
	cmd := exec.CommandContext(ctx, filepath.Join(root, "System32", "WindowsPowerShell", "v1.0", "powershell.exe"),
		"-NoProfile", "-NonInteractive", "-Command", query)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("读取开始菜单应用：%w", err)
	}
	var apps []launchApp
	if err := json.Unmarshal(output, &apps); err != nil {
		return nil, fmt.Errorf("解析应用索引：%w", err)
	}
	seen := make(map[string]bool)
	result := apps[:0]
	for _, app := range apps {
		app.Name = strings.TrimSpace(app.Name)
		id := strings.ToLower(app.AppID)
		if app.Name == "" || id == "" || seen[id] {
			continue
		}
		seen[id] = true
		result = append(result, app)
	}
	return result, nil
}

func matchLaunchApps(apps []launchApp, query string, recent []string) []launchApp {
	type ranked struct {
		app   launchApp
		score int
	}
	var matches []ranked
	query = strings.ToLower(strings.TrimSpace(query))
	tokens := strings.Fields(query)
	for _, app := range apps {
		name := strings.ToLower(app.Name)
		id := strings.ToLower(app.AppID)
		var score int
		if query != "" {
			switch {
			case name == query:
				score = 120
			case strings.HasPrefix(name, query):
				score = 100
			case strings.Contains(name, query):
				score = 85
			case strings.HasPrefix(launchInitials(name), query):
				score = 75
			case allLaunchTokens(name, tokens):
				score = 65
			case allLaunchTokens(id, tokens):
				score = 50
			case fuzzyLaunchName(name, query):
				score = 35
			default:
				continue
			}
		}
		for index, appID := range recent {
			if app.AppID == appID {
				score += max(1, 8-index)
				break
			}
		}
		matches = append(matches, ranked{app, score})
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		return strings.ToLower(matches[i].app.Name) < strings.ToLower(matches[j].app.Name)
	})
	result := make([]launchApp, min(8, len(matches)))
	for i := range result {
		result[i] = matches[i].app
	}
	return result
}

func launchInitials(name string) string {
	var initials strings.Builder
	for _, word := range strings.FieldsFunc(name, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		for _, r := range word {
			initials.WriteRune(r)
			break
		}
	}
	return initials.String()
}

func allLaunchTokens(value string, tokens []string) bool {
	for _, token := range tokens {
		if !strings.Contains(value, token) {
			return false
		}
	}
	return true
}

func fuzzyLaunchName(name, query string) bool {
	wanted := []rune(query)
	if len(wanted) < 2 || strings.Contains(query, " ") {
		return false
	}
	for _, r := range name {
		if r == wanted[0] {
			wanted = wanted[1:]
			if len(wanted) == 0 {
				return true
			}
		}
	}
	return false
}

var executeLaunchApp = syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteExW")

type launchExecuteInfo struct {
	size, mask                          uint32
	window, verb, file, parameters, dir uintptr
	show                                int32
	instance, item, class, classKey     uintptr
	hotkey                              uint32
	icon, process                       uintptr
}

func launchIndexedApp(app launchApp, owner uintptr) error {
	const invokeItem, suppressErrorUI = 0x0000000C, 0x00000400
	target, err := syscall.UTF16PtrFromString(`shell:AppsFolder\` + app.AppID)
	if err != nil {
		return err
	}
	info := launchExecuteInfo{size: uint32(unsafe.Sizeof(launchExecuteInfo{})),
		mask: invokeItem | suppressErrorUI, window: owner, file: uintptr(unsafe.Pointer(target)), show: 1}
	ok, _, err := executeLaunchApp.Call(uintptr(unsafe.Pointer(&info)))
	runtime.KeepAlive(target)
	if ok == 0 {
		return fmt.Errorf("无法启动 %s：%w", app.Name, err)
	}
	return nil
}
