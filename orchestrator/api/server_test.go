package api

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/odyrsohn/mlops/data-versioning/orchestrator/saga"
	"github.com/odyrsohn/mlops/data-versioning/orchestrator/storage"
)

const testToken = "test-token"

func newTestServer(t *testing.T) (http.Handler, *storage.MemDeleter) {
	t.Helper()
	store, err := saga.NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	hot := storage.NewMemDeleter("tenants/acme/a.json")
	orch := saga.NewOrchestrator(store, &storage.PrefixTier{TierName: "hot", Deleter: hot})
	return New(orch, store, testToken, slog.Default()).Handler(), hot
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
	h, _ := newTestServer(t)
	if w := request(h, "POST", "/v1/forget", "", `{}`); w.Code != http.StatusUnauthorized {
		t.Fatalf("missing token: want 401, got %d", w.Code)
	}
	if w := request(h, "POST", "/v1/forget", "wrong", `{}`); w.Code != http.StatusForbidden {
		t.Fatalf("bad token: want 403, got %d", w.Code)
	}
}

func TestCertificationRequired(t *testing.T) {
	h, _ := newTestServer(t)
	body := `{"request_id":"r1","tenant_id":"acme","certified":false}`
	if w := request(h, "POST", "/v1/forget", testToken, body); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("want 422, got %d", w.Code)
	}
}

func TestForgetAcceptedAndPurges(t *testing.T) {
	h, hot := newTestServer(t)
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
}

func TestStatusUnknownSaga(t *testing.T) {
	h, _ := newTestServer(t)
	if w := request(h, "GET", "/v1/forget/nope", testToken, ""); w.Code != http.StatusNotFound {
		t.Fatalf("want 404, got %d", w.Code)
	}
}
