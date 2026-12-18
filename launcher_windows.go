package main

import (
	"context"
	"fmt"
	"log"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	launcherRowHeight = 50
	launcherMaxRows   = 9
	launcherChrome    = 110
	launcherMinHeight = 64
)

var launcherIcons launcherIconProvider = launchIconCache

func launcherHeight(rows, available int) int {
	return min(available, launcherChrome+clamp(rows, 1, launcherMaxRows)*launcherRowHeight)
}

func launcherIdleHeight(available int) int {
	return min(available, launcherMinHeight)
}

func launcherOpener() func() {
	var indexed []launchApp
	var indexedAt time.Time
	var window *mygo.Window
	var focusInput func()
	present := func() {
		mygo.RunOnMain(func() {
			if window == nil {
				return
			}
			hwnd := window.NativeHandle()
			window.Focus()
			activateWindow(hwnd)
			if focusInput != nil {
				focusInput()
			}
		})
	}
	return func() {
		if window != nil {
			present()
			return
		}
		initial := launcherState{}
		if path, err := launcherStatePath(); err != nil {
			log.Print(err)
		} else if loaded, err := readLauncherState(path); err != nil {
			log.Print(err)
		} else {
			initial = loaded
		}
		area := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint()).WorkArea
		width, height := min(540, area.Width), launcherIdleHeight(area.Height)
		if width <= 0 || height <= 0 {
			return
		}
		anchorY := area.Y + (area.Height-launcherHeight(launcherMaxRows, area.Height))/3
		position := mygo.Point{X: area.X + (area.Width-width)/2, Y: anchorY}
		var cancel context.CancelFunc
		var launched *mygo.Window
		launched = mygo.NewWindow(mygo.WindowOptions{
			Title: "浮岛应用启动器", Position: &position, Width: width, Height: height,
			Frameless: true, Transparent: true, DisableResize: true, DisableShadow: true,
			AlwaysOnTop: true, SkipTaskbar: true,
			Content: ui.View(func() {
				c := ui.Current()
				apps := ui.NewSignalFunc(indexed, nil)
				status := ui.NewSignal("")
				state := ui.NewSignalFunc(initial, sameLauncherState)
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
					return launchIndexedApp(app, launched.NativeHandle())
				}
				save := func(next launcherState) {
					path, err := launcherStatePath()
					if err != nil {
						log.Print(err)
						return
					}
					if err := writeLauncherState(path, next); err != nil {
						log.Print(err)
					}
				}
				launcherView(apps, status, state, run, func() { launched.Close() }, refresh, save, func(active bool, rows int) {
					next := launcherIdleHeight(area.Height)
					if active {
						next = launcherHeight(rows, area.Height)
					}
					if height != next {
						height = next
						launched.SetBounds(mygo.Rectangle{X: position.X, Y: position.Y, Width: width, Height: next})
					}
				}, func(fn func()) { focusInput = fn })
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
			focusInput = nil
		})
		present()
		launched.OnBlur(func() { launched.Close() })
	}
}

