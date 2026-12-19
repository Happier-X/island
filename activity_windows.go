package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Live activities let scripts and built-in tasks push progress and status to
// the island over a loopback-only HTTP API.

type liveActivity struct {
	ID       string    `json:"id"`
	Title    string    `json:"title"`
	Detail   string    `json:"detail,omitempty"`
	Progress float64   `json:"progress"` // -1 means indeterminate, otherwise 0..1
	State    string    `json:"state"`    // running, done or error
	Updated  time.Time `json:"updated"`
	Expires  time.Time `json:"-"`
}

type activityFeed interface {
	subscribe(func([]liveActivity))
	prune(time.Time)
	list() []liveActivity
}

type activityCenter struct {
	mu       sync.Mutex
	items    map[string]liveActivity
	order    []string
	listener func([]liveActivity)
}

func newActivityCenter() *activityCenter {
	return &activityCenter{items: map[string]liveActivity{}}
}

var defaultActivities = newActivityCenter()

func (c *activityCenter) subscribe(fn func([]liveActivity)) {
	c.mu.Lock()
	c.listener = fn
	snapshot := c.snapshotLocked()
	c.mu.Unlock()
	if fn != nil {
		fn(snapshot)
	}
}

func (c *activityCenter) notify(list []liveActivity) {
	c.mu.Lock()
	fn := c.listener
	c.mu.Unlock()
	if fn != nil {
		fn(list)
	}
}

func (c *activityCenter) list() []liveActivity {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.snapshotLocked()
}

func (c *activityCenter) snapshotLocked() []liveActivity {
	if len(c.order) == 0 {
		return nil
	}
	result := make([]liveActivity, 0, len(c.order))
	for _, id := range c.order {
		if item, ok := c.items[id]; ok {
			result = append(result, item)
		}
	}
	return result
}

func (c *activityCenter) get(id string) (liveActivity, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	item, ok := c.items[id]
	return item, ok
}

func (c *activityCenter) hasRunning() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, item := range c.items {
		if item.State == "running" {
			return true
		}
	}
	return false
}

func normalizeActivity(item liveActivity, now time.Time) liveActivity {
	if item.State == "" {
		item.State = "running"
	}
	item.Progress = max(-1, min(1, item.Progress))
	item.Updated = now
	return item
}

func (c *activityCenter) upsert(item liveActivity) {
	now := time.Now()
	item = normalizeActivity(item, now)
	c.mu.Lock()
	if _, exists := c.items[item.ID]; !exists {
		c.order = append(c.order, item.ID)
	}
	c.items[item.ID] = item
	list := c.snapshotLocked()
	c.mu.Unlock()
	c.notify(list)
}

func (c *activityCenter) remove(id string) {
	c.mu.Lock()
	if _, ok := c.items[id]; !ok {
		c.mu.Unlock()
		return
	}
	delete(c.items, id)
	for i, existing := range c.order {
		if existing == id {
			c.order = append(c.order[:i], c.order[i+1:]...)
			break
		}
	}
	list := c.snapshotLocked()
	c.mu.Unlock()
	c.notify(list)
}

func (c *activityCenter) clear() {
	c.mu.Lock()
	if len(c.items) == 0 {
		c.mu.Unlock()
		return
	}
	c.items = map[string]liveActivity{}
	c.order = nil
	c.mu.Unlock()
	c.notify(nil)
}

func (c *activityCenter) prune(now time.Time) {
	c.mu.Lock()
	changed := false
	kept := c.order[:0]
	for _, id := range c.order {
		item, ok := c.items[id]
		if !ok {
			continue
		}
		if !item.Expires.IsZero() && !now.Before(item.Expires) {
			delete(c.items, id)
			changed = true
			continue
		}
		kept = append(kept, id)
	}
	c.order = kept
	var list []liveActivity
	if changed {
		list = c.snapshotLocked()
	}
	c.mu.Unlock()
	if changed {
		c.notify(list)
	}
}

