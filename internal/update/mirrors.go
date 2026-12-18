package update

import (
	"context"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

func DefaultMirrors() []string {
	return []string{"https://gh-proxy.com/", "https://gh-proxy.org/"}
}

type source struct {
	url     string
	latency time.Duration
}

func (s *Service) sources(ctx context.Context, release Release) []string {
	candidates := s.candidateURLs(release.URL)
	probed := make(chan source, len(candidates))
	for _, candidate := range candidates {
		go func(candidate string) {
			test, cancel := context.WithTimeout(ctx, ProbeTimeout)
			defer cancel()
			start := time.Now()
			req, err := http.NewRequestWithContext(test, http.MethodHead, candidate, nil)
			if err == nil {
				req.Header.Set("Accept-Encoding", "identity")
				res, requestErr := s.HTTP.Do(req)
				if requestErr == nil {
					res.Body.Close()
					if res.StatusCode == http.StatusOK && res.ContentLength == release.Size &&
						!strings.Contains(strings.ToLower(res.Header.Get("Content-Type")), "text/html") {
						delay := time.Since(start)
						s.log("更新源探活成功：%s (%s)", candidate, delay)
						probed <- source{candidate, delay}
						return
					}
				}
			}
			s.log("更新源探活失败：%s", candidate)
			probed <- source{}
		}(candidate)
	}
	var available []source
	for range candidates {
		if item := <-probed; item.url != "" {
			available = append(available, item)
		}
	}
	sort.SliceStable(available, func(i, j int) bool { return available[i].latency < available[j].latency })
	result := make([]string, 0, len(available)+1)
	for _, item := range available {
		result = append(result, item.url)
	}
	if len(result) == 0 || result[len(result)-1] != release.URL {
		result = append(result, release.URL)
	}
	return result
}

func (s *Service) candidateURLs(assetURL string) []string {
	candidates := []string{assetURL}
	seen := map[string]bool{assetURL: true}
	for _, prefix := range s.Mirrors {
		link := strings.TrimRight(strings.TrimSpace(prefix), "/") + "/"
		u, err := url.Parse(link)
		if err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil && u.RawQuery == "" && u.Fragment == "" {
			candidate := link + assetURL
			if !seen[candidate] {
				seen[candidate] = true
				candidates = append(candidates, candidate)
			}
		}
	}
	return candidates
}
