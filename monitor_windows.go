package main

import (
	"fmt"
	"math"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// systemMonitor polls the Windows media session, master volume, network
// connectivity and power state on one dedicated COM/WinRT thread and reports
// only snapshots that changed.

type mediaState struct {
	Available   bool
	Title       string
	Artist      string
	Playing     bool
	CanPrevious bool
	CanToggle   bool
	CanNext     bool
	Position    time.Duration
	Duration    time.Duration
}

type networkState struct {
	Name  string
	Level int // 0 none, 1 local, 2 constrained, 3 internet
}

type systemSnapshot struct {
	Media       mediaState
	Network     networkState
	Volume      float64
	VolumeKnown bool
	Muted       bool
	Power       powerStatus
}

type noticeKind string

const (
	noticeVolume  noticeKind = "volume"
	noticePower   noticeKind = "power"
	noticeNetwork noticeKind = "network"
	noticeInfo    noticeKind = "info"
)

type systemNotice struct {
	Kind noticeKind
	Icon string
	Text string
}

type mediaCommand uint8

const (
	mediaToggle mediaCommand = iota
	mediaNext
	mediaPrevious
)

type systemMonitorFeed interface {
	setCallback(func(systemSnapshot))
	toggleMedia()
	nextMedia()
	previousMedia()
}

type systemMonitor struct {
	mu        sync.Mutex
	callback  func(systemSnapshot)
	last      systemSnapshot
	hasLast   bool
	commands  chan mediaCommand
	stop      chan struct{}
	closeOnce sync.Once
}

func startSystemMonitor() *systemMonitor {
	monitor := &systemMonitor{commands: make(chan mediaCommand, 4), stop: make(chan struct{})}
	go monitor.run()
	return monitor
}

func (m *systemMonitor) setCallback(fn func(systemSnapshot)) {
	m.mu.Lock()
	m.callback = fn
	last, hasLast := m.last, m.hasLast
	m.mu.Unlock()
	if fn != nil && hasLast {
		fn(last)
	}
}

func (m *systemMonitor) emit(snapshot systemSnapshot) {
	m.mu.Lock()
	if m.hasLast && m.last == snapshot {
		m.mu.Unlock()
		return
	}
	m.last = snapshot
	m.hasLast = true
	fn := m.callback
	m.mu.Unlock()
	if fn != nil {
		fn(snapshot)
	}
}

func (m *systemMonitor) close() {
	if m == nil {
		return
	}
	m.closeOnce.Do(func() { close(m.stop) })
}

func (m *systemMonitor) send(command mediaCommand) {
	select {
	case m.commands <- command:
	default:
	}
}

func (m *systemMonitor) toggleMedia()   { m.send(mediaToggle) }
func (m *systemMonitor) nextMedia()     { m.send(mediaNext) }
func (m *systemMonitor) previousMedia() { m.send(mediaPrevious) }

func (m *systemMonitor) run() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if r, _, _ := procRoInitialize.Call(1); !winComFailed(r) {
		defer procRoUninitialize.Call()
	}
	var poller systemPoller
	inited := false
	last := systemSnapshot{}
	tick := 0
	poll := func(forceMedia bool) {
		snapshot := poller.read(inited, tick, forceMedia)
		tick++
		if !inited || snapshot != last {
			last = snapshot
			inited = true
			m.emit(snapshot)
		}
	}
	poll(true)
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-m.stop:
			poller.close()
			return
		case command := <-m.commands:
			poller.control(command)
			poll(true)
		case <-ticker.C:
			poll(false)
		}
	}
}

type systemPoller struct {
	media   mediaPoller
	network networkPoller
	volume  volumePoller
}

func (p *systemPoller) read(initial bool, tick int, forceMedia bool) systemSnapshot {
	snapshot := systemSnapshot{Power: readPowerStatus()}
	if forceMedia || initial || tick%2 == 0 {
		snapshot.Media = p.media.read()
	} else {
		snapshot.Media = p.media.last
	}
	if volume, muted, ok := p.volume.read(); ok {
		snapshot.Volume, snapshot.Muted, snapshot.VolumeKnown = volume, muted, true
	}
	if initial || tick%10 == 0 {
		snapshot.Network = p.network.read()
	} else {
		snapshot.Network = p.network.last
	}
	return snapshot
}

