package main

import (
	"bytes"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestQuickSaveKeepsExistingFile(t *testing.T) {
	folder := t.TempDir()
	settings := appSettings{SaveFolder: folder, SaveFormat: "png"}
	now := time.Date(2026, 12, 17, 12, 30, 0, 0, time.Local)
	first, err := saveConfiguredScreenshot(settings, nil, []byte("first screenshot"), now)
	if err != nil {
		t.Fatal(err)
	}
	second, err := saveConfiguredScreenshot(settings, nil, []byte("second screenshot"), now)
	if err != nil {
		t.Fatal(err)
	}
	firstBytes, firstErr := os.ReadFile(first)
	secondBytes, secondErr := os.ReadFile(second)
	if first == second || firstErr != nil || secondErr != nil || string(firstBytes) != "first screenshot" ||
		string(secondBytes) != "second screenshot" {
		t.Fatalf("save collided or changed bytes: %q %q, %v %v", first, second, firstErr, secondErr)
	}
}

func TestQuickSaveJPEGFlattensTransparency(t *testing.T) {
	source := image.NewRGBA(image.Rect(0, 0, 20, 10))
	settings := appSettings{SaveFolder: t.TempDir(), SaveFormat: "jpeg"}
	path, err := saveConfiguredScreenshot(settings, source, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	output, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := output.At(1, 1).RGBA()
	if filepath.Ext(path) != ".jpg" || output.Bounds() != source.Bounds() || min(r, g, b) < 65000 {
		t.Fatalf("unexpected JPEG: %s, %v, RGB %d %d %d", path, output.Bounds(), r, g, b)
	}
}
