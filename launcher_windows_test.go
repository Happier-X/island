package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

type stubLauncherIcons struct{}

func (stubLauncherIcons) get(string) *ui.Bitmap  { return nil }
func (stubLauncherIcons) request(string, func()) {}

func stubLauncherIconsForTest(t *testing.T) {
	t.Helper()
	previous := launcherIcons
	launcherIcons = stubLauncherIcons{}
	t.Cleanup(func() { launcherIcons = previous })
}

type launcherHarness struct {
	tester    *ui.Tester
	state     *ui.Signal[launcherState]
	opened    []launchApp
	closed    int
	refreshed int
	saved     []launcherState
	resized   []int
	focus     func()
	runErr    error
}

func newLauncherHarness(t *testing.T, apps []launchApp, initial launcherState, width int) *launcherHarness {
	t.Helper()
	stubLauncherIconsForTest(t)
	harness := &launcherHarness{}
	height := float32(launcherHeight(len(apps), 900))
	harness.tester = ui.NewTester(func() {
		appSignal := ui.NewSignalFunc(apps, slices.Equal)
		status := ui.NewSignal("")
		harness.state = ui.NewSignalFunc(initial, sameLauncherState)
		launcherView(appSignal, status, harness.state, func(app launchApp) error {
			if harness.runErr != nil {
				return harness.runErr
			}
			harness.opened = append(harness.opened, app)
			return nil
		}, func() { harness.closed++ }, func() { harness.refreshed++ }, func(next launcherState) {
			harness.saved = append(harness.saved, next)
		}, func(rows int) { harness.resized = append(harness.resized, rows) }, func(fn func()) { harness.focus = fn })
	}, float32(width), height)
	return harness
}

func TestLauncherMatchesNamesPinyinAndRegex(t *testing.T) {
	apps := []launchApp{
		{Name: "记事本", AppID: "Microsoft.WindowsNotepad!App"},
		{Name: "网易云音乐", AppID: "cloudmusic"},
		{Name: "Visual Studio", AppID: "Microsoft.VisualStudio"},
		{Name: "Visual Studio Code", AppID: "Microsoft.VisualStudioCode"},
	}
	cases := map[string]string{
		"vsc":         "Visual Studio Code",
		"visual code": "Visual Studio Code",
		"vscode":      "Visual Studio Code",
		"jishiben":    "记事本",
		"jsb":         "记事本",
		"yinyue":      "网易云音乐",
		"/^visual/":   "Visual Studio",
	}
	for query, want := range cases {
		got := matchLaunchApps(apps, query, nil, nil)
		if len(got) == 0 || got[0].Name != want {
			t.Fatalf("%q matched %v, want %q first", query, got, want)
		}
	}
	recent := matchLaunchApps(apps, "", nil, []string{apps[0].AppID})
	if recent[0] != apps[0] {
		t.Fatal("recently launched app should come first at an empty query")
	}
	pinned := matchLaunchApps(apps, "visual", []string{apps[2].AppID}, nil)
	if pinned[0] != apps[2] {
		t.Fatal("pinned app should rank first among equal matches")
	}
}

func TestLauncherStateRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "launcher.json")
	loaded, err := readLauncherState(path)
	if err != nil || len(loaded.Pinned) != 0 || len(loaded.Recent) != 0 {
		t.Fatalf("missing state loaded as %v, %v", loaded, err)
	}
	state := launcherState{}
	state = state.togglePinned("app-1")
	state = state.togglePinned("app-2")
	state = state.rememberRecent("app-0")
	state = state.rememberRecent("app-1")
	state = state.rememberRecent("app-0")
	if err := writeLauncherState(path, state); err != nil {
		t.Fatal(err)
	}
	loaded, err = readLauncherState(path)
	if err != nil {
		t.Fatal(err)
	}
	if !sameLauncherState(state, loaded) {
		t.Fatalf("state round trip = %v, want %v", loaded, state)
	}
	if !slices.Equal(loaded.Pinned, []string{"app-2", "app-1"}) {
		t.Fatalf("pinned = %v", loaded.Pinned)
	}
	if !slices.Equal(loaded.Recent, []string{"app-0", "app-1"}) {
		t.Fatalf("recent = %v", loaded.Recent)
	}
	loaded = loaded.forgetRecent("app-0").togglePinned("app-2")
	if !slices.Equal(loaded.Recent, []string{"app-1"}) || !slices.Equal(loaded.Pinned, []string{"app-1"}) {
		t.Fatalf("updated state = %v", loaded)
	}
	original := launcherState{Pinned: []string{"a", "b"}, Recent: []string{"a", "b"}}
	updated := original.togglePinned("a").rememberRecent("b").forgetRecent("a")
	if !slices.Equal(original.Pinned, []string{"a", "b"}) || !slices.Equal(original.Recent, []string{"a", "b"}) {
		t.Fatalf("state update mutated original: %v", original)
	}
	if !slices.Equal(updated.Pinned, []string{"b"}) || !slices.Equal(updated.Recent, []string{"b"}) {
		t.Fatalf("updated copy = %v", updated)
	}
}

func TestLauncherShowsLaterResultsAndFitsShortSearch(t *testing.T) {
	apps := make([]launchApp, 15)
	for i := range apps {
		apps[i] = launchApp{fmt.Sprintf("App %02d", i), fmt.Sprintf("app-%02d", i)}
	}
	harness := newLauncherHarness(t, apps, launcherState{}, 540)
	if len(harness.resized) == 0 || harness.resized[len(harness.resized)-1] != len(apps) {
		t.Fatalf("launcher resized to %v, want %d rows", harness.resized, len(apps))
	}
	for i := 0; i < 12; i++ {
		harness.tester.Key(0, ui.KeyDown)
	}
	box, visible := harness.tester.Find("App 12")
	height := float32(launcherHeight(len(apps), 900))
	if !visible || box.Y < 40 || box.Y+box.H > height-20 {
		t.Fatalf("selected result did not scroll into view: %v, %v", box, visible)
	}
	harness.tester.Key(0, ui.KeyEnter)
	if len(harness.opened) != 1 || harness.opened[0].AppID != "app-12" {
		t.Fatalf("opened %v, want App 12", harness.opened)
	}
	if harness.closed != 1 || len(harness.saved) != 1 || harness.saved[0].Recent[0] != "app-12" {
		t.Fatalf("after open: closed=%d saved=%v", harness.closed, harness.saved)
	}
	harness.tester.Type("App 14")
	if len(harness.resized) == 0 || harness.resized[len(harness.resized)-1] != 1 {
		t.Fatalf("short query did not reduce rows, resized=%v", harness.resized)
	}
	if launcherHeight(1, 900) >= launcherHeight(len(apps), 900) {
		t.Fatal("short query should reduce launcher height")
	}
}

func TestLauncherKeyboardNavigation(t *testing.T) {
	apps := make([]launchApp, 10)
	for i := range apps {
		apps[i] = launchApp{fmt.Sprintf("App %02d", i), fmt.Sprintf("app-%02d", i)}
	}
	harness := newLauncherHarness(t, apps, launcherState{}, 540)
	harness.tester.Key(0, ui.KeyEnd)
	harness.tester.Key(0, ui.KeyHome)
	harness.tester.Key(0, ui.KeyPageDown)
	harness.tester.Key(0, ui.KeyTab)
	harness.tester.Key(ui.Shift, ui.KeyTab)
	harness.tester.Key(0, ui.KeyEnter)
	if len(harness.opened) != 1 || harness.opened[0].AppID != "app-08" {
		t.Fatalf("opened %v, want App 08", harness.opened)
	}
}