func (p *systemPoller) control(command mediaCommand) {
	switch command {
	case mediaToggle:
		p.media.control(20)
	case mediaNext:
		p.media.control(16)
	case mediaPrevious:
		p.media.control(17)
	}
}

func (p *systemPoller) close() {
	p.media.close()
	p.network.close()
	p.volume.close()
}

var (
	iidSessionManagerStatics = winGUIDFromString("2050c4ee-11a0-57de-aed7-c97c70338245")
	iidSessionManager        = winGUIDFromString("cace8eac-e86e-504a-ab31-5ff8ff1bce49")
	iidSession               = winGUIDFromString("7148c835-9b14-5ae2-ab85-dc9b1c14e1a8")
	iidMediaProperties       = winGUIDFromString("68856cf6-adb4-54b2-ac16-05837907acb6")
	iidPlaybackInfo          = winGUIDFromString("94b4b6cf-e8ba-51ad-87a7-c10ade106127")
	iidPlaybackControls      = winGUIDFromString("6501a3e6-bc7a-503a-bb1b-68f158f3fb03")
	iidTimelineProperties    = winGUIDFromString("ede34136-6f25-588d-8ecf-ea5b6735aaa5")
	iidNetworkInformation    = winGUIDFromString("5074f851-950d-4165-9c15-365619481eea")
	iidConnectionProfile     = winGUIDFromString("71ba143c-598e-49d0-84eb-8febaedcc195")

	clsidMMDeviceEnumerator = winGUIDFromString("bcde0395-e52f-467c-8e3d-c4579291692e")
	iidMMDeviceEnumerator   = winGUIDFromString("a95664d2-9614-4f35-a746-de8db63617e6")
	iidAudioEndpointVolume  = winGUIDFromString("5cdf2c82-841e-4546-9722-0cf74078229a")

	wininet                    = syscall.NewLazyDLL("wininet.dll")
	procInternetConnectedState = wininet.NewProc("InternetGetConnectedState")
)

type mediaPoller struct {
	manager uintptr
	session uintptr
	last    mediaState
}

func (p *mediaPoller) ensureManager() uintptr {
	if p.manager != 0 {
		return p.manager
	}
	statics := winActivationFactory("Windows.Media.Control.GlobalSystemMediaTransportControlsSessionManager", &iidSessionManagerStatics)
	if statics == 0 {
		return 0
	}
	var op uintptr
	ok := !winComFailed(winComCall(statics, 6, uintptr(unsafe.Pointer(&op))))
	winComRelease(statics)
	if !ok {
		return 0
	}
	var manager uintptr
	if !winWaitAsync(op, uintptr(unsafe.Pointer(&manager))) {
		return 0
	}
	if manager != 0 {
		if iface := winComQueryInterface(manager, &iidSessionManager); iface != 0 {
			winComRelease(manager)
			manager = iface
		} else {
			winComRelease(manager)
			return 0
		}
	}
	p.manager = manager
	return manager
}

