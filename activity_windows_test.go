package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestActivityCenterLifecycle(t *testing.T) {
	center := newActivityCenter()
	var received [][]liveActivity
	center.subscribe(func(list []liveActivity) {
		received = append(received, append([]liveActivity(nil), list...))
	})
	if len(received) != 1 || len(received[0]) != 0 {
		t.Fatalf("initial subscription = %+v", received)
	}

	center.upsert(liveActivity{ID: "one", Title: "One", Progress: 2})
	center.upsert(liveActivity{ID: "two", Title: "Two", Progress: -5, State: "done"})
	center.upsert(liveActivity{ID: "one", Title: "One Updated", Progress: 0.5})
	list := center.list()
	if len(list) != 2 || list[0].ID != "one" || list[1].ID != "two" {
		t.Fatalf("upsert order = %+v", list)
	}
	if list[0].Title != "One Updated" || list[0].Progress != 0.5 {
		t.Fatalf("updated item = %+v", list[0])
	}
	if list[1].Progress != -1 {
		t.Fatalf("progress should clamp to -1, got %v", list[1].Progress)
	}
	if received[1][0].Progress != 1 {
		t.Fatalf("progress should clamp to 1, got %v", received[1][0].Progress)
	}
	if !center.hasRunning() {
		t.Fatal("running item should be detected")
	}

	center.remove("missing")
	before := len(received)
	center.remove("one")
	if len(received) != before+1 || len(center.list()) != 1 || center.hasRunning() {
		t.Fatalf("remove result = %+v, notifications = %d", center.list(), len(received)-before)
	}
	center.clear()
	if len(center.list()) != 0 {
		t.Fatalf("clear left items: %+v", center.list())
	}
	center.clear()
}

func TestActivityCenterPrunesExpiredItems(t *testing.T) {
	center := newActivityCenter()
	var last []liveActivity
	center.subscribe(func(list []liveActivity) { last = list })
	now := time.Now()
	center.upsert(liveActivity{ID: "expired", Title: "Expired", Expires: now.Add(-time.Second)})
	center.upsert(liveActivity{ID: "alive", Title: "Alive", Expires: now.Add(time.Minute)})
	center.upsert(liveActivity{ID: "forever", Title: "Forever"})
	center.prune(now)
	if len(last) != 2 || last[0].ID != "alive" || last[1].ID != "forever" {
		t.Fatalf("pruned list = %+v", last)
	}
	notifications := 0
	center.subscribe(func([]liveActivity) { notifications++ })
	center.prune(now)
	if notifications != 1 {
		t.Fatalf("unchanged prune should not queue extra notification, got %d", notifications)
	}
}

func TestActivityHelpersUpdateDefaultCenter(t *testing.T) {
	previous := defaultActivities
	center := newActivityCenter()
	defaultActivities = center
	defer func() { defaultActivities = previous }()

	activityRunning("task", "Task", "50%", 0.5)
	item, ok := center.get("task")
	if !ok || item.State != "running" || item.Progress != 0.5 || !item.Expires.IsZero() {
		t.Fatalf("running activity = %+v, %v", item, ok)
	}
	activityDone("task", "Task", "Done")
	item, _ = center.get("task")
	if item.State != "done" || item.Progress != -1 || item.Expires.IsZero() {
		t.Fatalf("done activity = %+v", item)
	}
	activityFailed("task", "Task", "Failed")
	item, _ = center.get("task")
	if item.State != "error" || item.Expires.IsZero() {
		t.Fatalf("failed activity = %+v", item)
	}
	activityRemove("task")
	if len(center.list()) != 0 {
		t.Fatalf("remove left items: %+v", center.list())
	}
}

func newTestActivityServer(t *testing.T) *activityServer {
	t.Helper()
	return &activityServer{
		center:    newActivityCenter(),
		token:     "secret",
		discovery: filepath.Join(t.TempDir(), "activity.json"),
	}
}

func serveActivity(t *testing.T, server *activityServer, method, target, token string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var payload io.Reader
	switch value := body.(type) {
	case nil:
	case string:
		payload = strings.NewReader(value)
	default:
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		payload = bytes.NewReader(data)
	}
	request := httptest.NewRequest(method, target, payload)
	if token != "" {
		request.Header.Set("X-Island-Token", token)
	}
	recorder := httptest.NewRecorder()
	server.handler().ServeHTTP(recorder, request)
	return recorder
}

func decodeActivity[T any](t *testing.T, recorder *httptest.ResponseRecorder) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(recorder.Body.Bytes(), &value); err != nil {
		t.Fatalf("decode response %q: %v", recorder.Body.String(), err)
	}
	return value
}