func activityRunning(id, title, detail string, progress float64) {
	defaultActivities.upsert(liveActivity{ID: id, Title: title, Detail: detail, Progress: progress, State: "running"})
}

func activityDone(id, title, detail string) {
	defaultActivities.upsert(liveActivity{ID: id, Title: title, Detail: detail, Progress: -1, State: "done", Expires: time.Now().Add(5 * time.Second)})
}

func activityFailed(id, title, detail string) {
	defaultActivities.upsert(liveActivity{ID: id, Title: title, Detail: detail, Progress: -1, State: "error", Expires: time.Now().Add(6 * time.Second)})
}

func activityRemove(id string) {
	defaultActivities.remove(id)
}

type activityDiscovery struct {
	Port  int    `json:"port"`
	Token string `json:"token"`
	URL   string `json:"url"`
	PID   int    `json:"pid"`
}

type activityServer struct {
	center    *activityCenter
	token     string
	listener  net.Listener
	server    *http.Server
	discovery string
	closeOnce sync.Once
}

type activityRequest struct {
	ID       string   `json:"id"`
	Title    *string  `json:"title"`
	Detail   *string  `json:"detail"`
	Progress *float64 `json:"progress"`
	State    *string  `json:"state"`
	TTL      *float64 `json:"ttl"`
}

func randomActivityToken() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func randomActivityID() string {
	buf := make([]byte, 4)
	if _, err := rand.Read(buf); err != nil {
		return "activity-" + time.Now().Format("150405")
	}
	return "a-" + hex.EncodeToString(buf)
}

func activityDiscoveryPath() (string, error) {
	path, err := settingsPath()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(path), "activity.json"), nil
}

func startActivityServer(center *activityCenter) (*activityServer, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	token, err := randomActivityToken()
	if err != nil {
		listener.Close()
		return nil, err
	}
	discoveryPath, err := activityDiscoveryPath()
	if err != nil {
		listener.Close()
		return nil, err
	}
	server := &activityServer{center: center, token: token, listener: listener, discovery: discoveryPath}
	server.server = &http.Server{Handler: server.handler(), ReadHeaderTimeout: 5 * time.Second}
	port := listener.Addr().(*net.TCPAddr).Port
	info := activityDiscovery{Port: port, Token: token, URL: "http://127.0.0.1:" + itoa(port), PID: os.Getpid()}
	data, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		listener.Close()
		return nil, err
	}
	dir := filepath.Dir(discoveryPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		listener.Close()
		return nil, err
	}
	tmp, err := os.CreateTemp(dir, ".activity-*.tmp")
	if err != nil {
		listener.Close()
		return nil, err
	}
	tmpPath := tmp.Name()
	_, writeErr := tmp.Write(data)
	closeErr := tmp.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		_ = os.Remove(tmpPath)
		listener.Close()
		return nil, err
	}
	if err := os.Rename(tmpPath, discoveryPath); err != nil {
		_ = os.Remove(tmpPath)
		listener.Close()
		return nil, err
	}
	go func() {
		_ = server.server.Serve(listener)
	}()
	return server, nil
}

func (s *activityServer) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/activity", s.handleCollection)
	mux.HandleFunc("/activity/clear", s.handleClear)
	mux.HandleFunc("/activity/", s.handleItem)
	return mux
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	var buf [20]byte
	index := len(buf)
	for value > 0 {
		index--
		buf[index] = byte('0' + value%10)
		value /= 10
	}
	return string(buf[index:])
}

func (s *activityServer) close() {
	if s == nil {
		return
	}
	s.closeOnce.Do(func() {
		if s.server != nil {
			_ = s.server.Close()
		}
		if s.listener != nil {
			_ = s.listener.Close()
		}
		if data, err := os.ReadFile(s.discovery); err == nil {
			var info activityDiscovery
			if json.Unmarshal(data, &info) == nil && info.Token == s.token {
				_ = os.Remove(s.discovery)
			}
		}
	})
}