func (p *mediaPoller) read() mediaState {
	manager := p.ensureManager()
	if manager == 0 {
		p.last = mediaState{}
		return p.last
	}
	var session uintptr
	if winComFailed(winComCall(manager, 6, uintptr(unsafe.Pointer(&session)))) || session == 0 {
		p.last = mediaState{}
		return p.last
	}
	if p.session != 0 {
		winComRelease(p.session)
	}
	p.session = session

	state := mediaState{}
	var info uintptr
	status := int32(0)
	if !winComFailed(winComCall(session, 9, uintptr(unsafe.Pointer(&info)))) && info != 0 {
		winComCall(info, 7, uintptr(unsafe.Pointer(&status)))
		var controls uintptr
		if !winComFailed(winComCall(info, 6, uintptr(unsafe.Pointer(&controls)))) && controls != 0 {
			state.CanToggle = winBoolProp(controls, 16) || winBoolProp(controls, 6) || winBoolProp(controls, 7)
			state.CanNext = winBoolProp(controls, 12)
			state.CanPrevious = winBoolProp(controls, 13)
			winComRelease(controls)
		}
		winComRelease(info)
	}

	var props uintptr
	if !winComFailed(winComCall(session, 7, uintptr(unsafe.Pointer(&props)))) && props != 0 {
		// TryGetMediaPropertiesAsync returns IAsyncOperation<MediaProperties>.
		var result uintptr
		if winWaitAsync(props, uintptr(unsafe.Pointer(&result))) && result != 0 {
			state.Title = winReadHString(result, 6)
			subtitle := winReadHString(result, 7)
			albumArtist := winReadHString(result, 8)
			state.Artist = winReadHString(result, 9)
			if state.Artist == "" {
				state.Artist = albumArtist
			}
			if state.Artist == "" {
				state.Artist = subtitle
			}
			winComRelease(result)
		}
	}

	var timeline uintptr
	if !winComFailed(winComCall(session, 8, uintptr(unsafe.Pointer(&timeline)))) && timeline != 0 {
		var start, end, position int64
		valid := true
		valid = valid && !winComFailed(winComCall(timeline, 6, uintptr(unsafe.Pointer(&start))))
		valid = valid && !winComFailed(winComCall(timeline, 7, uintptr(unsafe.Pointer(&end))))
		valid = valid && !winComFailed(winComCall(timeline, 10, uintptr(unsafe.Pointer(&position))))
		if valid && end > start {
			duration := end - start
			relative := max(int64(0), min(position-start, duration))
			state.Duration = time.Duration(duration) * 100
			state.Position = time.Duration(relative) * 100
		}
		winComRelease(timeline)
	}

	state.Playing = status == 4
	state.Available = state.Title != "" || status == 4 || status == 2 && state.Title != ""
	if state.Available && state.Title == "" {
		state.Title = "正在播放"
	}
	p.last = state
	return state
}

func (p *mediaPoller) control(slot int) {
	if p.session == 0 {
		return
	}
	winCallAsyncBool(p.session, slot)
}

func (p *mediaPoller) close() {
	if p.session != 0 {
		winComRelease(p.session)
		p.session = 0
	}
	if p.manager != 0 {
		winComRelease(p.manager)
		p.manager = 0
	}
}

type networkPoller struct {
	statics uintptr
	last    networkState
}

func (p *networkPoller) read() networkState {
	if p.statics == 0 {
		p.statics = winActivationFactory("Windows.Networking.Connectivity.NetworkInformation", &iidNetworkInformation)
	}
	state := networkState{}
	if p.statics != 0 {
		var profile uintptr
		if !winComFailed(winComCall(p.statics, 7, uintptr(unsafe.Pointer(&profile)))) && profile != 0 {
			if iface := winComQueryInterface(profile, &iidConnectionProfile); iface != 0 {
				winComRelease(profile)
				profile = iface
				var level int32
				if !winComFailed(winComCall(profile, 7, uintptr(unsafe.Pointer(&level)))) {
					state.Level = int(level)
				}
				state.Name = winReadHString(profile, 6)
			}
			winComRelease(profile)
		}
	}
	if state.Level == 0 && internetConnected() {
		state.Level = 3
	}
	p.last = state
	return state
}

func (p *networkPoller) close() {
	if p.statics != 0 {
		winComRelease(p.statics)
		p.statics = 0
	}
}

func internetConnected() bool {
	var flags uint32
	ok, _, _ := procInternetConnectedState.Call(uintptr(unsafe.Pointer(&flags)), 0)
	return ok != 0
}

type volumePoller struct {
	enumerator uintptr
	device     uintptr
	volume     uintptr
	failedAt   time.Time
}