func TestActivityServerAuth(t *testing.T) {
	server := newTestActivityServer(t)
	for _, test := range []struct {
		name   string
		target string
		token  string
		want   int
	}{
		{name: "missing", target: "/activity", want: http.StatusUnauthorized},
		{name: "wrong header", target: "/activity", token: "wrong", want: http.StatusUnauthorized},
		{name: "header", target: "/activity", token: "secret", want: http.StatusOK},
		{name: "query", target: "/activity?token=secret", want: http.StatusOK},
		{name: "clear missing", target: "/activity/clear", want: http.StatusUnauthorized},
		{name: "item missing", target: "/activity/missing", want: http.StatusUnauthorized},
	} {
		t.Run(test.name, func(t *testing.T) {
			recorder := serveActivity(t, server, http.MethodGet, test.target, test.token, nil)
			if recorder.Code != test.want {
				t.Fatalf("status = %d, want %d: %s", recorder.Code, test.want, recorder.Body.String())
			}
		})
	}
	for _, header := range []string{"X-Island-Token", "Authorization"} {
		request := httptest.NewRequest(http.MethodGet, "/activity", nil)
		if header == "Authorization" {
			request.Header.Set(header, "Bearer secret")
		} else {
			request.Header.Set(header, "secret")
		}
		recorder := httptest.NewRecorder()
		server.handler().ServeHTTP(recorder, request)
		if recorder.Code != http.StatusOK {
			t.Fatalf("%s auth status = %d", header, recorder.Code)
		}
	}
}

func TestActivityServerCRUD(t *testing.T) {
	server := newTestActivityServer(t)

	recorder := serveActivity(t, server, http.MethodGet, "/activity", "secret", nil)
	if recorder.Code != http.StatusOK || strings.TrimSpace(recorder.Body.String()) != "[]" {
		t.Fatalf("empty list = %d %q", recorder.Code, recorder.Body.String())
	}

	recorder = serveActivity(t, server, http.MethodPost, "/activity", "secret", map[string]any{
		"id": "build", "title": "构建中", "detail": "50%", "progress": 0.5,
	})
	if recorder.Code != http.StatusOK {
		t.Fatalf("create = %d %s", recorder.Code, recorder.Body.String())
	}
	created := decodeActivity[liveActivity](t, recorder)
	if created.ID != "build" || created.Title != "构建中" || created.Detail != "50%" || created.Progress != 0.5 || created.State != "running" {
		t.Fatalf("created item = %+v", created)
	}
	if _, ok := server.center.get("build"); !ok {
		t.Fatal("created activity was not stored")
	}

	recorder = serveActivity(t, server, http.MethodPost, "/activity", "secret", map[string]any{
		"id": "build", "progress": 2.0,
	})
	updated := decodeActivity[liveActivity](t, recorder)
	if updated.Title != "构建中" || updated.Detail != "50%" || updated.Progress != 1 {
		t.Fatalf("updated item = %+v", updated)
	}

	recorder = serveActivity(t, server, http.MethodPut, "/activity", "secret", map[string]any{
		"title": "自动编号", "state": "failed", "ttl": 0,
	})
	generated := decodeActivity[liveActivity](t, recorder)
	if !strings.HasPrefix(generated.ID, "a-") || generated.State != "error" || generated.Progress != -1 {
		t.Fatalf("generated item = %+v", generated)
	}
	if item, _ := server.center.get(generated.ID); !item.Expires.IsZero() {
		t.Fatalf("ttl 0 should keep the finished activity, expires = %v", item.Expires)
	}

	recorder = serveActivity(t, server, http.MethodPost, "/activity", "secret", map[string]any{
		"id": "finished", "title": "完成", "state": "success",
	})
	finished := decodeActivity[liveActivity](t, recorder)
	if finished.State != "done" {
		t.Fatalf("success state = %q", finished.State)
	}
	if item, _ := server.center.get("finished"); item.Expires.IsZero() || time.Until(item.Expires) > 6*time.Second {
		t.Fatalf("done activity should expire soon, expires = %v", item.Expires)
	}

	recorder = serveActivity(t, server, http.MethodGet, "/activity", "secret", nil)
	items := decodeActivity[[]liveActivity](t, recorder)
	if len(items) != 3 || items[0].ID != "build" || items[1].ID != generated.ID || items[2].ID != "finished" {
		t.Fatalf("list = %+v", items)
	}

	recorder = serveActivity(t, server, http.MethodGet, "/activity/build", "secret", nil)
	if recorder.Code != http.StatusOK || decodeActivity[liveActivity](t, recorder).Title != "构建中" {
		t.Fatalf("get item = %d %s", recorder.Code, recorder.Body.String())
	}
	recorder = serveActivity(t, server, http.MethodGet, "/activity/missing", "secret", nil)
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("missing item status = %d", recorder.Code)
	}
	recorder = serveActivity(t, server, http.MethodGet, "/activity/build/extra", "secret", nil)
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("nested path status = %d", recorder.Code)
	}

	recorder = serveActivity(t, server, http.MethodDelete, "/activity/build", "secret", nil)
	if recorder.Code != http.StatusOK {
		t.Fatalf("delete item = %d", recorder.Code)
	}
	if _, ok := server.center.get("build"); ok {
		t.Fatal("deleted item is still present")
	}

	serveActivity(t, server, http.MethodPost, "/activity", "secret", map[string]any{"id": "extra", "title": "Extra"})
	serveActivity(t, server, http.MethodDelete, "/activity?id="+generated.ID, "secret", nil)
	if _, ok := server.center.get(generated.ID); ok {
		t.Fatal("query id delete did not remove item")
	}
	recorder = serveActivity(t, server, http.MethodPost, "/activity/clear", "secret", nil)
	if recorder.Code != http.StatusOK || len(server.center.list()) != 0 {
		t.Fatalf("clear = %d, items = %+v", recorder.Code, server.center.list())
	}

	serveActivity(t, server, http.MethodPost, "/activity", "secret", map[string]any{"id": "again", "title": "Again"})
	recorder = serveActivity(t, server, http.MethodDelete, "/activity/clear", "secret", nil)
	if recorder.Code != http.StatusOK || len(server.center.list()) != 0 {
		t.Fatalf("delete clear = %d, items = %+v", recorder.Code, server.center.list())
	}
}

