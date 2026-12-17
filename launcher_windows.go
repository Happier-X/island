package main

import (
	"context"
	"log"
	"slices"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func launcherOpener() func() {
	var indexed []launchApp
	var indexedAt time.Time
	var recent []string
	var window *mygo.Window
	return func() {
		if window != nil {
			window.Focus()
			return
		}
		area := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint()).WorkArea
		width, height := min(540, area.Width), min(406, area.Height)
		if width <= 0 || height <= 0 {
			return
		}
		position := mygo.Point{X: area.X + (area.Width-width)/2, Y: area.Y + (area.Height-height)/3}
		var cancel context.CancelFunc
		var launched *mygo.Window
		launched = mygo.NewWindow(mygo.WindowOptions{
			Title: "浮岛应用启动器", Position: &position, Width: width, Height: height,
			Frameless: true, Transparent: true, DisableResize: true, AlwaysOnTop: true, SkipTaskbar: true,
			Content: ui.View(func() {
				c := ui.Current()
				apps := ui.NewSignalFunc(indexed, nil)
				status := ui.NewSignal("")
				refresh := func() {
					if cancel != nil {
						cancel()
					}
					ctx, stop := context.WithTimeout(context.Background(), 8*time.Second)
					cancel = stop
					status.Set("正在读取开始菜单…")
					go func() {
						next, err := listLaunchApps(ctx)
						c.Post(func() {
							if ctx.Err() == context.Canceled {
								return
							}
							defer stop()
							if err != nil {
								log.Print(err)
								status.Set("无法读取开始菜单，按 F5 重试")
								return
							}
							indexed, indexedAt = next, time.Now()
							apps.Set(next)
							status.Set("")
						})
					}()
				}
				run := func(app launchApp) error {
					if err := launchIndexedApp(app, launched.NativeHandle()); err != nil {
						return err
					}
					recent = append([]string{app.AppID}, slices.DeleteFunc(recent, func(id string) bool { return id == app.AppID })...)
					recent = recent[:min(len(recent), 8)]
					launched.Close()
					return nil
				}
				launcherView(apps, status, recent, run, func() { launched.Close() }, refresh)
				if indexedAt.IsZero() || time.Since(indexedAt) > time.Minute {
					refresh()
				}
			}),
		})
		window = launched
		launched.OnClosed(func() {
			if cancel != nil {
				cancel()
			}
			window = nil
		})
		launched.OnBlur(func() { launched.Close() })
		launched.Focus()
	}
}

func launcherView(apps *ui.Signal[[]launchApp], status *ui.Signal[string], recent []string, run func(launchApp) error, closeWindow, refresh func()) {
	ui.Current().Root().Style(s.Background(s.Transparent))
	query := ui.NewSignal("")
	selected := ui.NewSignal(0)
	matches := ui.NewMemoFunc(func() []launchApp { return matchLaunchApps(apps.Get(), query.Get(), recent) }, slices.Equal)
	ui.Watch(query.Get, func(_, _ string) { selected.Set(0) })
	move := func(delta int) {
		if count := len(matches.Peek()); count > 0 {
			selected.Set(clamp(selected.Peek()+delta, 0, count-1))
		}
	}
	open := func(app launchApp) {
		if err := run(app); err != nil {
			log.Print(err)
			status.Set("无法启动「" + app.Name + "」")
		}
	}
	submit := func() {
		if rows := matches.Peek(); len(rows) > 0 {
			open(rows[clamp(selected.Peek(), 0, len(rows)-1)])
		}
	}
	ui.Shortcut(0, ui.KeyEscape, closeWindow)
	ui.Shortcut(0, ui.KeyF5, refresh)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(12), s.Gap(8),
		s.Radius(18), s.Background(shellColor), s.BorderWidth(1), s.BorderColor(edgeColor)).Children(func() {
		ui.TextInput(query).Placeholder("搜索开始菜单中的应用").OnSubmit(submit).
			OnTextKey(func(event ui.TextKey) bool {
				if event.Mods != 0 {
					return false
				}
				switch event.Key {
				case ui.KeyUp:
					move(-1)
				case ui.KeyDown:
					move(1)
				default:
					return false
				}
				return true
			}).Label("搜索应用").Style(s.Width(s.Fill), s.Padding(10, 12),
			s.Background(buttonFill), s.TextColor(textColor)).AutoFocus()
		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Gap(4)).Children(func() {
			ui.Dynamic(func() {
				for index, app := range matches.Get() {
					ui.Button(app.Name).Style(buttonBase, s.Width(s.Fill), s.Height(33), s.Justify(s.Start),
						s.Background(func() s.Color {
							if selected.Get() == index {
								return s.Hex("#352D4A")
							}
							return buttonFill
						})).OnClick(func() { open(app) })
				}
			})
		})
		ui.Text(func() string {
			if message := status.Get(); message != "" {
				return message
			}
			if len(matches.Get()) == 0 {
				return "没有匹配的应用"
			}
			return "↑ ↓ 选择  ·  Enter 启动  ·  Esc 关闭"
		}).Style(s.TextColor(mutedColor), s.FontSize(12))
	})
}
