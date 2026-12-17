package update

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSemanticVersions(t *testing.T) {
	for _, pair := range [][2]string{
		{"v0.10.0", "v0.9.99"}, {"1.0.0", "1.0.0-rc.2"}, {"1.0.0-rc.10", "1.0.0-rc.2"},
	} {
		if !Newer(pair[0], pair[1]) || Newer(pair[1], pair[0]) {
			t.Fatalf("invalid version order: %v", pair)
		}
	}
	if ValidVersion("1.0.0-01") || Newer("1.0.0+new", "1.0.0+old") {
		t.Fatal("invalid prerelease or build metadata precedence")
	}
}

func TestOfficialReleaseNeedsDigest(t *testing.T) {
	asset := AssetName("windows", "amd64")
	if asset != "Island-Setup.exe" {
		t.Fatalf("expected Windows setup package, got %q", asset)
	}
	var digest atomic.Value
	digest.Store("")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"tag_name":"v0.4.0","body":"notes","assets":[{"name":"Island.exe","state":"uploaded","size":8,"browser_download_url":"https://github.com/Happier-X/island/releases/download/v0.4.0/Island.exe","digest":"sha256:%s"},{"name":%q,"state":"uploaded","size":8,"browser_download_url":"https://github.com/Happier-X/island/releases/download/v0.4.0/%s","digest":%q}]}`, strings.Repeat("a", 64), asset, asset, digest.Load())
	}))
	defer server.Close()
	service := Service{HTTP: server.Client(), API: server.URL}
	if _, err := service.checkOnce(context.Background(), "0.3.0", asset); err == nil {
		t.Fatal("accepted unchecked release")
	}
	digest.Store("sha256:" + strings.Repeat("a", 64))
	release, err := service.checkOnce(context.Background(), "0.3.0", asset)
	if err != nil || release == nil || release.Notes != "notes" || release.Size != 8 {
		t.Fatalf("unexpected release: %+v, %v", release, err)
	}
}

func TestDownloadFallsBackFromTamperedMirror(t *testing.T) {
	data := "trusted release package"
	var mirrorUsed, upstreamUsed atomic.Bool
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Length", fmt.Sprint(len(data)))
		if strings.HasPrefix(req.URL.Path, "/mirror/") {
			if req.Method == http.MethodGet {
				mirrorUsed.Store(true)
				fmt.Fprint(w, strings.Repeat("x", len(data)))
			}
			return
		}
		if req.Method == http.MethodHead {
			time.Sleep(40 * time.Millisecond)
			return
		}
		upstreamUsed.Store(true)
		fmt.Fprint(w, data)
	}))
	defer server.Close()
	service := Service{HTTP: server.Client(), Mirrors: []string{server.URL + "/mirror/"}}
	release := Release{URL: server.URL + "/official", SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(data))), Size: int64(len(data))}
	path, err := service.Download(context.Background(), release, t.TempDir(), nil)
	if err != nil || !mirrorUsed.Load() || !upstreamUsed.Load() {
		t.Fatalf("fallback failed: %v, mirror=%v upstream=%v", err, mirrorUsed.Load(), upstreamUsed.Load())
	}
	if err := Verify(path, release.Size, release.SHA256); err != nil {
		t.Fatal(err)
	}
}

func TestDownloadRestartsAfterCorruptPartial(t *testing.T) {
	part := filepath.Join(t.TempDir(), "download.part")
	if err := os.WriteFile(part, []byte("bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	var resumed atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Range") == "bytes=3-" {
			resumed.Store(true)
			w.Header().Set("Content-Range", "bytes 3-5/6")
			w.WriteHeader(http.StatusPartialContent)
			fmt.Fprint(w, "def")
			return
		}
		fmt.Fprint(w, "abcdef")
	}))
	defer server.Close()
	service := Service{HTTP: server.Client()}
	release := Release{Size: 6, SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("abcdef")))}
	if err := service.downloadVerified(context.Background(), server.URL, part, release, nil); err != nil || !resumed.Load() {
		t.Fatalf("did not recover from a corrupt partial: %v", err)
	}
}

func TestDownloadResumesCorrectRange(t *testing.T) {
	part := filepath.Join(t.TempDir(), "download.part")
	if err := os.WriteFile(part, []byte("abc"), 0o600); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Range") != "bytes=3-" {
			http.Error(w, "missing range", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Range", "bytes 3-5/6")
		w.WriteHeader(http.StatusPartialContent)
		fmt.Fprint(w, "def")
	}))
	defer server.Close()
	service := Service{HTTP: server.Client()}
	var progress Progress
	if err := service.downloadFrom(context.Background(), server.URL, part, 6, func(p Progress) { progress = p }); err != nil {
		t.Fatal(err)
	}
	if err := Verify(part, 6, fmt.Sprintf("%x", sha256.Sum256([]byte("abcdef")))); err != nil || progress.Downloaded != 6 {
		t.Fatalf("resume produced wrong bytes or progress: %v, %+v", err, progress)
	}
}

func TestInstallRestoresOldExecutableOnRelaunchFailure(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("portable executable swap tested on Windows/Linux")
	}
	root := t.TempDir()
	target, asset := filepath.Join(root, "Island.exe"), filepath.Join(root, "update.ready")
	for path, content := range map[string]string{target: "old", asset: "new"} {
		if err := os.WriteFile(path, []byte(content), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	job := installJob{Target: target, Package: asset, Release: Release{Size: 3, SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("new")))}}
	if err := applyInstall(job, root, func(string, string) error { return errors.New("test relaunch failure") }); err == nil {
		t.Fatal("expected relaunch error")
	}
	if content, err := os.ReadFile(target); err != nil || string(content) != "old" {
		t.Fatalf("old executable was not restored: %s %v", content, err)
	}
}

func TestAppZipRejectsTraversal(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "application.zip")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	entry, err := writer.Create("Island.app/../escaped")
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprint(entry, "bad")
	if err := errors.Join(writer.Close(), file.Close()); err != nil {
		t.Fatal(err)
	}
	if _, err := unpackApp(path, root, "Island.app"); err == nil {
		t.Fatal("accepted archive traversal")
	}
}
