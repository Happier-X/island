package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	historyMaxItems = 50
	historyMaxBytes = 256 * 1024 * 1024
)

type historyEntry struct {
	name string
	when time.Time
	size int64
}

type historyStore struct{ dir string }

func newHistoryStore() (historyStore, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return historyStore{}, err
	}
	profile := "Island"
	if buildMode == "development" {
		profile = "Island-dev"
	}
	return historyStore{dir: filepath.Join(cache, profile, "history")}, nil
}

func (s historyStore) entries() ([]historyEntry, error) {
	files, err := os.ReadDir(s.dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var entries []historyEntry
	for _, file := range files {
		if !validHistoryName(file.Name()) || !file.Type().IsRegular() {
			continue
		}
		info, err := file.Info()
		if err == nil {
			entries = append(entries, historyEntry{file.Name(), info.ModTime(), info.Size()})
		}
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].when.Equal(entries[j].when) {
			return entries[i].name < entries[j].name
		}
		return entries[i].when.After(entries[j].when)
	})
	return entries, nil
}

func validHistoryName(name string) bool {
	if len(name) != sha256.Size*2+4 || !strings.HasSuffix(name, ".png") {
		return false
	}
	_, err := hex.DecodeString(name[:sha256.Size*2])
	return err == nil
}

func (s historyStore) enabled() (bool, error) {
	_, err := os.Stat(filepath.Join(s.dir, ".disabled"))
	return errors.Is(err, os.ErrNotExist), ignoreMissing(err)
}

func (s historyStore) setEnabled(enabled bool) error {
	marker := filepath.Join(s.dir, ".disabled")
	if enabled {
		return ignoreMissing(os.Remove(marker))
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(marker, nil, 0o600)
}

func (s historyStore) add(data []byte) error {
	if len(data) == 0 || len(data) > historyMaxBytes {
		return nil
	}
	enabled, err := s.enabled()
	if err != nil || !enabled {
		return err
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	name := fmt.Sprintf("%x.png", sha256.Sum256(data))
	path := filepath.Join(s.dir, name)
	info, err := os.Lstat(path)
	if err == nil && info.Mode().IsRegular() {
		now := time.Now()
		if err := os.Chtimes(path, now, now); err != nil {
			return err
		}
	} else if errors.Is(err, os.ErrNotExist) {
		if err := writeHistoryImage(s.dir, path, data); err != nil {
			return err
		}
	} else {
		return fmt.Errorf("截图历史路径无法使用：%s", name)
	}
	return s.trim()
}

func writeHistoryImage(dir, path string, data []byte) error {
	file, err := os.CreateTemp(dir, "screenshot-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

func (s historyStore) trim() error {
	entries, err := s.entries()
	if err != nil {
		return err
	}
	var size int64
	for i, entry := range entries {
		size += entry.size
		if i >= historyMaxItems || size > historyMaxBytes {
			err = errors.Join(err, s.remove(entry.name))
		}
	}
	return err
}

func (s historyStore) load(name string) ([]byte, error) {
	if !validHistoryName(name) {
		return nil, errors.New("无效的历史截图")
	}
	path := filepath.Join(s.dir, name)
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > historyMaxBytes {
		return nil, errors.New("历史截图文件不可用")
	}
	return os.ReadFile(path)
}

func (s historyStore) remove(name string) error {
	if !validHistoryName(name) {
		return errors.New("无效的历史截图")
	}
	return ignoreMissing(os.Remove(filepath.Join(s.dir, name)))
}

func ignoreMissing(err error) error {
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
