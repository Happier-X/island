package update

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const (
	Repository    = "Happier-X/island"
	CheckInterval = 6 * time.Hour
	IdleDelay     = 3 * time.Minute
	CheckTimeout  = 8 * time.Second
	ProbeTimeout  = 4 * time.Second
	DownloadLimit = 12 * time.Minute
	maxAssetSize  = 1 << 30
)

type Release struct {
	Version, Notes, URL, SHA256 string
	Size                        int64
}

type Service struct {
	HTTP    *http.Client
	API     string
	Mirrors []string
	Log     func(string, ...any)
}

func NewService(logger func(string, ...any)) *Service {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	transport.TLSHandshakeTimeout = 6 * time.Second
	transport.ResponseHeaderTimeout = 8 * time.Second
	return &Service{
		HTTP: &http.Client{Transport: transport, CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if req.URL.Scheme != "https" || req.URL.User != nil || len(via) >= 8 {
				return errors.New("不安全或过多的下载重定向")
			}
			return nil
		}},
		API:     "https://api.github.com/repos/" + Repository + "/releases/latest",
		Mirrors: DefaultMirrors(), Log: logger,
	}
}

func (s *Service) log(format string, args ...any) {
	if s.Log != nil {
		s.Log(format, args...)
	}
}

var semverRE = regexp.MustCompile(`^v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$`)

func ValidVersion(version string) bool {
	match := semverRE.FindStringSubmatch(version)
	if match == nil {
		return false
	}
	for _, part := range strings.Split(match[4], ".") {
		if len(part) > 1 && part[0] == '0' && numeric(part) {
			return false
		}
	}
	return true
}

func numeric(s string) bool { return s != "" && strings.Trim(s, "0123456789") == "" }

func compareNumber(a, b string) int {
	if len(a) != len(b) {
		return len(a) - len(b)
	}
	return strings.Compare(a, b)
}

func Newer(candidate, current string) bool {
	if !ValidVersion(candidate) || !ValidVersion(current) {
		return false
	}
	a, b := semverRE.FindStringSubmatch(candidate), semverRE.FindStringSubmatch(current)
	for i := 1; i <= 3; i++ {
		if c := compareNumber(a[i], b[i]); c != 0 {
			return c > 0
		}
	}
	if a[4] == "" || b[4] == "" {
		return a[4] == "" && b[4] != ""
	}
	x, y := strings.Split(a[4], "."), strings.Split(b[4], ".")
	for i := 0; i < min(len(x), len(y)); i++ {
		if x[i] == y[i] {
			continue
		}
		if numeric(x[i]) && numeric(y[i]) {
			return compareNumber(x[i], y[i]) > 0
		}
		if numeric(x[i]) != numeric(y[i]) {
			return numeric(y[i])
		}
		return x[i] > y[i]
	}
	return len(x) > len(y)
}

func AssetName(goos, arch string) string {
	switch goos {
	case "windows":
		if arch == "amd64" {
			return "Island-Setup.exe"
		}
		if arch == "arm64" {
			return "Island-Setup-arm64.exe"
		}
	case "darwin":
		return "Island-darwin-" + arch + ".app.zip"
	case "linux":
		return "Island-linux-" + arch + ".AppImage"
	}
	return ""
}

func (s *Service) Check(ctx context.Context, current, assetName string) (*Release, error) {
	if !ValidVersion(current) || assetName == "" {
		return nil, errors.New("当前构建缺少发布版本或平台不受支持")
	}
	var last error
	for attempt := 0; attempt < 2; attempt++ {
		result, err := s.checkOnce(ctx, current, assetName)
		if err == nil {
			return result, nil
		}
		last = err
		s.log("更新检查第 %d 次失败：%v", attempt+1, err)
		if attempt == 0 {
			select {
			case <-time.After(time.Second):
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
	}
	return nil, last
}

func (s *Service) checkOnce(ctx context.Context, current, assetName string) (*Release, error) {
	ctx, cancel := context.WithTimeout(ctx, CheckTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.API, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Island-Updater")
	res, err := s.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub Releases 返回 HTTP %d", res.StatusCode)
	}
	var manifest struct {
		Tag        string `json:"tag_name"`
		Notes      string `json:"body"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
		Assets     []struct {
			Name, State, Digest string
			URL                 string `json:"browser_download_url"`
			Size                int64
		}
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(&manifest); err != nil {
		return nil, err
	}
	if manifest.Draft || manifest.Prerelease || !Newer(manifest.Tag, current) {
		s.log("更新检查完成：当前 %s，最新 %s", current, manifest.Tag)
		return nil, nil
	}
	for _, asset := range manifest.Assets {
		if asset.Name != assetName || asset.State != "uploaded" {
			continue
		}
		hash, ok := strings.CutPrefix(strings.ToLower(asset.Digest), "sha256:")
		u, err := url.Parse(asset.URL)
		if !ok || !validDigest(hash) || asset.Size <= 0 || asset.Size > maxAssetSize || err != nil ||
			u.Scheme != "https" || u.Host != "github.com" || u.User != nil ||
			u.Path != "/"+Repository+"/releases/download/"+manifest.Tag+"/"+assetName {
			return nil, errors.New("官方发布资产缺少可信的 SHA-256、大小或下载地址")
		}
		return &Release{manifest.Tag, manifest.Notes, asset.URL, hash, asset.Size}, nil
	}
	return nil, errors.New("最新发布没有当前平台的安装包")
}

func validDigest(digest string) bool {
	_, err := hex.DecodeString(digest)
	return len(digest) == 64 && err == nil
}
