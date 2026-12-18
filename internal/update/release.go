package update

import (
	"bytes"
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

	"golang.org/x/net/html"
)

const (
	Repository    = "Happier-X/island"
	CheckInterval = 6 * time.Hour
	IdleDelay     = 3 * time.Minute
	CheckTimeout  = 10 * time.Second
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
	Web     string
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
		Web:     "https://github.com/" + Repository + "/releases",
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
	apiCtx, cancelAPI := context.WithTimeout(ctx, CheckTimeout)
	release, apiErr := s.checkAPI(apiCtx, current, assetName)
	cancelAPI()
	if apiErr == nil {
		return release, nil
	}
	s.log("GitHub API 更新检查不可用：%v，尝试读取 GitHub 发布页", apiErr)
	pageCtx, cancelPage := context.WithTimeout(ctx, CheckTimeout)
	release, pageErr := s.checkReleasePage(pageCtx, current, assetName)
	cancelPage()
	if pageErr == nil {
		return release, nil
	}
	return nil, fmt.Errorf("GitHub API：%v；发布页：%w", apiErr, pageErr)
}

func (s *Service) checkAPI(ctx context.Context, current, assetName string) (*Release, error) {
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

func (s *Service) checkReleasePage(ctx context.Context, current, assetName string) (*Release, error) {
	if s.Web == "" {
		return nil, errors.New("未配置 GitHub 发布页")
	}
	web := strings.TrimRight(s.Web, "/")
	body, finalURL, err := s.fetchPage(ctx, web+"/latest", 4<<20)
	if err != nil {
		return nil, err
	}
	tag, err := releaseTag(finalURL, web)
	if err != nil {
		return nil, err
	}
	if !Newer(tag, current) {
		s.log("发布页更新检查完成：当前 %s，最新 %s", current, tag)
		return nil, nil
	}
	assets, _, err := s.fetchPage(ctx, web+"/expanded_assets/"+url.PathEscape(tag), 2<<20)
	if err != nil {
		return nil, err
	}
	assetURL, digest, err := findReleaseAsset(assets, tag, assetName, web)
	if err != nil {
		return nil, err
	}
	size, err := s.probeAssetSize(ctx, assetURL)
	if err != nil {
		return nil, err
	}
	return &Release{Version: tag, Notes: releaseNotes(body), URL: assetURL, SHA256: digest, Size: size}, nil
}

func (s *Service) fetchPage(ctx context.Context, pageURL string, limit int64) ([]byte, *url.URL, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", "Island-Updater")
	res, err := s.HTTP.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("GitHub 发布页返回 HTTP %d", res.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, nil, err
	}
	if int64(len(body)) > limit {
		return nil, nil, errors.New("GitHub 发布页响应过大")
	}
	return body, res.Request.URL, nil
}

func releaseTag(finalURL *url.URL, web string) (string, error) {
	base, err := url.Parse(web)
	if err != nil || base.Scheme == "" || base.Host == "" {
		return "", errors.New("GitHub 发布页地址无效")
	}
	if finalURL == nil || !strings.EqualFold(finalURL.Scheme, base.Scheme) || !strings.EqualFold(finalURL.Host, base.Host) {
		return "", errors.New("更新检查被重定向到非官方地址")
	}
	prefix := strings.TrimRight(base.Path, "/") + "/tag/"
	if !strings.HasPrefix(finalURL.Path, prefix) {
		return "", errors.New("未能从 GitHub 发布页确认最新版本")
	}
	tag, err := url.PathUnescape(strings.Trim(strings.TrimPrefix(finalURL.Path, prefix), "/"))
	if err != nil || tag == "" || strings.Contains(tag, "/") || !ValidVersion(tag) {
		return "", errors.New("GitHub 发布页的版本号无效")
	}
	return tag, nil
}

var sha256InText = regexp.MustCompile(`sha256:([0-9a-fA-F]{64})`)

func findReleaseAsset(page []byte, tag, assetName, web string) (string, string, error) {
	doc, err := html.Parse(bytes.NewReader(page))
	if err != nil {
		return "", "", err
	}
	base, err := url.Parse(web)
	if err != nil || base.Scheme == "" || base.Host == "" {
		return "", "", errors.New("GitHub 发布页地址无效")
	}
	expectedPath := "/" + Repository + "/releases/download/" + tag + "/" + assetName
	var matched bool
	var assetURL, digest string
	var inspect func(*html.Node)
	inspect = func(node *html.Node) {
		if assetURL != "" {
			return
		}
		if node.Type == html.ElementNode && node.Data == "li" && hasClass(node, "Box-row") {
			href := firstHref(node)
			parsed, parseErr := url.Parse(href)
			if href != "" && parseErr == nil && parsed.User == nil && parsed.RawQuery == "" && parsed.Fragment == "" &&
				(parsed.Scheme == "" || strings.EqualFold(parsed.Scheme, base.Scheme)) &&
				(parsed.Host == "" || strings.EqualFold(parsed.Host, base.Host)) && parsed.Path == expectedPath {
				matched = true
				assetURL = base.Scheme + "://" + base.Host + expectedPath
				digest = findDigest(node)
				return
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			inspect(child)
		}
	}
	inspect(doc)
	if !matched {
		return "", "", errors.New("最新发布没有当前平台的安装包")
	}
	if !validDigest(digest) {
		return "", "", errors.New("官方发布资产缺少可信的 SHA-256")
	}
	return assetURL, digest, nil
}

func hasClass(node *html.Node, name string) bool {
	value, ok := attrValue(node, "class")
	if !ok {
		return false
	}
	for _, class := range strings.Fields(value) {
		if class == name {
			return true
		}
	}
	return false
}

func attrValue(node *html.Node, key string) (string, bool) {
	for _, attr := range node.Attr {
		if attr.Key == key {
			return attr.Val, true
		}
	}
	return "", false
}

func firstHref(node *html.Node) string {
	var href string
	var walk func(*html.Node) bool
	walk = func(current *html.Node) bool {
		if current.Type == html.ElementNode && current.Data == "a" {
			if value, ok := attrValue(current, "href"); ok {
				href = value
				return true
			}
		}
		for child := current.FirstChild; child != nil; child = child.NextSibling {
			if walk(child) {
				return true
			}
		}
		return false
	}
	walk(node)
	return href
}

func findDigest(node *html.Node) string {
	var digest string
	var walk func(*html.Node) bool
	walk = func(current *html.Node) bool {
		if current.Type == html.ElementNode {
			if value, ok := attrValue(current, "value"); ok {
				if hash, cut := strings.CutPrefix(strings.ToLower(value), "sha256:"); cut && validDigest(hash) {
					digest = hash
					return true
				}
			}
		}
		if current.Type == html.TextNode {
			if match := sha256InText.FindStringSubmatch(current.Data); match != nil {
				digest = strings.ToLower(match[1])
				return true
			}
		}
		for child := current.FirstChild; child != nil; child = child.NextSibling {
			if walk(child) {
				return true
			}
		}
		return false
	}
	walk(node)
	return digest
}

func releaseNotes(body []byte) string {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return ""
	}
	var target *html.Node
	var find func(*html.Node)
	find = func(node *html.Node) {
		if target != nil {
			return
		}
		if node.Type == html.ElementNode && node.Data == "div" {
			if value, _ := attrValue(node, "data-test-selector"); value == "body-content" {
				target = node
				return
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			find(child)
		}
	}
	find(doc)
	if target == nil {
		return ""
	}
	var builder strings.Builder
	writeNodeText(&builder, target)
	lines := strings.Split(builder.String(), "\n")
	cleaned := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.Join(strings.Fields(line), " ")
		if line == "" {
			if len(cleaned) == 0 || cleaned[len(cleaned)-1] == "" {
				continue
			}
		}
		cleaned = append(cleaned, line)
	}
	return strings.TrimSpace(strings.Join(cleaned, "\n"))
}

func writeNodeText(builder *strings.Builder, node *html.Node) {
	switch node.Type {
	case html.TextNode:
		builder.WriteString(node.Data)
		return
	case html.ElementNode:
		block := false
		switch node.Data {
		case "br":
			builder.WriteByte('\n')
			return
		case "li":
			builder.WriteString("\n- ")
		case "p", "div", "h1", "h2", "h3", "h4", "h5", "h6", "ul", "ol", "pre", "blockquote":
			block = true
			builder.WriteByte('\n')
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			writeNodeText(builder, child)
		}
		if block || node.Data == "li" {
			builder.WriteByte('\n')
		}
	}
}

func (s *Service) probeAssetSize(ctx context.Context, assetURL string) (int64, error) {
	candidates := s.candidateURLs(assetURL)
	results := make(chan int64, len(candidates))
	for _, candidate := range candidates {
		go func(candidate string) {
			test, cancel := context.WithTimeout(ctx, ProbeTimeout)
			defer cancel()
			req, err := http.NewRequestWithContext(test, http.MethodHead, candidate, nil)
			if err != nil {
				results <- 0
				return
			}
			req.Header.Set("Accept-Encoding", "identity")
			res, err := s.HTTP.Do(req)
			if err != nil {
				results <- 0
				return
			}
			res.Body.Close()
			if res.StatusCode == http.StatusOK && res.ContentLength > 0 && res.ContentLength <= maxAssetSize &&
				!strings.Contains(strings.ToLower(res.Header.Get("Content-Type")), "text/html") {
				results <- res.ContentLength
				return
			}
			results <- 0
		}(candidate)
	}
	var size int64
	for range candidates {
		current := <-results
		if current == 0 {
			continue
		}
		if size != 0 && size != current {
			return 0, errors.New("各更新源报告的安装包大小不一致")
		}
		size = current
	}
	if size == 0 {
		return 0, errors.New("无法确认最新安装包的大小")
	}
	return size, nil
}

func validDigest(digest string) bool {
	_, err := hex.DecodeString(digest)
	return len(digest) == 64 && err == nil
}