func launcherView(apps *ui.Signal[[]launchApp], status *ui.Signal[string], state *ui.Signal[launcherState],
	run func(launchApp) error, closeWindow, refresh func(), save func(launcherState), resize func(bool, int), bindFocus func(func())) {
	c := ui.Current()
	c.Root().Style(s.Background(s.Transparent))
	query := ui.NewSignal("")
	selectedID := ui.NewSignal("")
	iconsVersion := ui.NewSignal(0)
	var viewClosed atomic.Bool
	var iconRefresh atomic.Bool
	ui.OnCleanup(func() { viewClosed.Store(true) })
	iconDone := func() {
		if viewClosed.Load() || !iconRefresh.CompareAndSwap(false, true) {
			return
		}
		c.Post(func() {
			iconRefresh.Store(false)
			if !viewClosed.Load() {
				iconsVersion.Set(iconsVersion.Peek() + 1)
			}
		})
	}
	matches := ui.NewMemoFunc(func() []launchApp {
		if strings.TrimSpace(query.Get()) == "" {
			return nil
		}
		current := state.Get()
		return matchLaunchApps(apps.Get(), query.Get(), current.Pinned, current.Recent)
	}, slices.Equal)
	type layoutState struct {
		active bool
		rows   int
	}
	layout := ui.NewMemoFunc(func() layoutState {
		if strings.TrimSpace(query.Get()) == "" {
			return layoutState{}
		}
		return layoutState{active: true, rows: len(matches.Get())}
	}, func(a, b layoutState) bool { return a == b })
	var list *ui.ListElement[launchApp, string]
	var input *ui.TextInputElement
	updateState := func(next launcherState) {
		next = next.normalized()
		state.Set(next)
		save(next)
	}
	open := func(app launchApp) {
		if err := run(app); err != nil {
			log.Print(err)
			status.Set("无法启动「" + app.Name + "」")
			return
		}
		updateState(state.Peek().rememberRecent(app.AppID))
		closeWindow()
	}
	scrollTo := func(index int) {
		if list != nil && list.Valid() {
			list.ScrollTo(index, 0)
		}
	}
	selectAt := func(index int) {
		rows := matches.Get()
		if len(rows) == 0 {
			return
		}
		index = clamp(index, 0, len(rows)-1)
		selectedID.Set(rows[index].AppID)
		scrollTo(index)
	}
	move := func(delta int) {
		rows := matches.Get()
		if len(rows) == 0 {
			return
		}
		index := slices.IndexFunc(rows, func(app launchApp) bool { return app.AppID == selectedID.Peek() })
		if index < 0 {
			index = 0
		} else {
			index = clamp(index+delta, 0, len(rows)-1)
		}
		selectedID.Set(rows[index].AppID)
		scrollTo(index)
	}
	submit := func() {
		rows := matches.Get()
		if len(rows) == 0 {
			return
		}
		index := slices.IndexFunc(rows, func(app launchApp) bool { return app.AppID == selectedID.Peek() })
		if index < 0 {
			index = 0
		}
		open(rows[index])
	}
	ui.Shortcut(0, ui.KeyEscape, closeWindow)
	ui.Shortcut(0, ui.KeyF5, refresh)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(12), s.Gap(8),
		s.Radius(18), s.Background(shellColor), s.BorderWidth(1), s.BorderColor(edgeColor)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(40), s.Padding(0, 10), s.Gap(8), s.Align(s.Center),
			s.Radius(12), s.Background(buttonFill), s.BorderWidth(1), s.BorderColor(edgeColor)).Children(func() {
			ui.Icon(toolbarIcons["zoom"]).Style(s.Width(16), s.Height(16), s.NoShrink(true), s.TextColor(mutedColor))
			input = ui.TextInput(query).Placeholder("搜索应用、拼音或 /正则/").OnSubmit(submit).
				OnTextKey(func(event ui.TextKey) bool {
					switch {
					case event.Key == ui.KeyUp && event.Mods == 0:
						move(-1)
					case event.Key == ui.KeyDown && event.Mods == 0:
						move(1)
					case event.Key == ui.KeyTab && event.Mods == 0:
						move(1)
					case event.Key == ui.KeyTab && event.Mods == ui.Shift:
						move(-1)
					case event.Key == ui.KeyPageUp && event.Mods == 0:
						move(-(launcherMaxRows - 1))
					case event.Key == ui.KeyPageDown && event.Mods == 0:
						move(launcherMaxRows - 1)
					case event.Key == ui.KeyHome && (event.Mods == ui.Ctrl || (event.Mods == 0 && query.Peek() == "")):
						selectAt(0)
					case event.Key == ui.KeyEnd && (event.Mods == ui.Ctrl || (event.Mods == 0 && query.Peek() == "")):
						selectAt(len(matches.Peek()) - 1)
					default:
						return false
					}
					return true
				})
			input.Label("搜索应用")
			input.AutoFocus().Style(s.Grow(1), s.Height(s.Fill), s.Padding(0, 2), s.FontSize(14), s.Background(s.Transparent),
				s.BorderWidth(0), s.BorderColor(s.Transparent), s.Focused(s.BorderColor(s.Transparent)),
				s.Hover(s.BorderColor(s.Transparent)), s.TextColor(textColor))
			ui.Show(func() bool { return query.Get() != "" }, func() {
				ui.ButtonBase().Label("清除搜索").Tooltip("清除搜索").OnClick(func() {
					query.Set("")
					input.Focus()
				}).Style(s.Width(26), s.Height(26), s.NoShrink(true), s.Radius(8), s.Background(s.Transparent),
					s.Hover(s.Background(s.Hex("#343438"))), s.Cursor(s.CursorPointer)).Children(func() {
					ui.Icon(toolbarIcons["close"]).Style(s.Width(13), s.Height(13), s.TextColor(mutedColor))
				})
			})
		})
		ui.Show(func() bool { return strings.TrimSpace(query.Get()) != "" }, func() {
			ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
				ui.Show(func() bool { return len(matches.Get()) > 0 }, func() {
					list = ui.List(matches, func(app launchApp) string { return app.AppID }, func(app launchApp, row ui.ListRow) {
						if launcherIcons.get(app.AppID) == nil {
							launcherIcons.request(app.AppID, iconDone)
						}
						ui.Box().Style(s.Width(s.Fill), s.Height(launcherRowHeight), s.Padding(2, 0)).Children(func() {
							button := ui.ButtonBase().Label(app.Name).
								Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(5, 8), s.Gap(10), s.Justify(s.Start),
									s.Align(s.Center), s.NoShrink(false), s.Radius(10), s.BorderWidth(0),
									s.Cursor(s.CursorPointer),
									s.Background(func() s.Color {
										if selectedID.Get() == app.AppID {
											return s.Hex("#352D4A")
										}
										return s.Transparent
									})).
								OnHover(func(in bool) {
									if in {
										selectedID.Set(app.AppID)
									}
								}).
								OnPointer(func(event ui.PointerEvent) {
									if event.Kind == ui.PointerPress && event.Button == 1 {
										selectedID.Set(app.AppID)
									}
								}).
								OnClick(func() {
									selectedID.Set(app.AppID)
									open(app)
								}).
								ContextMenu(func(menu *ui.Menu) {
									selectedID.Set(app.AppID)
									current := state.Peek()
									if slices.Contains(current.Pinned, app.AppID) {
										menu.Item("取消固定").OnClick(func() {
											updateState(state.Peek().togglePinned(app.AppID))
										})
									} else {
										menu.Item("固定到顶部").OnClick(func() {
											updateState(state.Peek().togglePinned(app.AppID))
										})
									}
									if slices.Contains(current.Recent, app.AppID) {
										menu.Item("从最近使用中移除").OnClick(func() {
											updateState(state.Peek().forgetRecent(app.AppID))
										})
									}
								})
							button.Children(func() {
								ui.Box().Style(s.Width(34), s.Height(34), s.NoShrink(true), s.Radius(9),
									s.Background(buttonFill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
									ui.Show(func() bool {
										iconsVersion.Get()
										return launcherIcons.get(app.AppID) != nil
									}, func() {
										ui.Image(launcherIcons.get(app.AppID)).Fit(ui.Contain).Style(s.Width(26), s.Height(26))
									}, func() {
										ui.Text(launchAppGlyph(app.Name)).Style(s.TextColor(accent), s.FontSize(15), s.FontWeight(s.Bold))
									})
								})
								ui.Column().Style(s.Grow(1), s.Gap(1)).Children(func() {
									ui.Text(app.Name).Style(s.FontSize(13), s.SingleLine(true), s.TextColor(textColor))
									ui.Text(launchAppSubtitle(app)).Style(s.FontSize(11), s.SingleLine(true), s.TextColor(mutedColor))
								})
								ui.Show(func() bool {
									current := state.Get()
									return slices.Contains(current.Pinned, app.AppID) || slices.Contains(current.Recent, app.AppID)
								}, func() {
									ui.Text(func() string {
										current := state.Get()
										if slices.Contains(current.Pinned, app.AppID) {
											return "已固定"
										}
										if slices.Contains(current.Recent, app.AppID) {
											return "最近"
										}
										return ""
									}).Style(s.FontSize(10), s.NoShrink(true), s.Padding(3, 6), s.Radius(6),
										s.Background(s.Hex("#1B1B1E")), s.TextColor(mutedColor))
								})
							})
						})
					}).RowHeight(launcherRowHeight).Style(s.Width(s.Fill), s.Height(s.Fill))
				}, func() {
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(6)).Children(func() {
						ui.Icon(toolbarIcons["zoom"]).Style(s.Width(28), s.Height(28), s.TextColor(mutedColor), s.Opacity(0.55))
						ui.Text(func() string {
							if message := status.Get(); message != "" {
								return message
							}
							return "没有匹配的应用"
						}).Style(s.TextColor(textColor), s.FontSize(13))
						ui.Text(func() string {
							if status.Get() != "" {
								return "按 F5 重新读取开始菜单"
							}
							return "试试应用名、拼音首字母或 /正则/"
						}).Style(s.TextColor(mutedColor), s.FontSize(11))
					})
				})
			})
			ui.Row().Style(s.Width(s.Fill), s.Height(18), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(func() string {
					if message := status.Get(); message != "" {
						return message
					}
					return "↑↓ 选择 · PgUp/PgDn 翻页 · Enter 启动 · Esc 关闭"
				}).Style(s.Grow(1), s.FontSize(11), s.SingleLine(true), s.TextColor(mutedColor))
				ui.Text(func() string {
					return fmt.Sprintf("%d 个应用", len(matches.Get()))
				}).Style(s.FontSize(11), s.NoShrink(true), s.TextColor(mutedColor))
			})
		})
	})
	ui.Watch(query.Get, func(value, _ string) {
		if strings.TrimSpace(value) == "" {
			selectedID.Set("")
			return
		}
		rows := matches.Get()
		if len(rows) > 0 {
			selectedID.Set(rows[0].AppID)
		} else {
			selectedID.Set("")
		}
		scrollTo(0)
	})
	ui.WatchFunc(func() []launchApp { return matches.Get() }, func(rows, _ []launchApp) {
		index := slices.IndexFunc(rows, func(app launchApp) bool { return app.AppID == selectedID.Peek() })
		if index < 0 {
			if len(rows) > 0 {
				selectedID.Set(rows[0].AppID)
				index = 0
			} else {
				selectedID.Set("")
			}
		}
		if index >= 0 {
			scrollTo(index)
		}
	}, slices.Equal)
	ui.WatchFunc(func() layoutState { return layout.Get() }, func(current, _ layoutState) {
		resize(current.active, current.rows)
	}, func(a, b layoutState) bool { return a == b })
	bindFocus(func() {
		query.Set("")
		selectedID.Set("")
		scrollTo(0)
		input.Focus()
	})
}

func launchAppGlyph(name string) string {
	for _, r := range strings.TrimSpace(name) {
		return strings.ToUpper(string(r))
	}
	return "?"
}
