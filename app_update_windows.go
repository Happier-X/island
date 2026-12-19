package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"island/internal/update"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Set with -X main.appVersion=vX.Y.Z by the release build.
var appVersion string

const updatePoll = 5 * time.Second

type updatePhase uint8

const (
	updateUnknown updatePhase = iota
	updateChecking
	updateCurrent
	updateAvailable
	updateDownloading
	updateReady
	updateFailed
)

type updateViewState struct {
	phase    updatePhase
	release  update.Release
	progress update.Progress
	message  string
}

type appUpdater struct {
	service     *update.Service
	state       *ui.Signal[updateViewState]
	parent      *mygo.Window
	dialog      *mygo.Window
	cache       string
	ctx         context.Context
	busy        func() bool
	cancelFetch context.CancelFunc
	lastCheck   time.Time
	lastAttempt time.Time
	readyPath   string
	manual      bool
	deferred    bool
	prompted    bool
	installing  bool
	logger      *log.Logger
}

func startAppUpdater(parent *mygo.Window, busy func() bool) *appUpdater {
	ctx, cancel := context.WithCancel(context.Background())
	u := &appUpdater{service: update.NewService(log.Printf), state: ui.NewSignal(updateViewState{}),
		parent: parent, ctx: ctx, busy: busy}
	if path, err := settingsPath(); err == nil {
		u.cache = filepath.Join(filepath.Dir(path), "update")
	}
	if config, found := os.LookupEnv("ISLAND_UPDATE_MIRRORS"); found {
		mirrors := strings.FieldsFunc(config, func(r rune) bool { return r == ',' || r == ';' || r == '\n' })
		u.service.Mirrors = mirrors[:min(len(mirrors), 8)]
	}
	if buildMode == "development" || !update.ValidVersion(appVersion) || u.cache == "" {
		u.state.Set(updateViewState{phase: updateUnknown, message: "本地构建使用开发版更新脚本。应用内更新适用于正式发布包。"})
		cancel()
		return u
	}
	u.logger = log.Default()
	if err := os.MkdirAll(u.cache, 0o700); err == nil {
		path := filepath.Join(u.cache, "updater.log")
		if info, err := os.Stat(path); err == nil && info.Size() > 2<<20 {
			_ = os.Rename(path, path+".previous")
		}
		if file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600); err == nil {
			u.logger = log.New(file, "", log.LstdFlags)
		}
	}
	u.service.Log = u.logger.Printf
	useWindowsUpdateProxy(u.service.HTTP)
	mygo.App.OnBeforeQuit(func(event *mygo.QuitEvent) {
		if !event.SessionEnding && u.canAutoInstall() {
			u.install(false, false)
		}
	})
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) { cancel() })
	if result, err := update.ReadResult(u.cache); err == nil {
		u.logger.Printf("更新安装结果 %s：%s", result.Version, result.Error)
		if result.Notify {
			message := "已重启并更新到 " + result.Version
			if result.Error != "" {
				message = "更新流程遇到错误，请查看更新日志。"
			}
			go func() {
				_, _ = mygo.Dialog.Message(mygo.MessageOptions{Parent: parent, Title: "浮岛更新", Message: message})
			}()
		}
	}
	go func() {
		select {
		case <-time.After(3 * time.Second):
			update.CleanupHelpers(u.cache)
		case <-u.ctx.Done():
		}
	}()
	u.check()
	go func() {
		ticker := time.NewTicker(updatePoll)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				mygo.RunOnMain(u.poll)
			}
		}
	}()
	return u
}

func (u *appUpdater) check() {
	phase := u.state.Peek().phase
	if u.ctx.Err() != nil || u.installing || phase == updateChecking || phase == updateDownloading || phase == updateReady {
		return
	}
	u.lastCheck = time.Now()
	u.state.Set(updateViewState{phase: updateChecking})
	go func() {
		release, err := u.service.Check(u.ctx, appVersion, update.AssetName(runtime.GOOS, runtime.GOARCH))
		mygo.RunOnMain(func() {
			if u.ctx.Err() != nil {
				return
			}
			if err != nil {
				u.logger.Printf("未能检查浮岛更新：%v", err)
				u.state.Set(updateViewState{phase: updateUnknown, message: "检查更新失败：" + err.Error()})
				return
			}
			if release == nil {
				u.state.Set(updateViewState{phase: updateCurrent})
				return
			}
			u.state.Set(updateViewState{phase: updateAvailable, release: *release})
			u.poll()
		})
	}()
}

