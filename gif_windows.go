package main

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"os"
	"time"

	"github.com/egoist/mygo"
)

const (
	gifDuration = 15 * time.Second
	gifInterval = time.Second / 8
	gifMaxSide  = 960
)

var gifPalette = makeGIFPalette()

func (picker *screenshotPicker) recordGIF(parent *mygo.Window, display mygo.Display, crop image.Rectangle, restore func()) {
	ctx, stop := context.WithTimeout(context.Background(), gifDuration)
	picker.stopRecording = stop
	if picker.trayStatus != nil {
		picker.trayStatus(gifCapture)
	}
	started := time.Now()
	activityRunning("gif", "正在录制 GIF", "00:00 / 00:15", 0)
	flushDesktop.Call()
	go func() {
		defer stop()
		recording, err := recordFrames(ctx, func() (*image.RGBA, error) {
			return captureMonitorRegion(uintptr(display.ID), &crop)
		}, func(elapsed time.Duration) {
			elapsed = min(elapsed, gifDuration)
			activityRunning("gif", "正在录制 GIF", formatActivityTime(elapsed)+" / 00:15",
				float64(elapsed)/float64(gifDuration))
		})
		mygo.RunOnMain(func() {
			picker.stopRecording = nil
			if picker.trayStatus != nil {
				picker.trayStatus(copyCapture)
			}
			restore()
			if err != nil {
				activityFailed("gif", "GIF 录制失败", err.Error())
				_, _ = mygo.Dialog.Message(mygo.MessageOptions{Parent: parent, Title: "浮岛 GIF", Message: err.Error()})
				return
			}
			activityDone("gif", "GIF 录制完成",
				formatActivityTime(min(time.Since(started), gifDuration))+" · 可选择保存位置")
			saveGIF(parent, recording)
		})
	}()
}

func recordFrames(ctx context.Context, capture func() (*image.RGBA, error), progress func(time.Duration)) (*gif.GIF, error) {
	recording := &gifRecording{}
	ticker := time.NewTicker(gifInterval)
	defer ticker.Stop()
	var last time.Time
	started := time.Now()
	nextProgress := time.Second
	for ctx.Err() == nil {
		now := time.Now()
		frame, err := capture()
		if err != nil {
			return nil, err
		}
		recording.addFrame(gifFrame(frame), now.Sub(last))
		last = now
		if elapsed := now.Sub(started); progress != nil && elapsed >= nextProgress {
			progress(elapsed)
			nextProgress = elapsed + time.Second
		}
		select {
		case <-ctx.Done():
		case <-ticker.C:
		}
	}
	if len(recording.animation.Image) == 0 {
		return nil, errors.New("录制已结束，没有可保存的画面")
	}
	recording.animation.Delay[len(recording.animation.Delay)-1] += gifDelay(time.Since(last))
	return &recording.animation, nil
}

func gifDelay(elapsed time.Duration) int {
	return max(1, int(elapsed.Round(10*time.Millisecond)/(10*time.Millisecond)))
}

func makeGIFPalette() color.Palette {
	palette := make(color.Palette, 256)
	for i := range palette {
		palette[i] = color.RGBA{
			R: uint8((i >> 5) * 255 / 7), G: uint8((i >> 2 & 7) * 255 / 7),
			B: uint8((i & 3) * 255 / 3), A: 255,
		}
	}
	return palette
}

func gifFrame(src *image.RGBA) *image.Paletted {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	side := max(gifMaxSide, w, h)
	width, height := max(1, w*gifMaxSide/side), max(1, h*gifMaxSide/side)
	frame := image.NewPaletted(image.Rect(0, 0, width, height), gifPalette)
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			i := src.PixOffset(src.Rect.Min.X+x*w/width, src.Rect.Min.Y+y*h/height)
			r, g, b := int(src.Pix[i]), int(src.Pix[i+1]), int(src.Pix[i+2])
			frame.Pix[y*frame.Stride+x] = byte((r*7+127)/255<<5 | (g*7+127)/255<<2 | (b*3+127)/255)
		}
	}
	return frame
}

type gifRecording struct {
	animation gif.GIF
}

func (r *gifRecording) addFrame(frame *image.Paletted, elapsed time.Duration) {
	if n := len(r.animation.Image); n > 0 {
		r.animation.Delay[n-1] += gifDelay(elapsed)
		if bytes.Equal(frame.Pix, r.animation.Image[n-1].Pix) {
			return
		}
	}
	r.animation.Image = append(r.animation.Image, frame)
	r.animation.Delay = append(r.animation.Delay, 0)
}

func saveGIF(parent *mygo.Window, recording *gif.GIF) {
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent: parent, Title: "保存 GIF 录制",
		DefaultPath: "浮岛-" + time.Now().Format("20060102-150405") + ".gif",
		Filters:     []mygo.FileFilter{{Name: "GIF 动图", Extensions: []string{"gif"}}},
	})
	if err != nil {
		_, _ = mygo.Dialog.Message(mygo.MessageOptions{Parent: parent, Title: "浮岛 GIF", Message: err.Error()})
	}
	if path == "" || err != nil {
		return
	}
	go func() {
		var data bytes.Buffer
		err := gif.EncodeAll(&data, recording)
		if err == nil {
			err = os.WriteFile(path, data.Bytes(), 0o644)
		}
		if err != nil {
			_, _ = mygo.Dialog.Message(mygo.MessageOptions{
				Parent: parent, Title: "浮岛 GIF", Message: "保存失败：" + err.Error(),
			})
		}
	}()
}
