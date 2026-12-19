package main

import (
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	collapseDelay    = 500 * time.Millisecond
	idleHideDelay    = 5 * time.Second
	focusDoneDelay   = 12 * time.Second
	noticeDuration   = 2500 * time.Millisecond
	wakePollInterval = 120 * time.Millisecond
	wakePollHits     = 2
)

var focusTimerRunning bool

type islandHooks struct {
	resize     func(bool)
	setShown   func(bool)
	wakePoint  func() bool
	canWake    func() bool
	monitor    systemMonitorFeed
	activities activityFeed
	runOnMain  func(func())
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
	mediaToggleBase = s.Of(iconButtonBase, s.Width(42), s.Background(s.Hex("#302A40")), s.TextColor(accent))
	islandEnter     = s.Of(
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

func islandIcon(name string) *ui.SVG {
	if icon, ok := toolbarIcons[name]; ok {
		return icon
	}
	return toolbarIcons["activity"]
}

func islandControlButton(label func() string, tip string, icon func() *ui.SVG, disabled func() bool, onClick func(), style ...s.Attr) ui.Element {
	if disabled == nil {
		disabled = func() bool { return false }
	}
	return ui.ButtonBase().Label(label).Tooltip(tip).Style(style...).Disabled(disabled).OnClick(onClick).
		Children(func() { ui.Icon(icon).Style(s.Width(17), s.Height(17)) })
}

func mediaProgressValue(media mediaState) float64 {
	if media.Duration <= 0 {
		return 0
	}
	return max(0, min(1, float64(media.Position)/float64(media.Duration)))
}

func mediaTimeText(media mediaState) string {
	if media.Duration <= 0 {
		return ""
	}
	return formatActivityTime(media.Position) + " / " + formatActivityTime(media.Duration)
}

func mediaCompactText(media mediaState) string {
	if text := mediaTimeText(media); text != "" {
		return text
	}
	if media.Playing {
		return "播放中"
	}
	return "已暂停"
}

func primaryActivity(items []liveActivity) (liveActivity, bool) {
	var running liveActivity
	hasRunning := false
	for _, item := range items {
		if item.State == "running" && (!hasRunning || item.Updated.After(running.Updated)) {
			running, hasRunning = item, true
		}
	}
	if hasRunning {
		return running, true
	}
	if len(items) == 0 {
		return liveActivity{}, false
	}
	latest := items[0]
	for _, item := range items[1:] {
		if item.Updated.After(latest.Updated) {
			latest = item
		}
	}
	return latest, true
}

func activityProgressValue(item liveActivity) float64 {
	if item.State != "running" {
		return 1
	}
	if item.Progress < 0 {
		return -1
	}
	return max(0, min(1, item.Progress))
}

func activitySummary(item liveActivity) string {
	switch item.State {
	case "done":
		return "完成"
	case "error":
		return "失败"
	}
	if item.Progress >= 0 {
		return fmt.Sprintf("%d%%", int(item.Progress*100+0.5))
	}
	return "进行中"
}

func activityCompactText(item liveActivity) string {
	if item.State == "running" && item.Detail != "" {
		return item.Detail
	}
	return activitySummary(item)
}

func activityIconName(item liveActivity) string {
	switch item.State {
	case "done":
		return "check"
	case "error":
		return "alert"
	default:
		return "activity"
	}
}

func activityColor(item liveActivity) s.Color {
	switch item.State {
	case "done":
		return s.Hex("#7BDFA0")
	case "error":
		return s.Hex("#FF7A8A")
	default:
		return accent
	}
}

type compactKind uint8

const (
	compactIdle compactKind = iota
	compactNotice
	compactActivity
	compactMedia
)

var islandCardBase = s.Of(
	s.Width(s.Fill), s.Background(s.Hex("#151518")), s.BorderWidth(1), s.BorderColor(edgeColor),
	s.Radius(16), s.Padding(10), s.Gap(8),
)

func islandNoticeBanner(notice *ui.Signal[systemNotice]) ui.Element {
	return ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Padding(8, 12),
		s.Radius(14), s.Background(s.Hex("#302A40"))).Children(func() {
		ui.Icon(func() *ui.SVG { return islandIcon(notice.Get().Icon) }).
			Style(s.Width(17), s.Height(17), s.TextColor(accent))
		ui.Text(func() string { return notice.Get().Text }).
			Style(s.Grow(1), s.FontSize(12), s.TextColor(textColor))
	})
}

func islandMediaCard(media *ui.Signal[mediaState], monitor systemMonitorFeed) ui.Element {
	controlDisabled := func(can func(mediaState) bool) func() bool {
		return func() bool { return monitor == nil || !can(media.Get()) }
	}
	mediaToggle := s.Of(iconButtonBase, s.Width(44), s.Background(s.Hex("#302A40")), s.TextColor(accent))
	return ui.Column().Style(islandCardBase).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Icon(toolbarIcons["music"]).Style(s.Width(20), s.Height(20), s.TextColor(accent))
			ui.Column().Style(s.Grow(1), s.Gap(1)).Children(func() {
				ui.Text(func() string { return media.Get().Title }).
					Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(textColor))
				ui.Text(func() string {
					if artist := media.Get().Artist; artist != "" {
						return artist
					}
					return mediaCompactText(media.Get())
				}).Style(s.FontSize(11), s.TextColor(mutedColor))
			})
			ui.Text(func() string { return mediaTimeText(media.Get()) }).
				Style(s.FontSize(11), s.TextColor(mutedColor))
		})
		ui.Show(func() bool { return media.Get().Duration > 0 }, func() {
			ui.ProgressBar(func() float64 { return mediaProgressValue(media.Get()) }).
				Style(s.Width(s.Fill), s.Height(4), s.Background(buttonFill), s.TextColor(accent))
		})
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			islandControlButton(
				func() string { return "上一首" }, "上一首",
				func() *ui.SVG { return toolbarIcons["previous"] },
				controlDisabled(func(state mediaState) bool { return state.CanPrevious }),
				func() {
					if monitor != nil {
						monitor.previousMedia()
					}
				}, iconButtonBase)
			islandControlButton(
				func() string {
					if media.Get().Playing {
						return "暂停媒体"
					}
					return "播放媒体"
				}, "播放或暂停", func() *ui.SVG {
					if media.Get().Playing {
						return toolbarIcons["pause"]
					}
					return toolbarIcons["play"]
				}, controlDisabled(func(state mediaState) bool { return state.CanToggle }),
				func() {
					if monitor != nil {
						monitor.toggleMedia()
					}
				}, mediaToggle)
			islandControlButton(
				func() string { return "下一首" }, "下一首",
				func() *ui.SVG { return toolbarIcons["next"] },
				controlDisabled(func(state mediaState) bool { return state.CanNext }),
				func() {
					if monitor != nil {
						monitor.nextMedia()
					}
				}, iconButtonBase)
			ui.Text(func() string {
				if media.Get().Playing {
					return "正在播放"
				}
				return "已暂停"
			}).Style(s.Grow(1), s.FontSize(11), s.TextColor(mutedColor), s.Align(s.End))
		})
	})
}

