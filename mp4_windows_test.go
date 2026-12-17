package main

import (
	"bytes"
	"context"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestMP4CaptureUsesPhysicalOffsets(t *testing.T) {
	args := mp4CaptureArgs(image.Rect(-1280, 40, -639, 521), "test.mp4")
	for flag, want := range map[string]string{"-offset_x": "-1280", "-offset_y": "40", "-video_size": "641x481", "-t": "300"} {
		at := slices.Index(args, flag)
		if at < 0 || args[at+1] != want {
			t.Fatalf("argument %s expected %s: %v", flag, want, args)
		}
	}
}

func TestMP4EncoderWithSyntheticFrames(t *testing.T) {
	if os.Getenv("ISLAND_TEST_FFMPEG") != "1" {
		t.Skip("set ISLAND_TEST_FFMPEG=1 to verify the installed FFmpeg encoder")
	}
	exe, err := exec.LookPath("ffmpeg.exe")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "generated.mp4")
	args := append([]string{"-hide_banner", "-loglevel", "error", "-y", "-f", "lavfi",
		"-i", "testsrc=size=101x75:rate=24", "-frames:v", "6"}, mp4OutputArgs(path)...)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := runMP4Encoder(ctx, exe, args); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte("ftyp")) || !bytes.Contains(data, []byte("avc1")) ||
		!bytes.Contains(data, []byte("moov")) || !bytes.Contains(data, []byte("mdat")) {
		t.Fatal("expected a finalized H.264 MP4 with video data")
	}
}
