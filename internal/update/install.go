package update

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const HelperFlag = "--island-apply-update"
const restartFlag = "--island-updated"

type installJob struct {
	PID                      int
	Target, Program, Package string
	Release                  Release
	Notify                   bool
}

type InstallResult struct {
	Version, Error string
	Notify         bool
}

func StartInstall(directory, packagePath string, release Release, notify bool) error {
	program, err := os.Executable()
	if err != nil {
		return err
	}
	target, err := installTarget(runtime.GOOS, program, os.Getenv("APPIMAGE"))
	if err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		// Windows Setup creates and validates the installation directory itself.
		test, err := os.CreateTemp(filepath.Dir(target), ".island-permission-")
		if err != nil {
			return fmt.Errorf("当前安装位置不可写：%w", err)
		}
		if err := errors.Join(test.Close(), os.Remove(test.Name())); err != nil {
			return err
		}
	}
	jobDir, err := os.MkdirTemp(directory, "install-")
	if err != nil {
		return err
	}
	helper := filepath.Join(jobDir, "island-update"+filepath.Ext(program))
	jobFile := filepath.Join(jobDir, "job.json")
	cleanup := func(err error) error {
		_ = os.Remove(jobFile)
		_ = os.Remove(helper)
		_ = os.Remove(jobDir)
		return err
	}
	if err := copyFile(program, helper, 0o700); err != nil {
		return cleanup(err)
	}
	job := installJob{os.Getpid(), target, program, packagePath, release, notify}
	data, err := json.Marshal(job)
	if err != nil {
		return cleanup(err)
	}
	if err := os.WriteFile(jobFile, data, 0o600); err != nil {
		return cleanup(err)
	}
	command := exec.Command(helper, HelperFlag, jobFile)
	configureHelper(command)
	if err := command.Start(); err != nil {
		return cleanup(err)
	}
	_ = command.Process.Release()
	return nil
}

