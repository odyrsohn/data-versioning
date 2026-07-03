// Package storage provides the tier purge steps executed by the wipeout saga.
//
// Each tier implements saga.Step. All purges are idempotent by design:
// deleting an already-deleted prefix is a no-op, so a step may safely be
// re-run after a crash that hit between execution and checkpoint.
package storage

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

	"github.com/odyrsohn/mlops/data-versioning/orchestrator/saga"
)

// PrefixTier purges every object under tenants/<tenant_id>/ in one storage
// tier. The Deleter abstracts the actual backend (S3 hot bucket, Glacier
// restore-and-purge, metadata index, ...).
type PrefixTier struct {
	TierName string
	Deleter  Deleter
}

// Deleter removes all objects below a prefix and reports how many went.
type Deleter interface {
	DeletePrefix(ctx context.Context, prefix string) (int, error)
}

func (t *PrefixTier) Name() string { return t.TierName }

func (t *PrefixTier) Purge(ctx context.Context, tenantID string) error {
	prefix := fmt.Sprintf("tenants/%s/", tenantID)
	n, err := t.Deleter.DeletePrefix(ctx, prefix)
	if err != nil {
		return fmt.Errorf("tier %s: %w", t.TierName, err)
	}

	// Uses the package-level default logger (main.go calls slog.SetDefault
	// with a JSON handler + base service/env attrs) rather than an injected
	// logger, so this event — the per-tenant erasure evidence line — was
	// previously invisible to JSON log filters when nothing had called
	// SetDefault (Go's zero-value default logger is plain text). See
	// .plan/standardized-logging.md item 1.
	attrs := []any{"tenant_id", tenantID, "step", t.TierName, "objects", n}
	if sagaID, ok := saga.SagaIDFromContext(ctx); ok {
		attrs = append(attrs, "saga_id", sagaID)
	}
	slog.Info("tier_purged", attrs...)
	return nil
}

// DirDeleter purges a filesystem prefix — the local/dev stand-in for a cloud
// object store tier (mount one directory per tier in docker-compose).
type DirDeleter struct {
	Root string
}

func (d *DirDeleter) DeletePrefix(_ context.Context, prefix string) (int, error) {
	target := filepath.Join(d.Root, filepath.FromSlash(prefix))
	// Refuse to escape the tier root (defense against crafted tenant IDs).
	if rel, err := filepath.Rel(d.Root, target); err != nil || !filepath.IsLocal(rel) {
		return 0, fmt.Errorf("prefix escapes tier root: %q", prefix)
	}

	n := 0
	err := filepath.Walk(target, func(_ string, info os.FileInfo, err error) error {
		if err != nil {
			return nil // already gone
		}
		if !info.IsDir() {
			n++
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	if err := os.RemoveAll(target); err != nil {
		return 0, err
	}
	return n, nil
}

// MemDeleter is an in-memory tier for tests, with injectable transient
// failures to exercise the saga's checkpoint/resume path.
type MemDeleter struct {
	mu       sync.Mutex
	Objects  map[string]struct{}
	FailNext int // next N calls return a transient error
	Calls    int
}

func NewMemDeleter(keys ...string) *MemDeleter {
	m := &MemDeleter{Objects: make(map[string]struct{})}
	for _, k := range keys {
		m.Objects[k] = struct{}{}
	}
	return m
}

func (m *MemDeleter) DeletePrefix(_ context.Context, prefix string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.Calls++
	if m.FailNext > 0 {
		m.FailNext--
		return 0, fmt.Errorf("transient storage timeout")
	}
	n := 0
	for k := range m.Objects {
		if len(k) >= len(prefix) && k[:len(prefix)] == prefix {
			delete(m.Objects, k)
			n++
		}
	}
	return n, nil
}
