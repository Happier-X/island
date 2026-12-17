package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf16"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

//go:embed ocr_windows.ps1
var ocrScript string

var errOCRLanguage = errors.New("所选语言的 OCR 组件不可用，请切换语言或在 Windows 中安装对应语言包")

func recognizeText(ctx context.Context, png []byte, language string) (string, error) {
	var code []byte
	for _, unit := range utf16.Encode([]rune(ocrScript)) {
		code = binary.LittleEndian.AppendUint16(code, unit)
	}
	encoded := base64.StdEncoding.EncodeToString(code)
	systemRoot := os.Getenv("SystemRoot")
	if systemRoot == "" {
		return "", errors.New("无法找到 Windows OCR 运行环境")
	}
	powershell := filepath.Join(systemRoot, "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	cmd := exec.CommandContext(ctx, powershell, "-NoProfile", "-NonInteractive", "-EncodedCommand", encoded)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	cmd.Env = append(os.Environ(), "ISLAND_OCR_LANGUAGE="+language)
	cmd.Stdin = bytes.NewReader(png)
	var diagnostics bytes.Buffer
	cmd.Stderr = &diagnostics
	output, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if strings.Contains(diagnostics.String(), "ISLAND_OCR_NO_LANGUAGE") {
			return "", errOCRLanguage
		}
		return "", fmt.Errorf("Windows OCR: %w: %s", err, strings.TrimSpace(diagnostics.String()))
	}
	return normalizeOCRText(string(output)), nil
}

func normalizeOCRText(text string) string {
	runes := []rune(strings.TrimSpace(text))
	var result strings.Builder
	for i := 0; i < len(runes); {
		if runes[i] != ' ' && runes[i] != '\t' {
			result.WriteRune(runes[i])
			i++
			continue
		}
		start := i
		for i < len(runes) && (runes[i] == ' ' || runes[i] == '\t') {
			i++
		}
		if start > 0 && i < len(runes) && unicode.Is(unicode.Han, runes[start-1]) && unicode.Is(unicode.Han, runes[i]) {
			continue
		}
		result.WriteString(string(runes[start:i]))
	}
	return result.String()
}

func showOCR(png []byte) {
	languages := []struct{ label, tag string }{
		{"简体中文", "zh-Hans-CN"}, {"英语", "en-US"}, {"系统语言", ""},
	}
	var cancel context.CancelFunc
	var window *mygo.Window
	window = mygo.NewWindow(mygo.WindowOptions{
		Title: "浮岛文字识别", Width: 600, Height: 380, MinWidth: 440, MinHeight: 270,
		Content: ui.View(func() {
			result := ui.NewSignal("")
			status := ui.NewSignal("正在识别…")
			working := ui.NewSignal(false)
			selected := ui.NewSignal(0)
			generation := 0
			uiContext := ui.Current()
			run := func(index int) {
				if cancel != nil {
					cancel()
				}
				ctx, stop := context.WithTimeout(context.Background(), 30*time.Second)
				cancel = stop
				generation++
				request := generation
				selected.Set(index)
				result.Set("")
				status.Set("正在识别…")
				working.Set(true)
				go func() {
					value, err := recognizeText(ctx, png, languages[index].tag)
					uiContext.Post(func() {
						if request != generation || errors.Is(ctx.Err(), context.Canceled) {
							return
						}
						defer stop()
						working.Set(false)
						switch {
						case errors.Is(err, context.DeadlineExceeded):
							status.Set("识别超时，请尝试更小的选区")
						case errors.Is(err, errOCRLanguage):
							status.Set(err.Error())
						case err != nil:
							log.Print(err)
							status.Set("Windows OCR 当前不可用")
						case value == "":
							status.Set("没有识别出文字")
						default:
							status.Set("识别完成，可修改或复制文字")
							result.Set(value)
						}
					})
				}()
			}
			ui.Shortcut(0, ui.KeyEscape, func() { window.Close() })
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16), s.Gap(12),
				s.Background(shellColor)).Children(func() {
				ui.Row().Style(s.Gap(6)).Children(func() {
					for index, language := range languages {
						ui.Button(language.label).Style(buttonBase, s.BorderWidth(1), s.BorderColor(func() s.Color {
							if selected.Get() == index {
								return accent
							}
							return buttonFill
						})).OnClick(func() { run(index) })
					}
					ui.Box().Style(s.Grow(1))
					ui.Button("复制全部").Style(buttonBase).Disabled(func() bool { return working.Get() || result.Get() == "" }).
						OnClick(func() {
							mygo.Clipboard.WriteText(result.Peek())
							status.Set("已复制全部文字")
						})
				})
				ui.TextArea(result).Label("识别结果").Style(s.Width(s.Fill), s.Grow(1),
					s.TextColor(textColor), s.Background(buttonFill))
				ui.Text(status).Style(s.TextColor(mutedColor), s.FontSize(13))
			})
			run(0)
		}),
	})
	window.OnClosed(func() {
		if cancel != nil {
			cancel()
		}
	})
}