func islandActivityCard(activities *ui.Signal[[]liveActivity]) ui.Element {
	return ui.Column().Style(islandCardBase).Children(func() {
		ui.Text("实时活动").Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(accent))
		ui.For(activities, func(item liveActivity) string { return item.ID }, func(item liveActivity) {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Icon(islandIcon(activityIconName(item))).
					Style(s.Width(17), s.Height(17), s.TextColor(activityColor(item)))
				ui.Column().Style(s.Grow(1), s.Gap(1)).Children(func() {
					ui.Text(item.Title).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(textColor))
					if item.Detail != "" {
						ui.Text(item.Detail).Style(s.FontSize(11), s.TextColor(mutedColor))
					}
				})
				ui.Text(activitySummary(item)).Style(s.FontSize(11), s.TextColor(activityColor(item)))
			})
			if item.State == "running" {
				ui.ProgressBar(activityProgressValue(item)).Style(s.Width(s.Fill), s.Height(4),
					s.Background(buttonFill), s.TextColor(activityColor(item)))
			}
		})
	})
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
	post := func(fn func()) {
		if hooks.runOnMain != nil {
			hooks.runOnMain(fn)
			return
		}
		fn()
	}
	context := ui.Current()
	ui.Current().Root().Style(s.Background(s.Transparent))
	expanded := ui.NewSignal(false)
	captureStatus := ui.NewSignal("")
	now := ui.NewSignal(time.Now())
	power := ui.NewSignal(powerLabel())
	timer := ui.NewSignal(focusTimer{minutes: 25, remaining: 25 * time.Minute})
	media := ui.NewSignal(mediaState{})
	activities := ui.NewSignalFunc([]liveActivity(nil), slices.Equal)
	notice := ui.NewSignal(systemNotice{})
	noticeVisible := ui.NewSignal(false)
	config := ui.NewSignal(localSettings)
	left := ui.NewMemo(func() time.Duration { return timer.Get().left(now.Get()) })
	focusTimerRunning = false
	visible := true
	sleeping := false
	hovered := false
	wakeHits := 0
	var cancelCollapse, cancelIdle, cancelWake, cancelNotice func()
	var scheduleIdleAfter func(time.Duration)
	var sleepIsland func()
	var wakeIsland func(bool)
	var pollWake, startWakePoll func()
	var setExpanded func(bool)
	var wakeForContent, refreshIdle func()
	var noticeQueue []systemNotice
	noticeActive := false
	var showNextNotice, clearNotices func()
	var pushNotices func([]systemNotice)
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
	runningActivity := func() bool {
		for _, item := range activities.Peek() {
			if item.State == "running" {
				return true
			}
		}
		return false
	}
	keepAwake := func() bool {
		settings := config.Peek()
		currentMedia := media.Peek()
		return timerActive() || noticeVisible.Peek() ||
			(settings.MediaCapsule && currentMedia.Available && currentMedia.Playing) ||
			(settings.LiveActivities && runningActivity())
	}
	sleepIsland = func() {
		if !visible || expanded.Peek() || !config.Peek().AutoHide || keepAwake() {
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
		if !config.Peek().AutoHide || !visible || expanded.Peek() || keepAwake() {
			return
		}
		cancelIdle = context.After(delay, func() {
			cancelIdle = nil
			if !config.Peek().AutoHide || !visible || expanded.Peek() || keepAwake() {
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
			refreshIdle()
		}
	}
	wakeForContent = func() {
		if !visible && sleeping {
			wakeIsland(false)
		}
	}
	refreshIdle = func() {
		stopIdle()
		if visible && !expanded.Peek() && !keepAwake() {
			scheduleIdleAfter(idleHideDelay)
		}
	}
	showNextNotice = func() {
		if noticeActive {
			return
		}
		if len(noticeQueue) == 0 {
			noticeVisible.Set(false)
			refreshIdle()
			return
		}
		next := noticeQueue[0]
		noticeQueue = noticeQueue[1:]
		noticeActive = true
		notice.Set(next)
		noticeVisible.Set(true)
		stopIdle()
		wakeForContent()
		cancelNotice = context.After(noticeDuration, func() {
			cancelNotice = nil
			noticeActive = false
			showNextNotice()
		})
	}
	clearNotices = func() {
		noticeQueue = nil
		if cancelNotice != nil {
			cancelNotice()
			cancelNotice = nil
		}
		noticeActive = false
		noticeVisible.Set(false)
		refreshIdle()
	}
	pushNotices = func(list []systemNotice) {
		if len(list) == 0 || !config.Peek().SystemNotices {
			return
		}
		noticeQueue = append(noticeQueue, list...)
		showNextNotice()
	}
	pollWake = func() {
		cancelWake = nil
		if visible || !sleeping || !config.Peek().AutoHide {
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
				refreshIdle()
			}
			return
		}
		expanded.Set(open)
		hooks.resize(open)
		if open {
			stopIdle()
		} else if visible {
			refreshIdle()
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
		default:
			refreshIdle()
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
		if hooks.activities != nil {
			hooks.activities.prune(at)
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
			refreshIdle()
		}
	}).Children(func() {
		ui.Shortcut(0, ui.KeyEscape, collapse)
		ui.Show(expanded.Get, func() {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(14, 18), s.Gap(8),
				s.Background(shellColor), s.Radius(32), s.BorderWidth(1), s.BorderColor(edgeColor), islandEnter).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Text(func() string { return timer.Get().label() }).
						Style(s.Grow(1), s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(accent))
					ui.Button("启动应用").Style(buttonBase).OnClick(launcher)
					ui.Button("收起").Style(buttonBase).OnClick(collapse)
				})
				ui.Text(func() string { return countdown(left.Get()) }).
					Style(s.FontSize(34), s.FontWeight(s.Bold), s.TextColor(textColor))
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
				ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Gap(8)).Children(func() {
					ui.Show(noticeVisible.Get, func() {
						islandNoticeBanner(notice)
					})
					ui.Show(func() bool {
						current := config.Get()
						return current.MediaCapsule && media.Get().Available
					}, func() {
						islandMediaCard(media, hooks.monitor)
					})
					ui.Show(func() bool {
						return config.Get().LiveActivities && len(activities.Get()) > 0
					}, func() {
						islandActivityCard(activities)
					})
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
				ui.DynamicOn(func() compactKind {
					if noticeVisible.Get() {
						return compactNotice
					}
					settings := config.Get()
					if settings.LiveActivities {
						if _, ok := primaryActivity(activities.Get()); ok {
							return compactActivity
						}
					}
					if settings.MediaCapsule && media.Get().Available {
						return compactMedia
					}
					return compactIdle
				}, func(kind compactKind) {
					switch kind {
					case compactNotice:
						ui.Icon(func() *ui.SVG { return islandIcon(notice.Get().Icon) }).
							Style(s.Width(17), s.Height(17), s.TextColor(accent))
						ui.Text(func() string { return notice.Get().Text }).
							Style(s.Grow(1), s.TextColor(textColor), s.FontSize(13), s.FontWeight(s.Bold))
					case compactActivity:
						ui.Icon(func() *ui.SVG {
							item, _ := primaryActivity(activities.Get())
							return islandIcon(activityIconName(item))
						}).Style(s.Width(17), s.Height(17), s.TextColor(func() s.Color {
							item, _ := primaryActivity(activities.Get())
							return activityColor(item)
						}))
						ui.Column().Style(s.Grow(1), s.Gap(0)).Children(func() {
							ui.Text(func() string {
								item, _ := primaryActivity(activities.Get())
								return item.Title
							}).Style(s.TextColor(textColor), s.FontSize(12), s.FontWeight(s.Bold))
							ui.Text(func() string {
								item, _ := primaryActivity(activities.Get())
								return activityCompactText(item)
							}).Style(s.TextColor(mutedColor), s.FontSize(10))
						})
						ui.Show(func() bool {
							item, ok := primaryActivity(activities.Get())
							return ok && item.State == "running" && item.Progress >= 0
						}, func() {
							ui.ProgressBar(func() float64 {
								item, _ := primaryActivity(activities.Get())
								return activityProgressValue(item)
							}).Style(s.Width(56), s.Height(4), s.Background(buttonFill), s.TextColor(func() s.Color {
								item, _ := primaryActivity(activities.Get())
								return activityColor(item)
							}))
						})
					case compactMedia:
						ui.Icon(toolbarIcons["music"]).
							Style(s.Width(17), s.Height(17), s.TextColor(accent))
						ui.Column().Style(s.Grow(1), s.Gap(0)).Children(func() {
							ui.Text(func() string { return media.Get().Title }).
								Style(s.TextColor(textColor), s.FontSize(12), s.FontWeight(s.Bold))
							ui.Text(func() string {
								current := media.Get()
								if current.Artist != "" {
									return current.Artist
								}
								return mediaCompactText(current)
							}).Style(s.TextColor(mutedColor), s.FontSize(10))
						})
						ui.Show(func() bool { return media.Get().Duration > 0 }, func() {
							ui.ProgressBar(func() float64 { return mediaProgressValue(media.Get()) }).
								Style(s.Width(56), s.Height(4), s.Background(buttonFill), s.TextColor(accent))
						})
					default:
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
					}
				})
			})
		})
	})
	refreshIdle()
	var monitorInitialized bool
	var lastSnapshot systemSnapshot
	if hooks.monitor != nil {
		hooks.monitor.setCallback(func(snapshot systemSnapshot) {
			post(func() {
				media.Set(snapshot.Media)
				if snapshot.Power.Label != "" {
					power.Set(snapshot.Power.Label)
				}
				if monitorInitialized && config.Peek().SystemNotices {
					pushNotices(noticesBetween(lastSnapshot, snapshot))
				}
				monitorInitialized = true
				lastSnapshot = snapshot
				if config.Peek().MediaCapsule && snapshot.Media.Available && snapshot.Media.Playing {
					stopIdle()
					wakeForContent()
				} else {
					refreshIdle()
				}
			})
		})
	}
	if hooks.activities != nil {
		hooks.activities.subscribe(func(items []liveActivity) {
			post(func() {
				activities.Set(slices.Clone(items))
				if !config.Peek().LiveActivities {
					refreshIdle()
					return
				}
				if len(items) > 0 {
					wakeForContent()
				}
				if runningActivity() {
					stopIdle()
				} else {
					refreshIdle()
				}
			})
		})
	}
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
			if sleeping && config.Peek().AutoHide {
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
				refreshIdle()
			}
		},
		settingsChanged: func() {
			config.Set(localSettings)
			if !localSettings.SystemNotices {
				clearNotices()
			}
			if !localSettings.AutoHide {
				stopIdle()
				stopWakePoll()
				if sleeping {
					wakeIsland(false)
				}
				return
			}
			if sleeping {
				if keepAwake() {
					wakeIsland(false)
					return
				}
				if cancelWake == nil {
					startWakePoll()
				}
				return
			}
			if visible && !expanded.Peek() {
				refreshIdle()
			}
		},
	}
}
