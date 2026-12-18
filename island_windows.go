package main

import (
	"fmt"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	collapseDelay    = 500 * time.Millisecond
	idleHideDelay    = 5 * time.Second
	focusDoneDelay   = 12 * time.Second
	wakePollInterval = 120 * time.Millisecond
	wakePollHits     = 2
)

var focusTimerRunning bool

type islandHooks struct {
	resize    func(bool)
	setShown  func(bool)
	wakePoint func() bool
	canWake   func() bool
}

type islandController struct {
	collapse        func()
	show            func()
	hide            func()
	windowHidden    func()
	windowShown     func()
	settingsChanged func()
}

func (controller *islandController) Collapse() {
	if controller != nil && controller.collapse != nil {
		controller.collapse()
	}
}

func (controller *islandController) Show() {
	if controller != nil && controller.show != nil {
		controller.show()
	}
}

func (controller *islandController) Hide() {
	if controller != nil && controller.hide != nil {
		controller.hide()
	}
}

func (controller *islandController) WindowHidden() {
	if controller != nil && controller.windowHidden != nil {
		controller.windowHidden()
	}
}

func (controller *islandController) WindowShown() {
	if controller != nil && controller.windowShown != nil {
		controller.windowShown()
	}
}

func (controller *islandController) SettingsChanged() {
	if controller != nil && controller.settingsChanged != nil {
		controller.settingsChanged()
	}
}

var (
	shellColor = s.Hex("#000000")
	edgeColor  = s.Hex("#323235")
	textColor  = s.Hex("#F7F7F8")
	mutedColor = s.Hex("#B7B7BE")
	accent     = s.Hex("#C3B1FF")
	buttonFill = s.Hex("#222225")
	buttonBase = s.Of(s.Padding(6, 12), s.Radius(15), s.Background(buttonFill),
		s.TextColor(textColor), s.BorderWidth(0), s.Hover(s.Background(s.Hex("#343438"))))
	islandEnter = s.Of(
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 150 * time.Millisecond}, Opacity: true, Pose: true}),
		s.Enter(s.Opacity(0), s.Scale(0.98)),
	)
)

type focusTimer struct {
	minutes   int
	remaining time.Duration
	deadline  time.Time
	finished  bool
}

func (timer focusTimer) left(now time.Time) time.Duration {
	if timer.deadline.IsZero() {
		return timer.remaining
	}
	return max(0, min(timer.remaining, timer.deadline.Sub(now.Round(0))))
}

func (timer focusTimer) label() string {
	switch {
	case timer.finished:
		return "专注完成"
	case !timer.deadline.IsZero():
		return "专注中"
	case timer.remaining < time.Duration(timer.minutes)*time.Minute:
		return "已暂停"
	default:
		return "专注计时"
	}
}

func countdown(remaining time.Duration) string {
	seconds := int((remaining + time.Second - 1) / time.Second)
	return fmt.Sprintf("%02d:%02d", seconds/60, seconds%60)
}

