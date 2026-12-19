package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestExistingSettingsGetLauncherShortcut(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"shortcuts":["Ctrl+Alt+I","Ctrl+Alt+S","","Ctrl+Alt+H","Ctrl+Alt+R"],"magnifier":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	settings, err := readSettings(path)
	if err != nil || settings.Shortcuts[5] == "" || settings.Shortcuts[2] != "" || settings.Magnifier || !settings.AutoHide ||
		!settings.MediaCapsule || !settings.SystemNotices || !settings.LiveActivities {
		t.Fatalf("unexpected migrated settings: %+v, %v", settings, err)
	}
}

func TestIslandFeatureSettingsDefaultAndPersist(t *testing.T) {
	defaults := defaultSettings()
	if !defaults.MediaCapsule || !defaults.SystemNotices || !defaults.LiveActivities {
		t.Fatalf("island features should default to enabled: %+v", defaults)
	}
	path := filepath.Join(t.TempDir(), "settings.json")
	value := defaultSettings()
	value.MediaCapsule = false
	value.SystemNotices = false
	value.LiveActivities = false
	if err := value.validate(); err != nil {
		t.Fatal(err)
	}
	if err := writeSettings(path, value); err != nil {
		t.Fatal(err)
	}
	got, err := readSettings(path)
	if err != nil || got != value {
		t.Fatalf("settings = %+v, error = %v; expected %+v", got, err, value)
	}
	value.MediaCapsule = true
	if err := writeSettings(path, value); err != nil {
		t.Fatal(err)
	}
	got, err = readSettings(path)
	if err != nil || !got.MediaCapsule || got.SystemNotices || got.LiveActivities {
		t.Fatalf("settings = %+v, error = %v", got, err)
	}
}

func TestSettingsPersistAndReplace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profile", "settings.json")
	value := defaultSettings()
	value.Shortcuts[1] = ""
	value.Magnifier = false
	value.PinOpacity = 0.75
	value.AutoSave = true
	value.DoubleCtrlLauncher = true
	value.SaveFolder = t.TempDir()
	value.SaveFormat = "jpeg"
	if err := value.validate(); err != nil {
		t.Fatal(err)
	}
	if err := writeSettings(path, value); err != nil {
		t.Fatal(err)
	}
	value.WindowSnap = false
	if err := writeSettings(path, value); err != nil {
		t.Fatal(err)
	}
	got, err := readSettings(path)
	if err != nil || got != value {
		t.Fatalf("settings = %+v, error = %v; expected %+v", got, err, value)
	}
	value.Shortcuts[1] = value.Shortcuts[0]
	if err := value.validate(); err == nil {
		t.Fatal("duplicate shortcut was accepted")
	}
}

func TestShortcutReplaceRollsBackOnConflict(t *testing.T) {
	bound := make(map[string]bool)
	bindings := &shortcutBindings{
		register: func(key string, _ func()) error {
			if key == "occupied" || bound[key] {
				return errors.New("occupied")
			}
			bound[key] = true
			return nil
		},
		unregister: func(key string) { delete(bound, key) },
	}
	original := [shortcutCount]string{"first", "second"}
	if err := bindings.bind(original); err != nil {
		t.Fatal(err)
	}
	if err := bindings.replace([shortcutCount]string{"changed", "occupied"}); err == nil {
		t.Fatal("expected occupied shortcut error")
	}
	if bindings.active != original || !bound["first"] || !bound["second"] || bound["changed"] {
		t.Fatalf("previous bindings were not restored: %v, %v", bindings.active, bound)
	}
}
