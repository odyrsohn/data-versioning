package saga_test

import (
	"context"
	"strings"
	"testing"

	"github.com/odyrsohn/mlops/data-versioning/orchestrator/saga"
	"github.com/odyrsohn/mlops/data-versioning/orchestrator/storage"
)

func tiers(hot, cold, archive, meta *storage.MemDeleter) []saga.Step {
	return []saga.Step{
		&storage.PrefixTier{TierName: "hot", Deleter: hot},
		&storage.PrefixTier{TierName: "cold", Deleter: cold},
		&storage.PrefixTier{TierName: "archive", Deleter: archive},
		&storage.PrefixTier{TierName: "metadata", Deleter: meta},
	}
}

func newOrchestrator(t *testing.T, steps []saga.Step) (*saga.Orchestrator, *saga.FileStore) {
	t.Helper()
	store, err := saga.NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return saga.NewOrchestrator(store, steps...), store
}

func TestHappyPathPurgesAllTiers(t *testing.T) {
	hot := storage.NewMemDeleter("tenants/acme/a.json", "tenants/other/keep.json")
	cold := storage.NewMemDeleter("tenants/acme/b.json")
	archive := storage.NewMemDeleter("tenants/acme/c.json")
	meta := storage.NewMemDeleter("tenants/acme/index")
	o, _ := newOrchestrator(t, tiers(hot, cold, archive, meta))

	s, err := o.Start("req-1", "acme")
	if err != nil {
		t.Fatal(err)
	}
	if err := o.Execute(context.Background(), s); err != nil {
		t.Fatal(err)
	}

	if s.Status != saga.StatusCompleted {
		t.Fatalf("want completed, got %s", s.Status)
	}
	if _, ok := hot.Objects["tenants/other/keep.json"]; !ok {
		t.Fatal("purge must not touch other tenants")
	}
	if len(cold.Objects)+len(archive.Objects)+len(meta.Objects) != 0 {
		t.Fatal("expected all acme objects purged from every tier")
	}
}

func TestTransientFailureCheckpointsAndResumes(t *testing.T) {
	hot := storage.NewMemDeleter("tenants/acme/a.json")
	cold := storage.NewMemDeleter("tenants/acme/b.json")
	archive := storage.NewMemDeleter("tenants/acme/c.json")
	meta := storage.NewMemDeleter()
	cold.FailNext = 1 // cloud timeout on the cold tier, first attempt only

	o, store := newOrchestrator(t, tiers(hot, cold, archive, meta))
	s, _ := o.Start("req-2", "acme")

	err := o.Execute(context.Background(), s)
	if err == nil || !strings.Contains(err.Error(), "halted at step cold") {
		t.Fatalf("expected halt at cold tier, got %v", err)
	}

	// The failure must be durably checkpointed with hot already done.
	loaded, err := store.Load("req-2")
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Status != saga.StatusFailed || loaded.StepState["hot"] != saga.StepDone {
		t.Fatalf("bad checkpoint: %+v", loaded)
	}
	hotCallsBeforeResume := hot.Calls

	// Simulate a fresh process: resume from the durable checkpoint.
	o2 := saga.NewOrchestrator(store, tiers(hot, cold, archive, meta)...)
	completed, failed := o2.Resume(context.Background())
	if completed != 1 || failed != 0 {
		t.Fatalf("resume: completed=%d failed=%d", completed, failed)
	}

	if hot.Calls != hotCallsBeforeResume {
		t.Fatal("resume must not re-execute the already-committed hot step")
	}
	final, _ := store.Load("req-2")
	if final.Status != saga.StatusCompleted || final.StepState["cold"] != saga.StepDone {
		t.Fatalf("saga not completed after resume: %+v", final)
	}
	if len(cold.Objects) != 0 {
		t.Fatal("cold tier still holds tenant data after resume")
	}
}

func TestStartIsIdempotentPerRequestID(t *testing.T) {
	hot := storage.NewMemDeleter()
	o, _ := newOrchestrator(t, tiers(hot, hot, hot, hot))

	a, _ := o.Start("req-3", "acme")
	_ = o.Execute(context.Background(), a)
	b, _ := o.Start("req-3", "acme")

	if b.Status != saga.StatusCompleted {
		t.Fatalf("re-submitted request must return the completed saga, got %s", b.Status)
	}
}

func TestListIncompleteSkipsCompleted(t *testing.T) {
	hot := storage.NewMemDeleter()
	o, store := newOrchestrator(t, tiers(hot, hot, hot, hot))

	done, _ := o.Start("done", "a")
	_ = o.Execute(context.Background(), done)
	_, _ = o.Start("pending", "b")

	incomplete, err := store.ListIncomplete()
	if err != nil {
		t.Fatal(err)
	}
	if len(incomplete) != 1 || incomplete[0].ID != "pending" {
		t.Fatalf("want [pending], got %+v", incomplete)
	}
}