func TestLauncherHoverUpdatesSelection(t *testing.T) {
	apps := []launchApp{{"App 00", "app-00"}, {"App 01", "app-01"}, {"App 02", "app-02"}}
	harness := newLauncherHarness(t, apps, launcherState{}, 540)
	if err := harness.tester.Hover("App 02"); err != nil {
		t.Fatal(err)
	}
	harness.tester.Key(0, ui.KeyEnter)
	if len(harness.opened) != 1 || harness.opened[0].AppID != "app-02" {
		t.Fatalf("opened %v, want hovered App 02", harness.opened)
	}
}

func TestLauncherClearSearchAndShortcuts(t *testing.T) {
	apps := []launchApp{{"记事本", "note"}, {"Visual Studio Code", "code"}}
	harness := newLauncherHarness(t, apps, launcherState{}, 540)
	harness.tester.Type("note")
	if err := harness.tester.Click("清除搜索"); err != nil {
		t.Fatal(err)
	}
	if !harness.tester.Focused("搜索应用") {
		t.Fatal("clear search should restore input focus")
	}
	harness.tester.Type("code")
	harness.tester.Key(0, ui.KeyEnter)
	if len(harness.opened) != 1 || harness.opened[0].AppID != "code" {
		t.Fatalf("opened %v, want code after clearing search", harness.opened)
	}
	if harness.closed != 1 {
		t.Fatalf("successful launch closed=%d, want 1", harness.closed)
	}
	harness.tester.Key(0, ui.KeyEscape)
	harness.tester.Key(0, ui.KeyF5)
	if harness.closed != 2 || harness.refreshed != 1 {
		t.Fatalf("shortcuts closed=%d refreshed=%d", harness.closed, harness.refreshed)
	}
}

func TestLauncherContextMenuPinsAndForgets(t *testing.T) {
	apps := []launchApp{{"App 00", "app-00"}, {"App 01", "app-01"}}
	harness := newLauncherHarness(t, apps, launcherState{Recent: []string{"app-01"}}, 540)
	if err := harness.tester.RightClick("App 01"); err != nil {
		t.Fatal(err)
	}
	menu := harness.tester.Menu()
	if !slices.Contains(menu, "固定到顶部") || !slices.Contains(menu, "从最近使用中移除") {
		t.Fatalf("context menu = %v", menu)
	}
	if err := harness.tester.ChooseMenuItem("固定到顶部"); err != nil {
		t.Fatal(err)
	}
	if len(harness.state.Get().Pinned) != 1 || harness.state.Get().Pinned[0] != "app-01" {
		t.Fatalf("pinned state = %v", harness.state.Get())
	}
	if len(harness.saved) != 1 || harness.saved[0].Pinned[0] != "app-01" {
		t.Fatalf("saved state = %v", harness.saved)
	}
	if err := harness.tester.RightClick("App 01"); err != nil {
		t.Fatal(err)
	}
	if err := harness.tester.ChooseMenuItem("取消固定"); err != nil {
		t.Fatal(err)
	}
	if len(harness.state.Get().Pinned) != 0 {
		t.Fatalf("unpinned state = %v", harness.state.Get())
	}
	if err := harness.tester.RightClick("App 01"); err != nil {
		t.Fatal(err)
	}
	if err := harness.tester.ChooseMenuItem("从最近使用中移除"); err != nil {
		t.Fatal(err)
	}
	if len(harness.state.Get().Recent) != 0 {
		t.Fatalf("forgotten recent state = %v", harness.state.Get())
	}
}

func TestLauncherLaunchFailureKeepsWindow(t *testing.T) {
	apps := []launchApp{{"记事本", "note"}}
	harness := newLauncherHarness(t, apps, launcherState{}, 540)
	harness.runErr = errors.New("boom")
	harness.tester.Key(0, ui.KeyEnter)
	if harness.closed != 0 || len(harness.saved) != 0 {
		t.Fatalf("failed launch closed=%d saved=%v", harness.closed, harness.saved)
	}
	if !harness.tester.HasText("无法启动「记事本」") {
		t.Fatal("failed launch should show an error status")
	}
}
