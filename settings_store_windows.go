package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
)

const shortcutCount = 6

var shortcutLabels = [shortcutCount]string{"显示浮岛", "开始截图", "贴剪贴板", "截图历史", "恢复贴图", "应用启动器"}

type appSettings struct {
	Shortcuts          [shortcutCount]string `json:"shortcuts"`
	WindowSnap         bool                  `json:"windowSnap"`
	Magnifier          bool                  `json:"magnifier"`
	AutoStitch         bool                  `json:"autoStitch"`
	PinOpacity         float64               `json:"pinOpacity"`
	AutoSave           bool                  `json:"autoSave"`
	SaveFolder         string                `json:"saveFolder"`
	SaveFormat         string                `json:"saveFormat"`
	DoubleCtrlLauncher bool                  `json:"doubleCtrlLauncher"`
	AutoUpdate         bool                  `json:"autoUpdate"`
	AutoHide           bool                  `json:"autoHide"`
	MediaCapsule       bool                  `json:"mediaCapsule"`
	SystemNotices      bool                  `json:"systemNotices"`
	LiveActivities     bool                  `json:"liveActivities"`
}

var localSettings = defaultSettings()

func defaultSettings() appSettings {
	prefix := "Ctrl+Alt+"
	if buildMode == "development" {
		prefix += "Shift+"
	}
	return appSettings{
		Shortcuts:  [shortcutCount]string{prefix + "I", prefix + "S", prefix + "T", prefix + "H", prefix + "R", prefix + "Space"},
		WindowSnap: true, Magnifier: true, AutoStitch: true, PinOpacity: 1, SaveFormat: "png", AutoUpdate: true, AutoHide: true,
		MediaCapsule: true, SystemNotices: true, LiveActivities: true,
	}
}

func settingsPath() (string, error) {
	root, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	profile := "Island"
	if buildMode == "development" {
		profile = "Island-dev"
	}
	return filepath.Join(root, profile, "settings.json"), nil
}

func readSettings(path string) (appSettings, error) {
	defaults := defaultSettings()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return defaults, nil
	}
	if err != nil {
		return defaults, err
	}
	settings := defaults
	fields := struct {
		*appSettings
		Shortcuts []string `json:"shortcuts"`
	}{appSettings: &settings}
	if err := json.Unmarshal(data, &fields); err != nil {
		return defaults, err
	}
	copy(settings.Shortcuts[:], fields.Shortcuts)
	if err := settings.validate(); err != nil {
		return defaults, err
	}
	return settings, nil
}

func (settings *appSettings) validate() error {
	seen := make(map[ui.KeyShortcut]int)
	for i, raw := range settings.Shortcuts {
		if raw == "" {
			continue
		}
		key, err := ui.ParseKeyShortcut(raw)
		if err != nil || key.Accelerator() == "" {
			return fmt.Errorf("「%s」快捷键无效", shortcutLabels[i])
		}
		if prior, exists := seen[key]; exists {
			return fmt.Errorf("「%s」与「%s」快捷键重复", shortcutLabels[i], shortcutLabels[prior])
		}
		seen[key] = i
		settings.Shortcuts[i] = key.Accelerator()
	}
	if settings.PinOpacity < 0.3 || settings.PinOpacity > 1 {
		return errors.New("贴图透明度必须介于 30% 和 100% 之间")
	}
	settings.SaveFolder = strings.TrimSpace(settings.SaveFolder)
	if settings.SaveFolder != "" && !filepath.IsAbs(settings.SaveFolder) {
		return errors.New("截图保存目录必须是绝对路径")
	}
	if settings.SaveFormat != "png" && settings.SaveFormat != "jpeg" {
		return errors.New("截图保存格式必须是 PNG 或 JPEG")
	}
	return nil
}

func writeSettings(path string, settings appSettings) error {
	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".settings-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, writeErr := tmp.Write(data)
	if err := errors.Join(writeErr, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