func (u *appUpdater) poll() {
	if u.ctx.Err() != nil || u.installing {
		return
	}
	state := u.state.Peek()
	if state.phase == updateAvailable && !u.deferred {
		if localSettings.AutoUpdate && time.Since(u.lastAttempt) >= update.CheckInterval {
			u.download(false)
		} else if !localSettings.AutoUpdate && !u.prompted && !u.busy() {
			u.prompted = true
			u.open()
		}
	}
	if u.canAutoInstall() && u.dialog == nil && !u.busy() && windowsIdle() >= update.IdleDelay {
		u.install(true, false)
	}
	if (state.phase == updateCurrent || state.phase == updateUnknown) && time.Since(u.lastCheck) >= update.CheckInterval {
		u.check()
	}
}

func (u *appUpdater) settingChanged() {
	if !localSettings.AutoUpdate && !u.manual && u.cancelFetch != nil {
		u.cancelFetch()
	}
	u.poll()
}

func (u *appUpdater) download(manual bool) {
	state := u.state.Peek()
	if state.phase != updateAvailable && state.phase != updateFailed || u.ctx.Err() != nil {
		return
	}
	u.manual, u.deferred = manual, false
	u.lastAttempt = time.Now()
	ctx, cancel := context.WithCancel(u.ctx)
	u.cancelFetch = cancel
	state.phase, state.message = updateDownloading, ""
	state.progress = update.Progress{Total: state.release.Size}
	u.state.Set(state)
	activityRunning("update", "正在下载更新", "正在准备下载…", 0)
	go func() {
		path, err := u.service.Download(ctx, state.release, u.cache, func(progress update.Progress) {
			fraction := max(0, min(1, float64(progress.Downloaded)/float64(max(1, progress.Total))))
			activityRunning("update", "正在下载更新",
				fmt.Sprintf("%.0f%% · %.1f / %.1f MiB", 100*fraction, mib(progress.Downloaded), mib(progress.Total)), fraction)
			mygo.RunOnMain(func() {
				if ctx.Err() == nil {
					next := u.state.Peek()
					next.progress = progress
					u.state.Set(next)
				}
			})
		})
		mygo.RunOnMain(func() {
			defer cancel()
			u.cancelFetch = nil
			if u.ctx.Err() != nil {
				activityRemove("update")
				return
			}
			next := u.state.Peek()
			switch {
			case ctx.Err() != nil:
				activityRemove("update")
				next.phase = updateAvailable
				u.lastAttempt = time.Time{}
			case err != nil:
				u.logger.Printf("下载浮岛更新失败：%v", err)
				next.phase, next.message = updateFailed, "下载失败，可重试。"
				activityFailed("update", "更新下载失败", "可在更新页重试")
			default:
				next.phase = updateReady
				u.readyPath = path
				activityDone("update", "更新已就绪", "版本 "+next.release.Version+" · 可安装")
			}
			if next.phase == updateFailed && !manual {
				next.phase = updateAvailable
			}
			u.state.Set(next)
		})
	}()
}

func (u *appUpdater) canAutoInstall() bool {
	return !u.installing && !u.manual && !u.deferred && localSettings.AutoUpdate && u.readyPath != ""
}

func (u *appUpdater) install(quit, notify bool) {
	if u.installing || u.readyPath == "" {
		return
	}
	state := u.state.Peek()
	if err := update.StartInstall(u.cache, u.readyPath, state.release, notify); err != nil {
		u.logger.Printf("无法启动更新安装：%v", err)
		u.deferred = true
		if notify {
			state.message = err.Error()
			u.state.Set(state)
		}
		return
	}
	u.installing = true
	activityRemove("update")
	if quit {
		mygo.App.Quit()
	}
}

