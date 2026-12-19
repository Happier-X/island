package main

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestIslandLeavesWindowCornersTransparent(t *testing.T) {
	tester := ui.NewTester(func() {
		islandView(nil, nil, nil, nil, islandHooks{})
	}, 320, 38)
	tester.Advance(200 * time.Millisecond)
	rendered := tester.Image()
	for _, point := range [][2]int{{0, 0}, {319, 0}, {0, 37}, {319, 37}} {
		if pixel := rendered.RGBAAt(point[0], point[1]); pixel.A != 0 {
			t.Errorf("corner %v is opaque: %v", point, pixel)
		}
	}
	if pixel := rendered.RGBAAt(160, 6); pixel.A != 255 || pixel.R > 24 || pixel.G > 24 || pixel.B > 24 {
		t.Errorf("center of capsule should be opaque and dark: %v", pixel)
	}
}

func TestIslandAutoCollapseCancelsWhenPointerReturns(t *testing.T) {
	expanded := false
	visible := true
	var island *islandController
	tester := ui.NewTester(func() {
		island = islandView(nil, nil, nil, nil, islandHooks{
			resize:   func(open bool) { expanded = open },
			setShown: func(shown bool) { visible = shown },
		})
	}, 400, 440)
	if err := tester.Click("展开浮岛"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("开始"); err != nil {
		t.Fatal(err)
	}
	tester.MoveTo(ui.Point{X: -10, Y: -10})
	tester.Advance(collapseDelay / 2)
	if !expanded {
		t.Fatal("island collapsed before the pointer-left delay")
	}
	tester.MoveTo(ui.Point{X: 100, Y: 70})
	tester.Advance(collapseDelay)
	if !expanded {
		t.Fatal("returning pointer did not cancel the scheduled collapse")
	}
	tester.MoveTo(ui.Point{X: -10, Y: -10})
	tester.Advance(collapseDelay + time.Millisecond)
	if expanded || !slices.Contains(tester.Texts(), "专注中") {
		t.Fatalf("auto-collapse should leave the focus timer running: expanded=%v, texts=%v", expanded, tester.Texts())
	}
	tester.Advance(idleHideDelay * 2)
	if !visible {
		t.Fatal("focus timer should keep the capsule visible")
	}
	if err := tester.Click("展开浮岛"); err != nil {
		t.Fatal(err)
	}
	island.Collapse()
	tester.Frame()
	if expanded {
		t.Fatal("immediate collapse should close the expanded panel")
	}
}

func TestIslandAutoHidesIdleCapsuleAndWakesOnHover(t *testing.T) {
	visible := true
	pointInZone := false
	var island *islandController
	tester := ui.NewTester(func() {
		island = islandView(nil, nil, nil, nil, islandHooks{
			setShown:  func(shown bool) { visible = shown },
			wakePoint: func() bool { return pointInZone },
		})
	}, 320, 38)
	tester.Advance(idleHideDelay + time.Millisecond)
	if visible {
		t.Fatal("idle capsule should auto-hide")
	}
	tester.Advance(wakePollInterval * 4)
	if visible {
		t.Fatal("capsule should stay hidden while the pointer is away")
	}
	pointInZone = true
	tester.Advance(wakePollInterval + time.Millisecond)
	if visible {
		t.Fatal("capsule should wait for the pointer to dwell in the wake zone")
	}
	tester.Advance(wakePollInterval + time.Millisecond)
	if !visible {
		t.Fatal("moving the pointer into the wake zone should show the capsule")
	}
	pointInZone = false
	island.Hide()
	if visible {
		t.Fatal("manual hide should hide the capsule")
	}
	tester.Advance(wakePollInterval * 4)
	if visible {
		t.Fatal("manually hidden capsule should not wake on hover")
	}
	island.Show()
	if !visible {
		t.Fatal("show should restore the capsule")
	}
}

func TestIslandWakeZoneCoversTopCenter(t *testing.T) {
	area := mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1040}
	bounds := mygo.Rectangle{X: 800, Y: 8, Width: 320, Height: 38}
	zone := islandWakeZone(bounds, area)
	for _, point := range []mygo.Point{{X: 960, Y: 0}, {X: 800, Y: 8}, {X: 1119, Y: 45}} {
		if !islandPointIn(point, zone) {
			t.Fatalf("point %v should be inside wake zone %+v", point, zone)
		}
	}
	if islandPointIn(mygo.Point{X: 100, Y: 0}, zone) {
		t.Fatalf("distant point should be outside wake zone %+v", zone)
	}
}

type fakeSystemMonitor struct {
	callback func(systemSnapshot)
	commands []mediaCommand
}

func (m *fakeSystemMonitor) setCallback(fn func(systemSnapshot)) { m.callback = fn }

func (m *fakeSystemMonitor) emit(snapshot systemSnapshot) {
	if m.callback != nil {
		m.callback(snapshot)
	}
}

func (m *fakeSystemMonitor) toggleMedia()   { m.commands = append(m.commands, mediaToggle) }
func (m *fakeSystemMonitor) nextMedia()     { m.commands = append(m.commands, mediaNext) }
func (m *fakeSystemMonitor) previousMedia() { m.commands = append(m.commands, mediaPrevious) }

func baselineSystemSnapshot() systemSnapshot {
	return systemSnapshot{
		Power:       powerStatus{Known: true, ACLine: true, HasBattery: true, Percent: 80, Label: "接通电源 · 80%"},
		Network:     networkState{Name: "Home", Level: 3},
		Volume:      0.5,
		VolumeKnown: true,
	}
}

