package main

import (
	"slices"
	"testing"
)

func TestNoticesBetween(t *testing.T) {
	base := systemSnapshot{
		Power:       powerStatus{Known: true, ACLine: false, HasBattery: true, Percent: 65},
		Network:     networkState{Name: "Home", Level: 3},
		Volume:      0.5,
		VolumeKnown: true,
	}
	tests := []struct {
		name   string
		change func(*systemSnapshot)
		want   []systemNotice
	}{
		{
			name:   "power connected",
			change: func(next *systemSnapshot) { next.Power.ACLine = true },
			want:   []systemNotice{{Kind: noticePower, Icon: "plug", Text: "已接通电源 · 65%"}},
		},
		{
			name:   "power disconnected",
			change: func(next *systemSnapshot) { next.Power.ACLine = false },
			want:   nil,
		},
		{
			name: "network disconnected",
			change: func(next *systemSnapshot) {
				next.Network = networkState{}
			},
			want: []systemNotice{{Kind: noticeNetwork, Icon: "wifiOff", Text: "网络已断开"}},
		},
		{
			name: "network switched",
			change: func(next *systemSnapshot) {
				next.Network.Name = "Office"
			},
			want: []systemNotice{{Kind: noticeNetwork, Icon: "wifi", Text: "已切换到 Office"}},
		},
		{
			name: "muted",
			change: func(next *systemSnapshot) {
				next.Muted = true
			},
			want: []systemNotice{{Kind: noticeVolume, Icon: "volumeMute", Text: "已静音"}},
		},
		{
			name: "volume changed",
			change: func(next *systemSnapshot) {
				next.Volume = 0.56
			},
			want: []systemNotice{{Kind: noticeVolume, Icon: "volume", Text: "音量 56%"}},
		},
		{
			name: "volume jitter ignored",
			change: func(next *systemSnapshot) {
				next.Volume = 0.51
			},
			want: nil,
		},
		{
			name:   "unchanged",
			change: func(*systemSnapshot) {},
			want:   nil,
		},
	}
	off := base
	off.Network = networkState{}
	base = off
	base.Network = networkState{Name: "Home", Level: 3}
	base.Power.ACLine = false
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			previous := base
			if test.name == "power connected" || test.name == "power disconnected" {
				previous.Power.ACLine = false
			}
			if test.name == "network disconnected" {
				previous.Network = networkState{Name: "Home", Level: 3}
			}
			next := previous
			test.change(&next)
			got := noticesBetween(previous, next)
			if !slices.Equal(got, test.want) {
				t.Fatalf("notices = %+v, want %+v", got, test.want)
			}
		})
	}
}

func TestNoticesBetweenPowerReconnectAndNetworkReconnect(t *testing.T) {
	previous := systemSnapshot{
		Power:       powerStatus{Known: true, ACLine: true, HasBattery: true, Percent: 80},
		Network:     networkState{},
		VolumeKnown: true,
		Muted:       true,
		Volume:      0.5,
	}
	next := previous
	next.Power.ACLine = false
	next.Network = networkState{Name: "Office", Level: 3}
	next.Muted = false
	got := noticesBetween(previous, next)
	want := []systemNotice{
		{Kind: noticePower, Icon: "battery", Text: "电池供电 · 80%"},
		{Kind: noticeNetwork, Icon: "wifi", Text: "已连接网络 · Office"},
		{Kind: noticeVolume, Icon: "volume", Text: "音量 50%"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("notices = %+v, want %+v", got, want)
	}
}

func TestSystemMonitorDeduplicatesAndReplays(t *testing.T) {
	monitor := &systemMonitor{commands: make(chan mediaCommand, 4), stop: make(chan struct{})}
	snapshot := playingSystemSnapshot()
	monitor.emit(snapshot)
	var received []systemSnapshot
	monitor.setCallback(func(next systemSnapshot) { received = append(received, next) })
	if len(received) != 1 || received[0] != snapshot {
		t.Fatalf("replayed snapshots = %+v", received)
	}
	monitor.emit(snapshot)
	if len(received) != 1 {
		t.Fatalf("duplicate snapshot was emitted: %+v", received)
	}
	snapshot.Media.Playing = false
	monitor.emit(snapshot)
	if len(received) != 2 || received[1] != snapshot {
		t.Fatalf("changed snapshot was not emitted: %+v", received)
	}
	monitor.close()
	monitor.close()
	var nilMonitor *systemMonitor
	nilMonitor.close()
}
