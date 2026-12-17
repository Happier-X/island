package main

import (
	"testing"
	"time"
)

func TestDoubleCtrlGesture(t *testing.T) {
	const left, right, letter = 0xA2, 0xA3, 'C'
	type event struct {
		key              uint16
		release, blocked bool
		at               int
	}
	tests := []struct {
		name   string
		events []event
		want   int
	}{
		{"two taps", []event{{left, false, false, 0}, {left, true, false, 40}, {left, false, false, 130}, {left, true, false, 160}}, 1},
		{"either Ctrl", []event{{left, false, false, 0}, {left, true, false, 40}, {right, false, false, 130}, {right, true, false, 160}}, 1},
		{"Ctrl+C", []event{{left, false, false, 0}, {letter, false, false, 30}, {left, true, false, 40}, {left, false, false, 90}, {left, true, false, 100}}, 0},
		{"Ctrl held", []event{{left, false, false, 0}, {left, false, false, 200}, {left, true, false, 350}, {left, false, false, 400}, {left, true, false, 440}}, 0},
		{"other modifier held", []event{{left, false, true, 0}, {left, true, true, 40}, {left, false, true, 130}, {left, true, true, 160}}, 0},
		{"Ctrl keys pressed together", []event{{left, false, false, 0}, {right, false, false, 25}, {left, true, false, 50}, {right, true, false, 80}}, 0},
		{"slow taps", []event{{left, false, false, 0}, {left, true, false, 40}, {left, false, false, 500}, {left, true, false, 540}}, 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var state ctrlTaps
			var count int
			base := time.Unix(1, 0)
			for _, event := range test.events {
				if state.input(event.key, event.release, event.blocked, base.Add(time.Duration(event.at)*time.Millisecond)) {
					count++
				}
			}
			if count != test.want {
				t.Fatalf("launch count = %d, want %d", count, test.want)
			}
		})
	}
}
