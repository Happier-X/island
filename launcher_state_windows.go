package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	launcherRecentLimit = 12
	launcherPinnedLimit = 60
)

type launcherState struct {
	Pinned []string `json:"pinned,omitempty"`
	Recent []string `json:"recent,omitempty"`
}

func launcherStatePath() (string, error) {
	path, err := settingsPath()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(path), "launcher.json"), nil
}

func normalizeLauncherIDs(ids []string, limit int) []string {
	seen := make(map[string]bool, len(ids))
	result := make([]string, 0, min(len(ids), limit))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		result = append(result, id)
		if len(result) == limit {
			break
		}
	}
	return result
}

func (state launcherState) normalized() launcherState {
	return launcherState{
		Pinned: normalizeLauncherIDs(state.Pinned, launcherPinnedLimit),
		Recent: normalizeLauncherIDs(state.Recent, launcherRecentLimit),
	}
}

func sameLauncherState(a, b launcherState) bool {
	return slices.Equal(a.Pinned, b.Pinned) && slices.Equal(a.Recent, b.Recent)
}

func (state launcherState) togglePinned(appID string) launcherState {
	state.Pinned = slices.Clone(state.Pinned)
	if index := slices.Index(state.Pinned, appID); index >= 0 {
		state.Pinned = slices.Delete(state.Pinned, index, index+1)
	} else {
		state.Pinned = slices.Insert(state.Pinned, 0, appID)
	}
	return state.normalized()
}

func (state launcherState) rememberRecent(appID string) launcherState {
	state.Recent = slices.Clone(state.Recent)
	state.Recent = slices.DeleteFunc(state.Recent, func(id string) bool { return id == appID })
	state.Recent = slices.Insert(state.Recent, 0, appID)
	return state.normalized()
}

func (state launcherState) forgetRecent(appID string) launcherState {
	state.Recent = slices.Clone(state.Recent)
	state.Recent = slices.DeleteFunc(state.Recent, func(id string) bool { return id == appID })
	return state.normalized()
}

func readLauncherState(path string) (launcherState, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return launcherState{}, nil
	}
	if err != nil {
		return launcherState{}, err
	}
	var state launcherState
	if err := json.Unmarshal(data, &state); err != nil {
		return launcherState{}, err
	}
	return state.normalized(), nil
}

func writeLauncherState(path string, state launcherState) error {
	data, err := json.MarshalIndent(state.normalized(), "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".launcher-*.tmp")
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
