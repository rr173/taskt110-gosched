package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"taskt110-gosched/internal/clock"
	"taskt110-gosched/internal/metrics"
	"taskt110-gosched/internal/scheduler"
	"taskt110-gosched/internal/store"
)

func newTestServer(t *testing.T) (*httptest.Server, *store.Store) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "api.db")
	st, err := store.Open(p)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	sched := scheduler.New(st, clock.RealClock{}, scheduler.DefaultExecutor{}, metrics.New(), 0)
	srv := httptest.NewServer(NewMux(sched, st, metrics.New(), ""))
	t.Cleanup(srv.Close)
	return srv, st
}

func doJSON(t *testing.T, srv *httptest.Server, method, path string, body interface{}) (*http.Response, []byte) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req, err := http.NewRequest(method, srv.URL+path, &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out bytes.Buffer
	_, _ = out.ReadFrom(resp.Body)
	return resp, out.Bytes()
}

func TestCreateAndGetTask(t *testing.T) {
	srv, _ := newTestServer(t)
	resp, body := doJSON(t, srv, "POST", "/api/v1/tasks", map[string]interface{}{
		"name":      "daily-report",
		"kind":      "noop",
		"spec_type": "cron",
		"cron_expr": "0 0 * * *",
	})
	if resp.StatusCode != 201 {
		t.Fatalf("create status=%d body=%s", resp.StatusCode, body)
	}
	var created map[string]interface{}
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	id, _ := created["id"].(string)
	if id == "" {
		t.Fatal("no id returned")
	}

	resp, body = doJSON(t, srv, "GET", "/api/v1/tasks/"+id, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("get status=%d body=%s", resp.StatusCode, body)
	}
}

func TestInvalidCronRejected(t *testing.T) {
	srv, _ := newTestServer(t)
	resp, body := doJSON(t, srv, "POST", "/api/v1/tasks", map[string]interface{}{
		"name":      "bad",
		"kind":      "noop",
		"spec_type": "cron",
		"cron_expr": "99 0 * * *",
	})
	if resp.StatusCode != 400 {
		t.Fatalf("expected 400, got %d body=%s", resp.StatusCode, body)
	}
}

func TestTriggerAndRuns(t *testing.T) {
	srv, _ := newTestServer(t)
	resp, body := doJSON(t, srv, "POST", "/api/v1/tasks", map[string]interface{}{
		"name":      "echo-once",
		"kind":      "echo",
		"spec_type": "once",
		"payload":   "hello",
	})
	if resp.StatusCode != 201 {
		t.Fatalf("create: %d %s", resp.StatusCode, body)
	}
	var created map[string]interface{}
	_ = json.Unmarshal(body, &created)
	id := created["id"].(string)

	resp, _ = doJSON(t, srv, "POST", "/api/v1/tasks/"+id+"/trigger", nil)
	if resp.StatusCode != 200 {
		t.Fatalf("trigger status=%d", resp.StatusCode)
	}
	resp, body = doJSON(t, srv, "GET", "/api/v1/tasks/"+id+"/runs", nil)
	if resp.StatusCode != 200 {
		t.Fatalf("runs status=%d", resp.StatusCode)
	}
	var runs []map[string]interface{}
	if err := json.Unmarshal(body, &runs); err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 {
		t.Fatalf("expected 1 run, got %d", len(runs))
	}
	if runs[0]["status"] != "succeeded" {
		t.Fatalf("run status=%v", runs[0]["status"])
	}
}

func TestHealthAndStats(t *testing.T) {
	srv, _ := newTestServer(t)
	resp, _ := doJSON(t, srv, "GET", "/api/v1/health", nil)
	if resp.StatusCode != 200 {
		t.Fatalf("health=%d", resp.StatusCode)
	}
	resp, body := doJSON(t, srv, "GET", "/api/v1/stats", nil)
	if resp.StatusCode != 200 {
		t.Fatalf("stats=%d %s", resp.StatusCode, body)
	}
}

