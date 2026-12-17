package main

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestSettingsPersistAndReplace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profile", "settings.json")
	value := defaultSettings()
	value.Shortcuts[1] = ""
	value.Magnifier = false
	value.PinOpacity = 0.75
	value.AutoSave = true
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