func (s *activityServer) authorized(r *http.Request) bool {
	if r.Header.Get("X-Island-Token") == s.token {
		return true
	}
	if header := r.Header.Get("Authorization"); strings.HasPrefix(header, "Bearer ") &&
		strings.TrimSpace(strings.TrimPrefix(header, "Bearer ")) == s.token {
		return true
	}
	return r.URL.Query().Get("token") == s.token
}

func writeActivityJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func (s *activityServer) handleCollection(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		writeActivityJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid token"})
		return
	}
	switch r.Method {
	case http.MethodGet:
		list := s.center.list()
		if list == nil {
			list = []liveActivity{}
		}
		writeActivityJSON(w, http.StatusOK, list)
	case http.MethodPost, http.MethodPut:
		body, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
		if err != nil {
			writeActivityJSON(w, http.StatusBadRequest, map[string]string{"error": "cannot read body"})
			return
		}
		var request activityRequest
		if err := json.Unmarshal(body, &request); err != nil {
			writeActivityJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
			return
		}
		item, err := s.applyRequest(request)
		if err != nil {
			writeActivityJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeActivityJSON(w, http.StatusOK, item)
	case http.MethodDelete:
		id := r.URL.Query().Get("id")
		if id == "" {
			s.center.clear()
		} else {
			s.center.remove(id)
		}
		writeActivityJSON(w, http.StatusOK, map[string]bool{"ok": true})
	default:
		w.Header().Set("Allow", "GET, POST, DELETE")
		writeActivityJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
	}
}

func (s *activityServer) handleClear(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		writeActivityJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid token"})
		return
	}
	if r.Method != http.MethodPost && r.Method != http.MethodDelete {
		writeActivityJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	s.center.clear()
	writeActivityJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *activityServer) handleItem(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		writeActivityJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid token"})
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/activity/")
	if id == "" || strings.Contains(id, "/") {
		writeActivityJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}
	switch r.Method {
	case http.MethodDelete:
		s.center.remove(id)
		writeActivityJSON(w, http.StatusOK, map[string]bool{"ok": true})
	case http.MethodGet:
		item, ok := s.center.get(id)
		if !ok {
			writeActivityJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
			return
		}
		writeActivityJSON(w, http.StatusOK, item)
	default:
		writeActivityJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
	}
}

func (s *activityServer) applyRequest(request activityRequest) (liveActivity, error) {
	now := time.Now()
	id := strings.TrimSpace(request.ID)
	if id == "" {
		id = randomActivityID()
	}
	existing, exists := s.center.get(id)
	item := liveActivity{ID: id, Progress: -1, State: "running"}
	if exists {
		item = existing
	}
	if request.Title != nil {
		item.Title = strings.TrimSpace(*request.Title)
	}
	if request.Detail != nil {
		item.Detail = strings.TrimSpace(*request.Detail)
	}
	if request.Progress != nil {
		item.Progress = mathClamp(*request.Progress, -1, 1)
	}
	if request.State != nil {
		state := strings.ToLower(strings.TrimSpace(*request.State))
		switch state {
		case "running", "done", "error", "failed", "success":
			if state == "failed" {
				state = "error"
			}
			if state == "success" {
				state = "done"
			}
			item.State = state
		default:
			return liveActivity{}, errors.New("state must be running, done or error")
		}
	}
	if item.Title == "" {
		return liveActivity{}, errors.New("title is required")
	}
	item.Expires = time.Time{}
	if item.State != "running" {
		item.Expires = now.Add(5 * time.Second)
	}
	if request.TTL != nil {
		if *request.TTL > 0 {
			item.Expires = now.Add(time.Duration(*request.TTL * float64(time.Second)))
		} else {
			item.Expires = time.Time{}
		}
	}
	s.center.upsert(item)
	return item, nil
}

func mathClamp(value, low, high float64) float64 {
	return max(low, min(high, value))
}

func formatActivityTime(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	seconds := int(d / time.Second)
	return fmt.Sprintf("%02d:%02d", seconds/60, seconds%60)
}
