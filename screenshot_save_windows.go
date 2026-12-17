package main

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"os"
	"path/filepath"
	"time"
)

func rememberScreenshotOutput(img image.Image, png []byte) error {
	recordScreenshot(png)
	if localSettings.AutoSave {
		if err := quickSaveScreenshot(img, png); err != nil {
			return fmt.Errorf("截图已完成，但无法自动保存：%w", err)
		}
	}
	return nil
}

func quickSaveScreenshot(img image.Image, png []byte) error {
	_, err := saveConfiguredScreenshot(localSettings, img, png, time.Now())
	return err
}

func screenshotFolder(configured string) (string, error) {
	if configured != "" {
		return configured, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	profile := "Island"
	if buildMode == "development" {
		profile = "Island-dev"
	}
	return filepath.Join(home, "Pictures", profile), nil
}

func saveConfiguredScreenshot(settings appSettings, img image.Image, png []byte, now time.Time) (string, error) {
	folder, err := screenshotFolder(settings.SaveFolder)
	if err != nil {
		return "", err
	}
	ext, data := ".png", png
	if settings.SaveFormat == "jpeg" {
		ext = ".jpg"
		// JPEG has no alpha channel. Composite transparent screenshots onto white.
		opaque := image.NewRGBA(image.Rect(0, 0, img.Bounds().Dx(), img.Bounds().Dy()))
		draw.Draw(opaque, opaque.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
		draw.Draw(opaque, opaque.Bounds(), img, img.Bounds().Min, draw.Over)
		var output bytes.Buffer
		if err := jpeg.Encode(&output, opaque, &jpeg.Options{Quality: 92}); err != nil {
			return "", err
		}
		data = output.Bytes()
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return "", err
	}
	return writeUniqueScreenshot(folder, "浮岛-"+now.Format("20060102-150405.000"), ext, data)
}

func writeUniqueScreenshot(folder, stem, extension string, data []byte) (string, error) {
	for index := 0; index < 100; index++ {
		name := stem
		if index > 0 {
			name = fmt.Sprintf("%s-%d", stem, index)
		}
		path := filepath.Join(folder, name+extension)
		file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, writeErr := file.Write(data)
		if err := errors.Join(writeErr, file.Close()); err != nil {
			return "", errors.Join(err, os.Remove(path))
		}
		return path, nil
	}
	return "", errors.New("截图重名过多，无法创建新文件")
}
