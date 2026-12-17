package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestHistoryDeduplicationAndPause(t *testing.T) {
	store := historyStore{dir: t.TempDir()}
	first := []byte("first screenshot")
	if err := store.add(first); err != nil {
		t.Fatal(err)
	}
	if err := store.add(first); err != nil {
		t.Fatal(err)
	}
	entries, err := store.entries()
	if err != nil || len(entries) != 1 {
		t.Fatalf("entries = %v, error = %v", entries, err)
	}
	if got, err := store.load(entries[0].name); err != nil || !bytes.Equal(got, first) {
		t.Fatalf("loaded = %q, error = %v", got, err)
	}
	if err := store.setEnabled(false); err != nil {
		t.Fatal(err)
	}
	if err := store.add([]byte("second screenshot")); err != nil {
		t.Fatal(err)
	}
	if entries, err := store.entries(); err != nil || len(entries) != 1 {
		t.Fatalf("paused entries = %v, error = %v", entries, err)
	}
}

func TestHistoryTrimsOnlyOwnedImages(t *testing.T) {
	store := historyStore{dir: t.TempDir()}
	unrelated := filepath.Join(store.dir, "unrelated.png")
	if err := os.WriteFile(unrelated, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i <= historyMaxItems; i++ {
		name := fmt.Sprintf("%064x.png", i)
		path := filepath.Join(store.dir, name)
		if err := os.WriteFile(path, []byte("png"), 0o600); err != nil {
			t.Fatal(err)
		}
		modified := time.Unix(int64(100+i), 0)
		if err := os.Chtimes(path, modified, modified); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.trim(); err != nil {
		t.Fatal(err)
	}
	entries, err := store.entries()
	if err != nil || len(entries) != historyMaxItems {
		t.Fatalf("entry count = %d, error = %v", len(entries), err)
	}
	if _, err := os.Stat(filepath.Join(store.dir, fmt.Sprintf("%064x.png", 0))); !os.IsNotExist(err) {
		t.Fatalf("old screenshot remains: %v", err)
	}
	if _, err := os.Stat(unrelated); err != nil {
		t.Fatal(err)
	}
}
