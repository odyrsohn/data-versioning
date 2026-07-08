package storage_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"testing"

	"github.com/odyrsohn/mlops/data-versioning/orchestrator/saga"
	"github.com/odyrsohn/mlops/data-versioning/orchestrator/storage"
)

// Regression test for the default-logger bug: storage/tiers.go used to call
// slog.Info directly, which — unless something had called slog.SetDefault
// (only main.go does, and only at process start) — routed through Go's
// zero-value default handler (plain text), making the tier_purged event
// invisible to any JSON log filter or Logs Insights query. This test proves
// tier_purged is valid JSON and carries the expected slice/correlation
// fields once the default logger is configured, exactly as main.go does.
func TestTierPurgedIsStructuredJSON(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)).With("service", "wipeout-orchestrator", "env", "test"))
	t.Cleanup(func() { slog.SetDefault(prev) })

	hot := storage.NewMemDeleter("tenants/acme/a.json", "tenants/other/keep.json")
	store, err := saga.NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	orch := saga.NewOrchestrator(store, &storage.PrefixTier{TierName: "hot", Deleter: hot})

	s, err := orch.Start("req-log-1", "acme")
	if err != nil {
		t.Fatal(err)
	}
	if err := orch.Execute(context.Background(), s); err != nil {
		t.Fatal(err)
	}

	var found map[string]any
	for _, line := range bytes.Split(bytes.TrimSpace(buf.Bytes()), []byte("\n")) {
		if len(line) == 0 {
			continue
		}
		var rec map[string]any
		if err := json.Unmarshal(line, &rec); err != nil {
			t.Fatalf("log line is not valid JSON: %s (%v)", line, err)
		}
		if rec["msg"] == "tier_purged" {
			found = rec
		}
	}

	if found == nil {
		t.Fatal("expected a tier_purged event in the captured log output")
	}
	if found["service"] != "wipeout-orchestrator" || found["env"] != "test" {
		t.Errorf("tier_purged missing base envelope attrs: %+v", found)
	}
	if found["tenant_id"] != "acme" {
		t.Errorf("tier_purged tenant_id: got %v", found["tenant_id"])
	}
	if found["step"] != "hot" {
		t.Errorf("tier_purged step: got %v", found["step"])
	}
	if found["saga_id"] != "req-log-1" {
		t.Errorf("tier_purged saga_id: got %v", found["saga_id"])
	}
}