func RunHelper(jobFile string) error {
	data, err := os.ReadFile(jobFile)
	if err != nil {
		return err
	}
	var job installJob
	if err := json.Unmarshal(data, &job); err != nil {
		return err
	}
	if job.PID <= 0 || job.PID == os.Getpid() || !filepath.IsAbs(job.Program) ||
		!filepath.IsAbs(job.Target) || !filepath.IsAbs(job.Package) {
		return errors.New("无效的更新安装任务")
	}
	cache := filepath.Dir(filepath.Dir(jobFile))
	target, err := installTarget(runtime.GOOS, job.Program, os.Getenv("APPIMAGE"))
	if err != nil || target != job.Target || !validDigest(job.Release.SHA256) ||
		job.Package != filepath.Join(cache, job.Release.SHA256+".ready") {
		return errors.New("更新安装任务的目标或更新包无效")
	}
	file, _ := os.OpenFile(filepath.Join(cache, "install.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if file != nil {
		defer file.Close()
		log.SetOutput(file)
	}
	log.Printf("等待浮岛退出，准备安装 %s", job.Release.Version)
	if err := waitParent(job.PID, 30*time.Second); err != nil {
		log.Print(err)
		return err
	}
	if runtime.GOOS == "windows" {
		err = applyWindowsInstall(job, cache, filepath.Dir(jobFile))
	} else {
		err = applyInstall(job, cache, restart)
	}
	if err != nil {
		log.Printf("更新安装失败：%v", err)
		_ = saveResult(cache, InstallResult{job.Release.Version, err.Error(), job.Notify})
		previous := job.Target
		if runtime.GOOS == "windows" {
			previous = job.Program
		}
		if restartErr := restart(previous, cache); restartErr != nil {
			log.Printf("浮岛重新启动失败：%v", restartErr)
		}
	}
	return err
}

func applyWindowsInstall(job installJob, cache, workDir string) error {
	// The download cache is not executable by name. Stage a copy and verify the
	// exact bytes that will be executed, then retain the cache if Setup fails.
	installer := filepath.Join(workDir, "Island-Setup.exe")
	if err := copyFile(job.Package, installer, 0o700); err != nil {
		return err
	}
	defer os.Remove(installer)
	if err := Verify(installer, job.Release.Size, job.Release.SHA256); err != nil {
		return err
	}
	command := exec.Command(installer, "/VERYSILENT", "/SUPPRESSMSGBOXES", "/NORESTART", "/SP-",
		"/RESTARTEXITCODE=3010", "/DIR="+filepath.Dir(job.Target), "/LOG="+filepath.Join(cache, "setup.log"))
	configureHelper(command)
	log.Printf("运行浮岛 %s 的 Windows 安装器", job.Release.Version)
	if err := command.Run(); err != nil {
		return fmt.Errorf("Windows 安装器执行失败（详见 setup.log）：%w", err)
	}
	if info, err := os.Stat(job.Target); err != nil || !info.Mode().IsRegular() {
		return errors.New("安装器退出后未找到浮岛程序")
	}
	if err := saveResult(cache, InstallResult{Version: job.Release.Version, Notify: job.Notify}); err != nil {
		log.Printf("无法记录安装结果：%v", err)
	}
	if err := restart(job.Target, cache); err != nil {
		return fmt.Errorf("已安装更新，重新启动失败：%w", err)
	}
	log.Printf("更新 %s 已安装并请求重启", job.Release.Version)
	_ = os.Remove(job.Package)
	return nil
}

func applyInstall(job installJob, cache string, relaunch func(string, string) error) error {
	if err := Verify(job.Package, job.Release.Size, job.Release.SHA256); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(filepath.Dir(job.Target), ".island-swap-")
	if err != nil {
		return err
	}
	next := filepath.Join(stage, "next")
	old := filepath.Join(stage, "previous")
	keepBackup := false
	defer func() {
		if !keepBackup {
			_ = os.RemoveAll(stage)
		}
	}()
	if runtime.GOOS == "darwin" {
		next, err = unpackApp(job.Package, stage, filepath.Base(job.Target))
	} else {
		err = copyFile(job.Package, next, 0o755)
	}
	if err != nil {
		return err
	}
	if err := os.Rename(job.Target, old); err != nil {
		return err
	}
	rollback := func(cause error) error {
		if _, err := os.Lstat(job.Target); err == nil {
			if err := os.Rename(job.Target, filepath.Join(stage, "failed")); err != nil {
				keepBackup = true
				return errors.Join(cause, fmt.Errorf("旧版备份保留于 %s：%w", old, err))
			}
		}
		if err := os.Rename(old, job.Target); err != nil {
			keepBackup = true
			return errors.Join(cause, fmt.Errorf("旧版备份保留于 %s：%w", old, err))
		}
		return cause
	}
	if err := os.Rename(next, job.Target); err != nil {
		return rollback(err)
	}
	if err := saveResult(cache, InstallResult{Version: job.Release.Version, Notify: job.Notify}); err != nil {
		return rollback(err)
	}
	if err := relaunch(job.Target, cache); err != nil {
		return rollback(err)
	}
	log.Printf("更新 %s 已安装并请求重启", job.Release.Version)
	_ = os.Remove(job.Package)
	return nil
}

func installTarget(platform, program, appImage string) (string, error) {
	switch platform {
	case "windows":
		local, err := os.UserCacheDir()
		if err != nil || !filepath.IsAbs(local) {
			return "", errors.New("无法找到 Windows 当前用户的安装目录")
		}
		return filepath.Join(local, "Programs", "Island", "Island.exe"), nil
	case "darwin":
		for path := filepath.Dir(program); path != filepath.Dir(path); path = filepath.Dir(path) {
			if strings.HasSuffix(path, ".app") {
				return path, nil
			}
		}
	case "linux":
		if filepath.IsAbs(appImage) && strings.EqualFold(filepath.Ext(appImage), ".AppImage") {
			return appImage, nil
		}
		if strings.EqualFold(filepath.Ext(program), ".AppImage") {
			return program, nil
		}
	}
	return "", errors.New("当前安装不是可原地替换的应用包")
}

func unpackApp(archive, directory, name string) (string, error) {
	reader, err := zip.OpenReader(archive)
	if err != nil {
		return "", err
	}
	defer reader.Close()
	var total uint64
	for _, entry := range reader.File {
		raw := strings.TrimSuffix(entry.Name, "/")
		if raw != name && !strings.HasPrefix(raw, name+"/") {
			return "", errors.New("应用压缩包结构无效")
		}
		local, err := filepath.Localize(raw)
		if err != nil || strings.Contains(raw, "\\") {
			return "", errors.New("应用压缩包含有不安全路径")
		}
		path := filepath.Join(directory, local)
		if entry.FileInfo().IsDir() {
			if err := os.MkdirAll(path, 0o755); err != nil {
				return "", err
			}
			continue
		}
		if !entry.Mode().IsRegular() || entry.UncompressedSize64 > maxAssetSize || total+entry.UncompressedSize64 > maxAssetSize {
			return "", errors.New("应用压缩包含有不支持的文件或过大")
		}
		total += entry.UncompressedSize64
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return "", err
		}
		input, err := entry.Open()
		if err != nil {
			return "", err
		}
		err = writeFrom(path, input, entry.Mode().Perm()|0o600)
		_ = input.Close()
		if err != nil {
			return "", err
		}
	}
	app := filepath.Join(directory, name)
	info, err := os.Stat(filepath.Join(app, "Contents", "MacOS", "Island"))
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		return "", errors.New("应用包缺少可执行的浮岛程序")
	}
	return app, nil
}