func playingSystemSnapshot() systemSnapshot {
	snapshot := baselineSystemSnapshot()
	snapshot.Media = mediaState{
		Available: true, Title: "Test Song", Artist: "Test Artist", Playing: true,
		CanPrevious: true, CanToggle: true, CanNext: true,
		Position: 30 * time.Second, Duration: 120 * time.Second,
	}
	return snapshot
}

func TestIslandMediaCapsuleKeepsAwakeWhilePlaying(t *testing.T) {
	monitor := &fakeSystemMonitor{}
	visible := true
	tester := ui.NewTester(func() {
		islandView(nil, nil, nil, nil, islandHooks{
			monitor:  monitor,
			setShown: func(shown bool) { visible = shown },
		})
	}, 320, 38)
	monitor.emit(playingSystemSnapshot())
	tester.Frame()
	if !slices.Contains(tester.Texts(), "Test Song") || !slices.Contains(tester.Texts(), "Test Artist") {
		t.Fatalf("media capsule should show track details: %v", tester.Texts())
	}
	tester.Advance(idleHideDelay + time.Millisecond)
	if !visible {
		t.Fatal("playing media should keep the capsule visible")
	}
	paused := playingSystemSnapshot()
	paused.Media.Playing = false
	monitor.emit(paused)
	tester.Advance(idleHideDelay + time.Millisecond)
	if visible {
		t.Fatal("paused media should allow idle auto-hide")
	}
}

func TestIslandExpandedMediaControls(t *testing.T) {
	monitor := &fakeSystemMonitor{}
	tester := ui.NewTester(func() {
		islandView(nil, nil, nil, nil, islandHooks{monitor: monitor})
	}, 400, 440)
	monitor.emit(playingSystemSnapshot())
	tester.Frame()
	if err := tester.Click("展开浮岛"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("下一首"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("暂停媒体"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(monitor.commands, []mediaCommand{mediaNext, mediaToggle}) {
		t.Fatalf("media commands = %v", monitor.commands)
	}
}

func TestIslandSystemNoticesQueueAndExpire(t *testing.T) {
	monitor := &fakeSystemMonitor{}
	visible := true
	tester := ui.NewTester(func() {
		islandView(nil, nil, nil, nil, islandHooks{
			monitor:  monitor,
			setShown: func(shown bool) { visible = shown },
		})
	}, 320, 38)
	monitor.emit(baselineSystemSnapshot())
	first := baselineSystemSnapshot()
	first.Volume = 0.7
	monitor.emit(first)
	second := baselineSystemSnapshot()
	second.Volume = 0.82
	monitor.emit(second)
	tester.Frame()
	if !slices.Contains(tester.Texts(), "音量 70%") {
		t.Fatalf("first notice missing: %v", tester.Texts())
	}
	tester.Advance(noticeDuration)
	if !slices.Contains(tester.Texts(), "音量 82%") || slices.Contains(tester.Texts(), "音量 70%") {
		t.Fatalf("second notice should follow the first: %v", tester.Texts())
	}
	tester.Advance(noticeDuration)
	if slices.Contains(tester.Texts(), "音量 82%") {
		t.Fatalf("notice should expire: %v", tester.Texts())
	}
	tester.Advance(idleHideDelay + time.Millisecond)
	if visible {
		t.Fatal("capsule should auto-hide after notices expire")
	}
}

func TestIslandContentWakesAutoHideButNotManualHide(t *testing.T) {
	monitor := &fakeSystemMonitor{}
	center := newActivityCenter()
	visible := true
	var island *islandController
	tester := ui.NewTester(func() {
		island = islandView(nil, nil, nil, nil, islandHooks{
			monitor:    monitor,
			activities: center,
			setShown:   func(shown bool) { visible = shown },
		})
	}, 320, 38)
	tester.Advance(idleHideDelay + time.Millisecond)
	if visible {
		t.Fatal("idle capsule should auto-hide")
	}
	center.upsert(liveActivity{ID: "task", Title: "后台任务", Progress: -1, State: "running"})
	tester.Frame()
	if !visible {
		t.Fatal("running activity should wake an auto-hidden capsule")
	}
	island.Hide()
	monitor.emit(playingSystemSnapshot())
	center.upsert(liveActivity{ID: "task", Title: "后台任务", Detail: "50%", Progress: 0.5, State: "running"})
	tester.Frame()
	if visible {
		t.Fatal("manual hide should not be overridden by content updates")
	}
}

func TestIslandRunningActivityPreventsAutoHide(t *testing.T) {
	center := newActivityCenter()
	center.upsert(liveActivity{ID: "record", Title: "正在录制", Detail: "00:05 / 00:15", Progress: 0.33, State: "running"})
	visible := true
	tester := ui.NewTester(func() {
		islandView(nil, nil, nil, nil, islandHooks{
			activities: center,
			setShown:   func(shown bool) { visible = shown },
		})
	}, 320, 38)
	tester.Frame()
	if !slices.Contains(tester.Texts(), "正在录制") || !slices.Contains(tester.Texts(), "00:05 / 00:15") {
		t.Fatalf("activity capsule missing progress text: %v", tester.Texts())
	}
	tester.Advance(idleHideDelay * 2)
	if !visible {
		t.Fatal("running activity should prevent auto-hide")
	}
	center.clear()
	tester.Advance(idleHideDelay + time.Millisecond)
	if visible {
		t.Fatal("capsule should hide after the activity ends")
	}
}
