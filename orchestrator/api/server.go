// Package api exposes the authenticated Right-to-Erasure endpoint.
package api

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/odyrsohn/mlops/data-versioning/orchestrator/saga"
)

// ForgetRequest is the certified "Forget Me" payload. Certification happens
// upstream (legal/DSAR tooling); this service refuses uncertified requests.
type ForgetRequest struct {
	RequestID   string `json:"request_id"`
	TenantID    string `json:"tenant_id"`
	Certified   bool   `json:"certified"`
	RequestedBy string `json:"requested_by"`
}

type Server struct {
	orch      *saga.Orchestrator
	store     saga.CheckpointStore
	tokenHash [32]byte
	logger    *slog.Logger
}

func New(orch *saga.Orchestrator, store saga.CheckpointStore, apiToken string, logger *slog.Logger) *Server {
	return &Server{
		orch:      orch,
		store:     store,
		tokenHash: sha256.Sum256([]byte(apiToken)),
		logger:    logger,
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/forget", s.auth(s.handleForget))
	mux.HandleFunc("GET /v1/forget/{id}", s.auth(s.handleStatus))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	return mux
}

// auth enforces a bearer token, compared in constant time via SHA-256.
func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			// Security signal, no token material logged — reason + path only.
			s.logger.Warn("auth_rejected", "reason", "missing_token", "path", r.URL.Path)
			writeErr(w, http.StatusUnauthorized, "missing bearer token")
			return
		}
		got := sha256.Sum256([]byte(token))
		if subtle.ConstantTimeCompare(got[:], s.tokenHash[:]) != 1 {
			s.logger.Warn("auth_rejected", "reason", "invalid_token", "path", r.URL.Path)
			writeErr(w, http.StatusForbidden, "invalid token")
			return
		}
		next(w, r)
	}
}

func (s *Server) handleForget(w http.ResponseWriter, r *http.Request) {
	var req ForgetRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	switch {
	case req.RequestID == "" || req.TenantID == "":
		writeErr(w, http.StatusUnprocessableEntity, "request_id and tenant_id are required")
		return
	case !req.Certified:
		writeErr(w, http.StatusUnprocessableEntity, "request must be certified")
		return
	}

	sg, err := s.orch.Start(req.RequestID, req.TenantID)
	if err != nil {
		s.logger.Error("saga_start_failed", "request_id", req.RequestID, "tenant_id", req.TenantID, "failure_mode", "checkpoint_io", "err", err)
		writeErr(w, http.StatusInternalServerError, "could not persist deletion request")
		return
	}

	// Snapshot response fields before handing the saga to the worker
	// goroutine — Execute mutates it concurrently.
	sagaID, status := sg.ID, string(sg.Status)

	// Execute asynchronously on a detached context (the request context dies
	// with the handler): the durable checkpoint already guarantees the
	// request survives a crash, so the caller gets an immediate 202. sg is
	// not touched again by this handler, so reading it after Execute
	// returns (below) is race-free — Execute happens-before those reads in
	// this same goroutine.
	go func() {
		if err := s.orch.Execute(context.Background(), sg); err != nil {
			failureMode := "unknown"
			if step, ok := sg.FailingStep(); ok {
				failureMode = "step:" + step
			}
			s.logger.Error("saga_halted",
				"saga_id", sagaID, "tenant_id", req.TenantID,
				"failure_mode", failureMode, "attempts", sg.Attempts, "err", err)
			return
		}
		s.logger.Info("saga_completed", "saga_id", sagaID, "tenant_id", req.TenantID)
	}()

	s.logger.Info("wipeout_accepted", "saga_id", sagaID, "tenant_id", req.TenantID, "requested_by", req.RequestedBy)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]string{"saga_id": sagaID, "status": status})
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	sg, err := s.store.Load(r.PathValue("id"))
	if errors.Is(err, saga.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "unknown saga")
		return
	}
	if err != nil {
		s.logger.Error("checkpoint_read_failed", "request_id", r.PathValue("id"), "failure_mode", "checkpoint_io", "err", err)
		writeErr(w, http.StatusInternalServerError, "checkpoint store unavailable")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(sg)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
