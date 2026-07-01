// Command orchestrator runs the GDPR Right-to-Erasure wipeout engine.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/odyrsohn/mlops/data-versioning/orchestrator/api"
	"github.com/odyrsohn/mlops/data-versioning/orchestrator/saga"
	"github.com/odyrsohn/mlops/data-versioning/orchestrator/storage"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	token := os.Getenv("API_TOKEN")
	if token == "" {
		logger.Error("API_TOKEN is required")
		os.Exit(1)
	}

	checkpointDir := envOr("CHECKPOINT_DIR", "/var/lib/wipeout/checkpoints")
	store, err := saga.NewFileStore(checkpointDir)
	if err != nil {
		logger.Error("checkpoint store init failed", "err", err)
		os.Exit(1)
	}

	// Tier roots default to local volumes; in AWS each DirDeleter is replaced
	// by an S3 prefix deleter pointed at the bucket from Terraform outputs.
	tierRoot := envOr("TIER_ROOT", "/var/lib/wipeout/tiers")
	orch := saga.NewOrchestrator(store,
		&storage.PrefixTier{TierName: "hot", Deleter: &storage.DirDeleter{Root: tierRoot + "/hot"}},
		&storage.PrefixTier{TierName: "cold", Deleter: &storage.DirDeleter{Root: tierRoot + "/cold"}},
		&storage.PrefixTier{TierName: "archive", Deleter: &storage.DirDeleter{Root: tierRoot + "/archive"}},
		&storage.PrefixTier{TierName: "metadata", Deleter: &storage.DirDeleter{Root: tierRoot + "/metadata"}},
	)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Crash recovery: drive every incomplete saga forward on boot, then
	// retry stragglers periodically (transient cloud timeouts heal here).
	completed, failed := orch.Resume(ctx)
	logger.Info("startup resume", "completed", completed, "still_failing", failed)
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if c, f := orch.Resume(ctx); c+f > 0 {
					logger.Info("retry sweep", "completed", c, "still_failing", f)
				}
			}
		}
	}()

	srv := &http.Server{
		Addr:              envOr("LISTEN_ADDR", ":8090"),
		Handler:           api.New(orch, store, token, logger).Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		logger.Info("wipeout engine listening", "addr", srv.Addr, "checkpoints", checkpointDir)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server failed", "err", err)
			os.Exit(1)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer shutdownCancel()
	_ = srv.Shutdown(shutdownCtx)
	logger.Info("shutdown complete")
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
