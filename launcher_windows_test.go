package main

import (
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

func TestLauncherKeyboardOpensSelectedApp(t *testing.T) {
	var opened launchApp
	tester := ui.NewTester(func() {
		apps := ui.NewSignalFunc([]launchApp{{"Visual Studio", "vs"}, {"Visual Studio Code", "code"}, {"记事本", "note"}}, nil)
		launcherView(apps, ui.NewSignal(""), nil, func(app launchApp) error {
			opened = app
			return nil
		}, func() {}, func() {})
	}, 540, 406)
	tester.Type("visual")
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	if opened.AppID != "code" {
		t.Fatalf("opened %v, want Visual Studio Code", opened)
	}
}
