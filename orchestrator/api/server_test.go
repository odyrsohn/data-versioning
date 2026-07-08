package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/odyrsohn/mlops/data-versioning/orchestrator/saga"
	"github.com/odyrsohn/mlops/data-versioning/orchestrator/storage"
)

const testToken = "test-token"

// logStore is shared by a captureHandler and every handler derived from it
// via .With(...), so records appended through any derived logger are still
// visible from the original handle the test holds onto.
type logStore struct {
	mu      sync.Mutex
	records []map[string]any
}

// captureHandler records every slog.Record's message and attrs (including
// base attrs attached via .With(...)) so tests can assert on the canonical
// envelope without parsing JSON off stdout.
type captureHandler struct {
	store *logStore
	base  map[string]any
}

func newCaptureHandler() *captureHandler {
	return &captureHandler{store: &logStore{}}
}

func (h *captureHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h *captureHandler) Handle(_ context.Context, r slog.Record) error {
	attrs := map[string]any{"msg": r.Message}
	for k, v := range h.base {
		attrs[k] = v
	}
	r.Attrs(func(a slog.Attr) bool {
		attrs[a.Key] = a.Value.Any()
		return true
	})
	h.store.mu.Lock()
	h.store.records = append(h.store.records, attrs)
	h.store.mu.Unlock()
	return nil
}

func (h *captureHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	base := make(map[string]any, len(h.base)+len(attrs))
	for k, v := range h.base {
		base[k] = v
	}
	for _, a := range attrs {
		base[a.Key] = a.Value.Any()
	}
	return &captureHandler{store: h.store, base: base}
}

func (h *captureHandler) WithGroup(string) slog.Handler { return h }

func (h *captureHandler) find(msg string) map[string]any {
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	for _, r := range h.store.records {
		if r["msg"] == msg {
			return r
		}
	}
	return nil
}

func (h *captureHandler) findAll(msg string) []map[string]any {
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	var out []map[string]any
	for _, r := range h.store.records {
		if r["msg"] == msg {
			out = append(out, r)
		}
	}
	return out
}

func newTestServer(t *testing.T) (http.Handler, *storage.MemDeleter, *captureHandler) {
	t.Helper()
	store, err := saga.NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	hot := storage.NewMemDeleter("tenants/acme/a.json")
	orch := saga.NewOrchestrator(store, &storage.PrefixTier{TierName: "hot", Deleter: hot})
	cap := newCaptureHandler()
	logger := slog.New(cap).With("service", "wipeout-orchestrator", "env", "test")
	return New(orch, store, testToken, logger).Handler(), hot, cap
}

func request(h http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func TestAuthRequired(t *testing.T) {
	h, _, cap := newTestServer(t)
	if w := request(h, "POST", "/v1/forget", "", `{}`); w.Code != http.StatusUnauthorized {
		t.Fatalf("missing token: want 401, got %d", w.Code)
	}
	if w := request(h, "POST", "/v1/forget", "wrong", `{}`); w.Code != http.StatusForbidden {
		t.Fatalf("bad token: want 403, got %d", w.Code)
	}

	rejections := cap.findAll("auth_rejected")
	if len(rejections) != 2 {
		t.Fatalf("want 2 auth_rejected events, got %d", len(rejections))
	}
	if rejections[0]["reason"] != "missing_token" || rejections[1]["reason"] != "invalid_token" {
		t.Fatalf("unexpected reasons: %+v", rejections)
	}
	if rejections[0]["service"] != "wipeout-orchestrator" || rejections[0]["env"] != "test" {
		t.Fatalf("auth_rejected missing base envelope attrs: %+v", rejections[0])
	}
}

func TestCertificationRequired(t *testing.T) {
	h, _, _ := newTestServer(t)
	body := `{"request_id":"r1","tenant_id":"acme","certified":false}`
	if w := request(h, "POST", "/v1/forget", testToken, body); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("want 422, got %d", w.Code)
	}
}

func TestForgetAcceptedAndPurges(t *testing.T) {
	h, hot, cap := newTestServer(t)
	body := `{"request_id":"r1","tenant_id":"acme","certified":true,"requested_by":"dpo@corp"}`

	w := request(h, "POST", "/v1/forget", testToken, body)
	if w.Code != http.StatusAccepted {
		t.Fatalf("want 202, got %d: %s", w.Code, w.Body)
	}

	// Purge runs async; poll the status endpoint until completed.
	deadline := time.After(2 * time.Second)
	for {
		sw := request(h, "GET", "/v1/forget/r1", testToken, "")
		var got saga.Saga
		_ = json.Unmarshal(sw.Body.Bytes(), &got)
		if got.Status == saga.StatusCompleted {
			break
		}
		select {
		case <-deadline:
			t.Fatalf("saga never completed: %s", sw.Body)
		case <-time.After(10 * time.Millisecond):
		}
	}
	if len(hot.Objects) != 0 {
		t.Fatal("tenant data still present after completed wipeout")
	}

	accepted := cap.find("wipeout_accepted")
	if accepted == nil || accepted["saga_id"] != "r1" || accepted["tenant_id"] != "acme" {
		t.Fatalf("expected wipeout_accepted with saga_id/tenant_id, got %+v", accepted)
	}

	// saga_completed is emitted by the async goroutine after Execute
	// returns — the status poll above already waited for that.
	completed := cap.find("saga_completed")
	if completed == nil || completed["saga_id"] != "r1" || completed["tenant_id"] != "acme" {
		t.Fatalf("expected saga_completed with saga_id/tenant_id, got %+v", completed)
	}
}

func TestSagaHaltedCarriesFailureMode(t *testing.T) {
	store, err := saga.NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cold := storage.NewMemDeleter("tenants/acme/b.json")
	cold.FailNext = 99 // always fails within this test's timeout
	orch := saga.NewOrchestrator(store, &storage.PrefixTier{TierName: "cold", Deleter: cold})
	cap := newCaptureHandler()
	logger := slog.New(cap).With("service", "wipeout-orchestrator", "env", "test")
	h := New(orch, store, testToken, logger).Handler()

	body := `{"request_id":"r2","tenant_id":"acme","certified":true}`
	if w := request(h, "POST", "/v1/forget", testToken, body); w.Code != http.StatusAccepted {
		t.Fatalf("want 202, got %d: %s", w.Code, w.Body)
	}

	deadline := time.After(2 * time.Second)
	for cap.find("saga_halted") == nil {
		select {
		case <-deadline:
			t.Fatal("saga_halted event never observed")
		case <-time.After(10 * time.Millisecond):
		}
	}

	halted := cap.find("saga_halted")
	if halted["failure_mode"] != "step:cold" {
		t.Fatalf("want failure_mode=step:cold, got %+v", halted)
	}
	if halted["saga_id"] != "r2" || halted["tenant_id"] != "acme" {
		t.Fatalf("saga_halted missing correlation ids: %+v", halted)
	}
}

func TestStatusUnknownSaga(t *testing.T) {
	h, _, _ := newTestServer(t)
	if w := request(h, "GET", "/v1/forget/nope", testToken, ""); w.Code != http.StatusNotFound {
		t.Fatalf("want 404, got %d", w.Code)
	}
}