func (p *volumePoller) ensure() bool {
	if p.volume != 0 {
		return true
	}
	if time.Since(p.failedAt) < 5*time.Second && !p.failedAt.IsZero() {
		return false
	}
	if p.enumerator == 0 {
		r, _, _ := procCoCreateInstance.Call(
			uintptr(unsafe.Pointer(&clsidMMDeviceEnumerator)), 0, 0x17,
			uintptr(unsafe.Pointer(&iidMMDeviceEnumerator)), uintptr(unsafe.Pointer(&p.enumerator)))
		if winComFailed(r) || p.enumerator == 0 {
			p.failedAt = time.Now()
			return false
		}
	}
	if p.device == 0 {
		var device uintptr
		if winComFailed(winComCall(p.enumerator, 4, 0, 0, uintptr(unsafe.Pointer(&device)))) || device == 0 {
			p.failedAt = time.Now()
			return false
		}
		p.device = device
	}
	var volume uintptr
	if winComFailed(winComCall(p.device, 3, uintptr(unsafe.Pointer(&iidAudioEndpointVolume)), 0x17, 0, uintptr(unsafe.Pointer(&volume)))) || volume == 0 {
		p.failedAt = time.Now()
		return false
	}
	p.volume = volume
	return true
}

func (p *volumePoller) read() (float64, bool, bool) {
	if !p.ensure() {
		return 0, false, false
	}
	var scalar float32
	if winComFailed(winComCall(p.volume, 9, uintptr(unsafe.Pointer(&scalar)))) {
		p.close()
		return 0, false, false
	}
	var muted int32
	if winComFailed(winComCall(p.volume, 15, uintptr(unsafe.Pointer(&muted)))) {
		p.close()
		return 0, false, false
	}
	level := math.Round(float64(scalar)*100) / 100
	return max(0, min(1, level)), muted != 0, true
}

func (p *volumePoller) close() {
	if p.volume != 0 {
		winComRelease(p.volume)
		p.volume = 0
	}
	if p.device != 0 {
		winComRelease(p.device)
		p.device = 0
	}
	if p.enumerator != 0 {
		winComRelease(p.enumerator)
		p.enumerator = 0
	}
}

func noticesBetween(previous, next systemSnapshot) []systemNotice {
	var notices []systemNotice
	if previous.Power.Known && next.Power.Known && previous.Power.ACLine != next.Power.ACLine &&
		(previous.Power.HasBattery || next.Power.HasBattery) {
		if next.Power.ACLine {
			text := "已接通电源"
			if next.Power.Percent >= 0 && next.Power.Percent <= 100 {
				text = fmt.Sprintf("已接通电源 · %d%%", next.Power.Percent)
			}
			notices = append(notices, systemNotice{Kind: noticePower, Icon: "plug", Text: text})
		} else {
			text := "已切换为电池供电"
			if next.Power.Percent >= 0 && next.Power.Percent <= 100 {
				text = fmt.Sprintf("电池供电 · %d%%", next.Power.Percent)
			}
			notices = append(notices, systemNotice{Kind: noticePower, Icon: "battery", Text: text})
		}
	}
	connected := func(level int) bool { return level >= 2 }
	if connected(previous.Network.Level) != connected(next.Network.Level) {
		if connected(next.Network.Level) {
			text := "已连接网络"
			if next.Network.Name != "" {
				text += " · " + next.Network.Name
			}
			notices = append(notices, systemNotice{Kind: noticeNetwork, Icon: "wifi", Text: text})
		} else {
			notices = append(notices, systemNotice{Kind: noticeNetwork, Icon: "wifiOff", Text: "网络已断开"})
		}
	} else if connected(next.Network.Level) && next.Network.Name != "" && previous.Network.Name != "" &&
		next.Network.Name != previous.Network.Name {
		notices = append(notices, systemNotice{Kind: noticeNetwork, Icon: "wifi", Text: "已切换到 " + next.Network.Name})
	}
	if previous.VolumeKnown && next.VolumeKnown {
		percent := int(math.Round(next.Volume * 100))
		switch {
		case next.Muted != previous.Muted:
			if next.Muted {
				notices = append(notices, systemNotice{Kind: noticeVolume, Icon: "volumeMute", Text: "已静音"})
			} else {
				notices = append(notices, systemNotice{Kind: noticeVolume, Icon: "volume", Text: fmt.Sprintf("音量 %d%%", percent)})
			}
		case !next.Muted && math.Abs(next.Volume-previous.Volume) >= 0.02:
			notices = append(notices, systemNotice{Kind: noticeVolume, Icon: "volume", Text: fmt.Sprintf("音量 %d%%", percent)})
		}
	}
	return notices
}