func TestActivityServerRejectsInvalidRequests(t *testing.T) {
	server := newTestActivityServer(t)
	for _, test := range []struct {
		name   string
		method string
		target string
		body   any
		want   int
	}{
		{name: "invalid json", method: http.MethodPost, target: "/activity", body: "{", want: http.StatusBadRequest},
		{name: "missing title", method: http.MethodPost, target: "/activity", body: map[string]any{"detail": "x"}, want: http.StatusBadRequest},
		{name: "invalid state", method: http.MethodPost, target: "/activity", body: map[string]any{"id": "x", "title": "X", "state": "paused"}, want: http.StatusBadRequest},
		{name: "collection method", method: http.MethodPatch, target: "/activity", want: http.StatusMethodNotAllowed},
		{name: "clear method", method: http.MethodGet, target: "/activity/clear", want: http.StatusMethodNotAllowed},
		{name: "item method", method: http.MethodPost, target: "/activity/x", body: map[string]any{"title": "X"}, want: http.StatusMethodNotAllowed},
	} {
		t.Run(test.name, func(t *testing.T) {
			recorder := serveActivity(t, server, test.method, test.target, "secret", test.body)
			if recorder.Code != test.want {
				t.Fatalf("status = %d, want %d: %s", recorder.Code, test.want, recorder.Body.String())
			}
		})
	}
	if len(server.center.list()) != 0 {
		t.Fatalf("invalid requests should not store activities: %+v", server.center.list())
	}
}

func TestActivityServerCloseRemovesDiscovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "activity.json")
	write := func(token string) {
		data, err := json.Marshal(activityDiscovery{Port: 1234, Token: token, URL: "http://127.0.0.1:1234", PID: os.Getpid()})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("other")
	server := &activityServer{token: "secret", discovery: path}
	server.close()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("discovery with another token should be kept: %v", err)
	}
	write("secret")
	server = &activityServer{token: "secret", discovery: path}
	server.close()
	server.close()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("discovery should be removed: %v", err)
	}
	var nilServer *activityServer
	nilServer.close()
}

func TestActivityDiscoveryPathAndHelpers(t *testing.T) {
	settings, err := settingsPath()
	if err != nil {
		t.Fatal(err)
	}
	discovery, err := activityDiscoveryPath()
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(discovery) != filepath.Dir(settings) || filepath.Base(discovery) != "activity.json" {
		t.Fatalf("discovery path = %q, settings path = %q", discovery, settings)
	}
	if got := []string{itoa(0), itoa(7), itoa(1234)}; !slices.Equal(got, []string{"0", "7", "1234"}) {
		t.Fatalf("itoa = %v", got)
	}
	if formatActivityTime(65*time.Second) != "01:05" || formatActivityTime(-time.Second) != "00:00" {
		t.Fatalf("formatActivityTime = %q, %q", formatActivityTime(65*time.Second), formatActivityTime(-time.Second))
	}
}