func (u *appUpdater) open() {
	if u.dialog != nil {
		u.dialog.Focus()
		return
	}
	if u.state.Peek().phase == updateUnknown && u.ctx.Err() == nil {
		u.check()
	}
	u.dialog = mygo.NewWindow(mygo.WindowOptions{
		Title: "浮岛更新", Width: 550, Height: 380, MinWidth: 410, MinHeight: 290,
		Content: ui.View(func() { u.view() }),
	})
	u.dialog.OnClosed(func() { u.dialog = nil })
	u.dialog.Focus()
}

func (u *appUpdater) view() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16), s.Gap(10), s.Background(shellColor)).Children(func() {
		ui.Text(currentVersionText()).Style(s.TextColor(mutedColor), s.FontSize(13))
		ui.DynamicOn(func() updatePhase { return u.state.Get().phase }, func(_ updatePhase) {
			state := u.state.Peek()
			if state.release.Version == "" {
				message := state.message
				if state.phase == updateChecking {
					message = "正在检查更新…"
				} else if state.phase == updateCurrent {
					message = "当前已是最新版本"
				} else if message == "" {
					message = "暂未获得更新信息，可稍后重新检查。"
				}
				ui.Text(message).Style(s.TextColor(textColor))
				if u.ctx.Err() == nil && state.phase != updateChecking {
					ui.Button("重新检查").Style(buttonBase).OnClick(u.check)
				}
				return
			}
			ui.Text(fmt.Sprintf("新版本 %s  ·  %.1f MiB", state.release.Version, mib(state.release.Size))).
				Style(s.TextColor(textColor), s.FontSize(18), s.FontWeight(s.Bold))
			ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
				ui.Text(state.release.Notes).Style(s.TextColor(mutedColor))
			})
			if state.phase == updateDownloading {
				fraction := func() float64 {
					p := u.state.Get().progress
					return float64(p.Downloaded) / float64(max(1, p.Total))
				}
				ui.ProgressBar(fraction).Style(s.Width(s.Fill))
				ui.Text(func() string {
					p := u.state.Get().progress
					return fmt.Sprintf("%.0f%%  ·  %.1f / %.1f MiB  ·  %.1f MiB/s",
						100*fraction(), mib(p.Downloaded), mib(p.Total), p.BytesPerSecond/(1<<20))
				}).Style(s.TextColor(textColor))
			}
			if state.phase == updateReady {
				ui.Text("下载与校验已完成。安装后浮岛会重新启动。").Style(s.TextColor(textColor))
			}
			ui.Text(func() string { return u.state.Get().message }).Style(s.TextColor(mutedColor))
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.Button("稍后再说").Style(buttonBase).OnClick(func() {
					u.deferred = true
					u.dialog.Close()
				})
				switch state.phase {
				case updateAvailable, updateFailed:
					ui.Button("立即更新").Style(buttonBase).OnClick(func() { u.download(true) })
				case updateReady:
					ui.Button("安装并重启").Style(buttonBase).OnClick(func() { u.install(true, true) })
				}
			})
		})
	})
}

func currentVersionText() string {
	if buildMode == "development" {
		return "当前版本：开发版"
	}
	if !update.ValidVersion(appVersion) {
		return "当前版本：未知（本地构建）"
	}
	return "当前版本：" + appVersion
}

func mib(bytes int64) float64 { return float64(bytes) / (1 << 20) }

var (
	getLastInput = user32.NewProc("GetLastInputInfo")
	getTickCount = syscall.NewLazyDLL("kernel32.dll").NewProc("GetTickCount")
)

func windowsIdle() time.Duration {
	info := struct{ size, tick uint32 }{size: 8}
	if ok, _, _ := getLastInput.Call(uintptr(unsafe.Pointer(&info))); ok == 0 {
		return 0
	}
	now, _, _ := getTickCount.Call()
	ms := uint32(now) - info.tick
	if ms > 7*24*60*60*1000 {
		return 0
	}
	return time.Duration(ms) * time.Millisecond
}

func runUpdateHelper() bool {
	if len(os.Args) != 3 || os.Args[1] != update.HelperFlag {
		return false
	}
	if err := update.RunHelper(os.Args[2]); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Print(err)
	}
	return true
}
