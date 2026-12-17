package main

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestLauncherMatchesNamesAndInitials(t *testing.T) {
	apps := []launchApp{
		{Name: "记事本", AppID: "Microsoft.WindowsNotepad!App"},
		{Name: "Visual Studio", AppID: "Microsoft.VisualStudio"},
		{Name: "Visual Studio Code", AppID: "Microsoft.VisualStudioCode"},
	}
	for _, query := range []string{"vsc", "visual code", "vscode"} {
		got := matchLaunchApps(apps, query, nil)
		if len(got) == 0 || got[0].Name != "Visual Studio Code" {
			t.Fatalf("%q matched %v", query, got)
		}
	}
	recent := matchLaunchApps(apps, "", []string{apps[0].AppID})
	if recent[0] != apps[0] {
		t.Fatal("recently launched app should come first at an empty query")
	}
}

func TestLauncherShowsLaterResultsAndFitsShortSearch(t *testing.T) {
	apps := make([]launchApp, 15)
	for i := range apps {
		apps[i] = launchApp{fmt.Sprintf("App %02d", i), fmt.Sprintf("app-%02d", i)}
	}
	var opened launchApp
	rows := 0
	tester := ui.NewTester(func() {
		launcherView(ui.NewSignalFunc(apps, nil), ui.NewSignal(""), nil, func(app launchApp) error {
			opened = app
			return nil
		}, func() {}, func() {}, func(count int) { rows = count })
	}, 540, float32(launcherHeight(len(apps), 900)))
	if rows != len(apps) {
		t.Fatalf("launcher indexed %d results, want %d", rows, len(apps))
	}
	for i := 0; i < 12; i++ {
		tester.Key(0, ui.KeyDown)
	}
	box, visible := tester.Find("App 12")
	if !visible || box.Y < 40 || box.Y+box.H > float32(launcherHeight(len(apps), 900)-20) {
		t.Fatalf("selected result did not scroll into view: %v, %v", box, visible)
	}
	tester.Key(0, ui.KeyEnter)
	if opened.AppID != "app-12" {
		t.Fatalf("opened %v, want App 12", opened)
	}
	tester.Type("App 14")
	if rows != 1 || launcherHeight(rows, 900) >= launcherHeight(len(apps), 900) {
		t.Fatalf("short query did not reduce window height, rows=%d", rows)
	}
}

func TestLauncherKeyboardOpensSelectedApp(t *testing.T) {
	var opened launchApp
	tester := ui.NewTester(func() {
		apps := ui.NewSignalFunc([]launchApp{{"Visual Studio", "vs"}, {"Visual Studio Code", "code"}, {"记事本", "note"}}, nil)
		launcherView(apps, ui.NewSignal(""), nil, func(app launchApp) error {
			opened = app
			return nil
		}, func() {}, func() {}, func(int) {})
	}, 540, 406)
	tester.Type("visual")
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	if opened.AppID != "code" {
		t.Fatalf("opened %v, want Visual Studio Code", opened)
	}
}
