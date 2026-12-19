package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/egoist/mygo"
)

const mp4MaxSeconds = 300

func (picker *screenshotPicker) recordMP4(parent *mygo.Window, display mygo.Display, crop image.Rectangle, restore func()) {
	report := func(err error) {
		_, _ = mygo.Dialog.Message(mygo.MessageOptions{Parent: parent, Title: "浮岛 MP4", Message: err.Error()})
	}
	exe, err := exec.LookPath("ffmpeg.exe")
	if err != nil {
		restore()
		report(errors.New("MP4 录制需要 FFmpeg。请确认 PATH 中有支持 gdigrab 和 libx264 的 ffmpeg.exe"))
		return
	}
	monitor, err := physicalMonitorBounds(uintptr(display.ID))
	if err != nil {
		restore()
		report(err)
		return
	}
	primary, err := physicalMonitorBounds(uintptr(mygo.Screen.PrimaryDisplay().ID))
	if err != nil {
		restore()
		report(err)
		return
	}
	crop = crop.Add(image.Pt(int(monitor.left-primary.left), int(monitor.top-primary.top)))
	file, err := os.CreateTemp("", "island-recording-*.mp4")
	if err != nil {
		restore()
		report(err)
		return
	}
	temporary := file.Name()
	if err := file.Close(); err != nil {
		_ = os.Remove(temporary)
		restore()
		report(err)
		return
	}

	ctx, stop := context.WithCancel(context.Background())
	picker.stopRecording = stop
	if picker.trayStatus != nil {
		picker.trayStatus(mp4Capture)
	}
	flushDesktop.Call()
	started := time.Now()
	activityRunning("mp4", "正在录制 MP4", "00:00 / 05:00", 0)
	workerDone := make(chan struct{})
	quitting := false
	offQuit := mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		quitting = true
		stop()
		<-workerDone
		activityRemove("mp4")
		_ = os.Remove(temporary)
	})
	go func() {
		err := runMP4Encoder(ctx, exe, mp4CaptureArgs(crop, temporary), func(elapsed time.Duration) {
			activityRunning("mp4", "正在录制 MP4", formatActivityTime(elapsed)+" / 05:00",
				float64(elapsed)/float64(time.Duration(mp4MaxSeconds)*time.Second))
		})
		close(workerDone)
		mygo.RunOnMain(func() {
			offQuit()
			stop()
			picker.stopRecording = nil
			if quitting {
				activityRemove("mp4")
				return
			}
			if picker.trayStatus != nil {
				picker.trayStatus(copyCapture)
			}
			restore()
			if err == nil {
				info, statErr := os.Stat(temporary)
				if statErr != nil {
					err = statErr
				} else if info.Size() < 512 {
					err = errors.New("没有录到足够画面，请重新录制")
				}
			}
			if err != nil {
				_ = os.Remove(temporary)
				activityFailed("mp4", "MP4 录制失败", err.Error())
				report(err)
				return
			}
			activityDone("mp4", "MP4 录制完成",
				formatActivityTime(min(time.Since(started), time.Duration(mp4MaxSeconds)*time.Second))+" · 可选择保存位置")
			saveMP4(parent, temporary, report)
		})
	}()
}

func mp4CaptureArgs(crop image.Rectangle, path string) []string {
	input := []string{
		"-hide_banner", "-loglevel", "error", "-y",
		"-f", "gdigrab", "-framerate", "24",
		"-offset_x", strconv.Itoa(crop.Min.X), "-offset_y", strconv.Itoa(crop.Min.Y),
		"-video_size", fmt.Sprintf("%dx%d", crop.Dx(), crop.Dy()), "-draw_mouse", "1", "-show_region", "1",
		"-i", "desktop", "-t", strconv.Itoa(mp4MaxSeconds),
	}
	return append(input, mp4OutputArgs(path)...)
}

func mp4OutputArgs(path string) []string {
	return []string{
		"-an",
		"-vf", "scale=w='min(iw,1920)':h='min(ih,1080)':force_original_aspect_ratio=decrease:force_divisible_by=2",
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "22", "-pix_fmt", "yuv420p",
		"-movflags", "+faststart", "-f", "mp4", path,
	}
}

func runMP4Encoder(ctx context.Context, exe string, args []string, progress ...func(time.Duration)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	cmd := exec.Command(exe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	input, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		_ = input.Close()
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	maxTime := time.NewTimer((mp4MaxSeconds + 15) * time.Second)
	defer maxTime.Stop()
	started := time.Now()
	var progressTicker *time.Ticker
	var progressTick <-chan time.Time
	if len(progress) > 0 && progress[0] != nil {
		progressTicker = time.NewTicker(time.Second)
		defer progressTicker.Stop()
		progressTick = progressTicker.C
	}
	finished := false
	for !finished {
		select {
		case err = <-done:
			finished = true
		case <-ctx.Done():
			err = stopMP4Encoder(cmd, input, done)
			finished = true
		case <-maxTime.C:
			err = stopMP4Encoder(cmd, input, done)
			finished = true
		case <-progressTick:
			elapsed := min(time.Since(started), time.Duration(mp4MaxSeconds)*time.Second)
			progress[0](elapsed)
		}
	}
	if err != nil {
		return fmt.Errorf("MP4 编码失败：%w %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func stopMP4Encoder(cmd *exec.Cmd, input io.WriteCloser, done <-chan error) error {
	_, _ = io.WriteString(input, "q\n")
	_ = input.Close()
	timer := time.NewTimer(4 * time.Second)
	defer timer.Stop()
	select {
	case err := <-done:
		return err
	case <-timer.C:
		_ = cmd.Process.Kill()
		<-done
		return errors.New("FFmpeg 未能及时结束")
	}
}

func saveMP4(parent *mygo.Window, temporary string, report func(error)) {
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent: parent, Title: "保存 MP4 录制",
		DefaultPath: "浮岛-" + time.Now().Format("20060102-150405") + ".mp4",
		Filters:     []mygo.FileFilter{{Name: "MP4 视频", Extensions: []string{"mp4"}}},
	})
	if err != nil || path == "" {
		_ = os.Remove(temporary)
		if err != nil {
			report(err)
		}
		return
	}
	go func() {
		defer os.Remove(temporary)
		if err := copyRecording(temporary, path); err != nil {
			report(fmt.Errorf("无法保存录制：%w", err))
		}
	}()
}

func copyRecording(source, path string) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	file, err := os.CreateTemp(filepath.Dir(path), ".island-mp4-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, copyErr := io.Copy(file, input)
	if err := errors.Join(copyErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