// TestBulkPauseByTagReliable reproduces the reported bug: after a successful
// bulk-pause by tag, re-reading the tasks must show them paused, and the
// tag-filtered active set must be empty. Before the fix the handler committed
// after rolling back (so the UPDATE was discarded) and the tag-match scheme
// disagreed with how tags were written (so even a committed UPDATE matched
// nothing), leaving tasks runnable despite a 200 response.
func TestBulkPauseByTagReliable(t *testing.T) {
	srv, _ := newTestServer(t)

	create := func(name string, tags []string) string {
		resp, body := doJSON(t, srv, "POST", "/api/v1/tasks", map[string]interface{}{
			"name":      name,
			"kind":      "noop",
			"spec_type": "cron",
			"cron_expr": "0 0 * * *",
			"tags":      tags,
		})
		if resp.StatusCode != 201 {
			t.Fatalf("create %s: %d %s", name, resp.StatusCode, body)
		}
		var got map[string]interface{}
		_ = json.Unmarshal(body, &got)
		return got["id"].(string)
	}
	idA := create("a", []string{"ops", "batch"})
	idB := create("b", []string{"ops"})
	idC := create("c", []string{"other"}) // different tag — must stay active

	resp, body := doJSON(t, srv, "POST", "/api/v1/tasks/bulk-pause", map[string]interface{}{
		"tag": "ops",
	})
	if resp.StatusCode != 200 {
		t.Fatalf("bulk-pause status=%d body=%s", resp.StatusCode, body)
	}
	var res struct {
		Tag    string `json:"tag"`
		Paused int    `json:"paused"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		t.Fatal(err)
	}
	if res.Tag != "ops" || res.Paused != 2 {
		t.Fatalf("bulk-pause response=%#v, want tag=ops paused=2", res)
	}

	// Re-read each task directly; all tagged "ops" must be paused and durable.
	for _, id := range []string{idA, idB} {
		resp, body = doJSON(t, srv, "GET", "/api/v1/tasks/"+id, nil)
		if resp.StatusCode != 200 {
			t.Fatalf("get %s: %d", id, resp.StatusCode)
		}
		var tk map[string]interface{}
		_ = json.Unmarshal(body, &tk)
		if tk["paused"] != true {
			t.Fatalf("task %s paused=%v, want true (not persisted)", id, tk["paused"])
		}
		// Tags must round-trip as elements, not a single "ops;batch" blob.
		tags, _ := tk["tags"].([]interface{})
		if id == idA && (len(tags) != 2 || tags[0] != "ops" || tags[1] != "batch") {
			t.Fatalf("task %s tags round-trip wrong: %#v", id, tk["tags"])
		}
	}
	resp, body = doJSON(t, srv, "GET", "/api/v1/tasks/"+idC, nil)
	var c map[string]interface{}
	_ = json.Unmarshal(body, &c)
	if c["paused"] == true {
		t.Fatalf("untagged task c should not be paused")
	}

	// The tag-filtered active set must be empty (consistency between the
	// bulk-pause write and the tag filter).
	resp, body = doJSON(t, srv, "GET", "/api/v1/tasks?tag=ops&status=active", nil)
	if resp.StatusCode != 200 {
		t.Fatalf("list active-by-tag status=%d", resp.StatusCode)
	}
	var active []map[string]interface{}
	_ = json.Unmarshal(body, &active)
	if len(active) != 0 {
		t.Fatalf("expected 0 active ops tasks, got %d: %s", len(active), body)
	}

	// And the paused-by-tag set must surface exactly the two paused tasks.
	resp, body = doJSON(t, srv, "GET", "/api/v1/tasks?tag=ops&paused=true", nil)
	if resp.StatusCode != 200 {
		t.Fatalf("list paused-by-tag status=%d", resp.StatusCode)
	}
	var paused []map[string]interface{}
	_ = json.Unmarshal(body, &paused)
	if len(paused) != 2 {
		t.Fatalf("expected 2 paused ops tasks, got %d: %s", len(paused), body)
	}
}