func islandView(window func() *mygo.Window, screenshot func() error, settings, launcher func(), hooks islandHooks) *islandController {
	if hooks.resize == nil {
		hooks.resize = func(bool) {}
	}
	if hooks.setShown == nil {
		hooks.setShown = func(bool) {}
	}
	if hooks.wakePoint == nil {
		hooks.wakePoint = func() bool { return false }
	}
	if hooks.canWake == nil {
		hooks.canWake = func() bool { return true }
	}
	context := ui.Current()
	ui.Current().Root().Style(s.Background(s.Transparent))
	expanded := ui.NewSignal(false)
	captureStatus := ui.NewSignal("")
	now := ui.NewSignal(time.Now())
	power := ui.NewSignal(powerLabel())
	timer := ui.NewSignal(focusTimer{minutes: 25, remaining: 25 * time.Minute})
	left := ui.NewMemo(func() time.Duration { return timer.Get().left(now.Get()) })
	focusTimerRunning = false
	visible := true
	sleeping := false
	hovered := false
	wakeHits := 0
	var cancelCollapse, cancelIdle, cancelWake func()
	var scheduleIdleAfter func(time.Duration)
	var sleepIsland func()
	var wakeIsland func(bool)
	var pollWake, startWakePoll func()
	var setExpanded func(bool)
	stopIdle := func() {
		if cancelIdle != nil {
			cancelIdle()
			cancelIdle = nil
		}
	}
	stopCollapse := func() {
		if cancelCollapse != nil {
			cancelCollapse()
			cancelCollapse = nil
		}
	}
	stopWakePoll := func() {
		if cancelWake != nil {
			cancelWake()
			cancelWake = nil
		}
		wakeHits = 0
	}
	timerActive := func() bool {
		current := timer.Peek()
		total := time.Duration(current.minutes) * time.Minute
		return !current.deadline.IsZero() || (current.remaining < total && !current.finished)
	}
	sleepIsland = func() {
		if !visible || expanded.Peek() || !localSettings.AutoHide || timerActive() {
			return
		}
		stopIdle()
		stopCollapse()
		visible = false
		sleeping = true
		hovered = false
		stopWakePoll()
		hooks.setShown(false)
		if sleeping && !visible && cancelWake == nil {
			startWakePoll()
		}
	}
	scheduleIdleAfter = func(delay time.Duration) {
		stopIdle()
		if !localSettings.AutoHide || !visible || expanded.Peek() || timerActive() {
			return
		}
		cancelIdle = context.After(delay, func() {
			cancelIdle = nil
			if !localSettings.AutoHide || !visible || expanded.Peek() || timerActive() {
				return
			}
			if hovered || hooks.wakePoint() {
				scheduleIdleAfter(idleHideDelay)
				return
			}
			sleepIsland()
		})
	}
	wakeIsland = func(expand bool) {
		wasVisible := visible
		sleeping = false
		stopWakePoll()
		if expand {
			stopCollapse()
			visible = true
			if !expanded.Peek() {
				expanded.Set(true)
				hooks.resize(true)
			}
			if !wasVisible {
				hooks.setShown(true)
			}
			return
		}
		visible = true
		if !wasVisible {
			hooks.setShown(true)
		}
		if !expanded.Peek() {
			scheduleIdleAfter(idleHideDelay)
		}
	}
	pollWake = func() {
		cancelWake = nil
		if visible || !sleeping || !localSettings.AutoHide {
			wakeHits = 0
			return
		}
		if hooks.canWake() && hooks.wakePoint() {
			wakeHits++
			if wakeHits >= wakePollHits {
				wakeHits = 0
				wakeIsland(false)
				return
			}
		} else {
			wakeHits = 0
		}
		cancelWake = context.After(wakePollInterval, pollWake)
	}
	startWakePoll = func() {
		stopWakePoll()
		cancelWake = context.After(wakePollInterval, pollWake)
	}
	setExpanded = func(open bool) {
		if open && (!visible || sleeping) {
			wakeIsland(true)
			return
		}
		stopCollapse()
		if expanded.Peek() == open {
			if !open && visible {
				scheduleIdleAfter(idleHideDelay)
			}
			return
		}
		expanded.Set(open)
		hooks.resize(open)
		if open {
			stopIdle()
		} else if visible {
			scheduleIdleAfter(idleHideDelay)
		}
	}
	collapse := func() { setExpanded(false) }
	setTimer := func(value focusTimer) {
		wasRunning := focusTimerRunning
		running := !value.deadline.IsZero()
		timer.Set(value)
		focusTimerRunning = running
		switch {
		case running:
			stopIdle()
		case wasRunning && value.finished:
			scheduleIdleAfter(focusDoneDelay)
		case visible && !expanded.Peek() && !timerActive():
			scheduleIdleAfter(idleHideDelay)
		}
	}

	reset := func(minutes int) {
		setTimer(focusTimer{minutes: minutes, remaining: time.Duration(minutes) * time.Minute})
	}
	toggle := func() {
		current := timer.Peek()
		at := time.Now()
		switch {
		case !current.deadline.IsZero():
			current.remaining = current.left(at)
			current.deadline = time.Time{}
			current.finished = current.remaining == 0
		case current.finished:
			current.remaining = time.Duration(current.minutes) * time.Minute
			current.finished = false
			current.deadline = at.Round(0).Add(current.remaining)
		default:
			current.deadline = at.Round(0).Add(current.remaining)
		}
		now.Set(at)
		setTimer(current)
	}
	nextPower := time.Now().Add(15 * time.Second)
	var tick func()
	tick = func() {
		at := time.Now()
		now.Set(at)
		current := timer.Peek()
		if !current.deadline.IsZero() && current.left(at) == 0 {
			current.remaining = 0
			current.deadline = time.Time{}
			current.finished = true
			setTimer(current)
		}
		if !at.Before(nextPower) {
			power.Set(powerLabel())
			nextPower = at.Add(15 * time.Second)
		}
		context.After(time.Second, tick)
	}
	context.After(time.Second, tick)

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).OnHover(func(inside bool) {
		hovered = inside
		if inside {
			stopCollapse()
			stopIdle()
			return
		}
		if expanded.Peek() {
			stopCollapse()
			cancelCollapse = context.After(collapseDelay, func() {
				cancelCollapse = nil
				collapse()
			})
			return
		}
		if visible {
			scheduleIdleAfter(idleHideDelay)
		}
	}).Children(func() {
		ui.Shortcut(0, ui.KeyEscape, collapse)
		ui.Show(expanded.Get, func() {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16, 20), s.Gap(10),
				s.Background(shellColor), s.Radius(32), s.BorderWidth(1), s.BorderColor(edgeColor), islandEnter).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Text(func() string { return timer.Get().label() }).
						Style(s.Grow(1), s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(accent))
					ui.Button("启动应用").Style(buttonBase).OnClick(launcher)
					ui.Button("收起").Style(buttonBase).OnClick(collapse)
				})
				ui.Text(func() string { return countdown(left.Get()) }).
					Style(s.FontSize(36), s.FontWeight(s.Bold), s.TextColor(textColor))
				ui.ProgressBar(func() float64 {
					total := time.Duration(timer.Get().minutes) * time.Minute
					return 1 - float64(left.Get())/float64(total)
				}).Label("专注进度").Style(s.Width(s.Fill), s.Height(5),
					s.Background(buttonFill), s.TextColor(accent))
				ui.Row().Style(s.Gap(8)).Children(func() {
					for _, minutes := range []int{5, 15, 25} {
						ui.Button(fmt.Sprintf("%d 分钟", minutes)).Style(buttonBase,
							s.BorderWidth(1), s.BorderColor(func() s.Color {
								if timer.Get().minutes == minutes {
									return accent
								}
								return buttonFill
							})).Disabled(func() bool { return !timer.Get().deadline.IsZero() }).
							OnClick(func() { reset(minutes) })
					}
				})
				ui.Row().Style(s.Gap(8)).Children(func() {
					ui.Button(func() string {
						current := timer.Get()
						switch {
						case !current.deadline.IsZero():
							return "暂停"
						case current.finished:
							return "再来一次"
						case current.remaining < time.Duration(current.minutes)*time.Minute:
							return "继续"
						default:
							return "开始"
						}
					}).Style(buttonBase, s.Grow(1), s.Background(accent), s.TextColor(shellColor),
						s.Hover(s.Background(s.Hex("#DBD0FF")))).OnClick(toggle)
					ui.Button("重置").Style(buttonBase).OnClick(func() { reset(timer.Peek().minutes) })
				})
				ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Text(func() string { return now.Get().Format("01月02日 · 15:04") }).
						Style(s.Grow(1), s.FontSize(12), s.TextColor(mutedColor))
					ui.Text(power).Style(s.FontSize(12), s.TextColor(mutedColor))
					ui.Button("设置").Style(buttonBase).OnClick(settings)
					ui.Button("退出").Style(buttonBase).OnClick(func() { mygo.App.Quit() })
				})
				captureToolbar(window, screenshot, captureStatus)
			})
		}, func() {
			ui.Button("").Label("展开浮岛").Style(buttonBase, s.Width(s.Fill), s.Height(s.Fill),
				s.Padding(0, 14), s.Gap(8), s.Radius(19), s.Background(shellColor),
				s.BorderWidth(1), s.BorderColor(edgeColor), s.Hover(s.Background(s.Hex("#111113"))), islandEnter).
				OnClick(func() { setExpanded(true) }).Children(func() {
				ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(accent))
				ui.Text(func() string {
					if label := timer.Get().label(); label != "专注计时" {
						return label
					}
					return now.Get().Format("15:04")
				}).Style(s.Grow(1), s.TextColor(textColor), s.FontSize(13), s.FontWeight(s.Bold))
				ui.Text(func() string {
					current := timer.Get()
					if current.finished {
						return now.Get().Format("15:04")
					}
					if current.label() != "专注计时" {
						return countdown(left.Get())
					}
					return power.Get()
				}).Style(s.TextColor(mutedColor), s.FontSize(12))
			})
		})
	})
	scheduleIdleAfter(idleHideDelay)
	return &islandController{
		collapse: collapse,
		show:     func() { wakeIsland(false) },
		hide: func() {
			sleeping = false
			hovered = false
			visible = false
			stopCollapse()
			stopIdle()
			stopWakePoll()
			if expanded.Peek() {
				expanded.Set(false)
				hooks.resize(false)
			}
			hooks.setShown(false)
		},
		windowHidden: func() {
			stopCollapse()
			if expanded.Peek() {
				expanded.Set(false)
				hooks.resize(false)
			}
			visible = false
			hovered = false
			stopIdle()
			if sleeping && localSettings.AutoHide {
				if cancelWake == nil {
					startWakePoll()
				}
			} else {
				stopWakePoll()
			}
		},
		windowShown: func() {
			visible = true
			sleeping = false
			stopWakePoll()
			if !expanded.Peek() {
				scheduleIdleAfter(idleHideDelay)
			}
		},
		settingsChanged: func() {
			if !localSettings.AutoHide {
				stopIdle()
				stopWakePoll()
				if sleeping {
					wakeIsland(false)
				}
				return
			}
			if sleeping {
				if cancelWake == nil {
					startWakePoll()
				}
				return
			}
			if visible && !expanded.Peek() {
				scheduleIdleAfter(idleHideDelay)
			}
		},
	}
}