func restart(target, cache string) error {
	var command *exec.Cmd
	if runtime.GOOS == "darwin" {
		command = exec.Command("/usr/bin/open", "-a", target, "--args", restartFlag, cache)
	} else {
		command = exec.Command(target, restartFlag, cache)
		command.Dir = filepath.Dir(target)
		if runtime.GOOS == "linux" {
			for _, variable := range os.Environ() {
				name, _, _ := strings.Cut(variable, "=")
				switch name {
				case "APPIMAGE", "APPDIR", "ARGV0", "OWD", "LD_LIBRARY_PATH":
				default:
					command.Env = append(command.Env, variable)
				}
			}
		}
	}
	if err := command.Start(); err != nil {
		return err
	}
	return command.Process.Release()
}

func copyFile(source, destination string, mode os.FileMode) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	return writeFrom(destination, input, mode)
}

func writeFrom(path string, source io.Reader, mode os.FileMode) error {
	out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, source)
	return errors.Join(err, out.Close())
}

func saveResult(cache string, result InstallResult) error {
	data, err := json.Marshal(result)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(cache, "install-result.json"), data, 0o600)
}

func ReadResult(cache string) (InstallResult, error) {
	var result InstallResult
	path := filepath.Join(cache, "install-result.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return result, err
	}
	_ = os.Remove(path)
	err = json.Unmarshal(data, &result)
	return result, err
}

func CleanupHelpers(cache string) {
	entries, _ := os.ReadDir(cache)
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "install-") {
			continue
		}
		info, err := entry.Info()
		if err != nil || time.Since(info.ModTime()) < time.Hour {
			continue
		}
		dir := filepath.Join(cache, entry.Name())
		files, _ := os.ReadDir(dir)
		for _, file := range files {
			if file.Type().IsRegular() && strings.HasPrefix(file.Name(), "island-update") {
				if os.Remove(filepath.Join(dir, file.Name())) == nil {
					_ = os.Remove(filepath.Join(dir, "job.json"))
					_ = os.Remove(dir)
				}
			}
		}
	}
}
