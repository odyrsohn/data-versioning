// Package saga implements the distributed transactional state machine behind
// the GDPR wipeout engine.
//
// A deletion request becomes a Saga: an ordered list of purge steps across
// storage tiers. After every completed step the saga is checkpointed to a
// durable store, so a crash or transient cloud timeout mid-purge never loses
// progress — Resume picks up exactly after the last committed step, and
// completed steps are never re-executed against the tiers.
package saga

import (
	"context"
	"fmt"
	"time"
)

// StepStatus tracks one purge step inside a saga.
type StepStatus string

const (
	StepPending StepStatus = "pending"
	StepDone    StepStatus = "done"
)

// Status is the overall saga state.
type Status string

const (
	StatusRunning   Status = "running"
	StatusCompleted Status = "completed"
	// StatusFailed means a step exhausted its attempts for this run; the
	// saga stays in the checkpoint store and is retried by Resume.
	StatusFailed Status = "failed"
)

// Saga is the durable record of one right-to-erasure request.
type Saga struct {
	ID        string                `json:"id"` // == certified request_id (idempotency key)
	TenantID  string                `json:"tenant_id"`
	Steps     []string              `json:"steps"` // execution order
	StepState map[string]StepStatus `json:"step_state"`
	Status    Status                `json:"status"`
	Attempts  int                   `json:"attempts"`
	LastError string                `json:"last_error,omitempty"`
	CreatedAt time.Time             `json:"created_at"`
	UpdatedAt time.Time             `json:"updated_at"`
}

// Step executes one tier purge. Implementations MUST be idempotent: Resume
// may re-run a step whose completion checkpoint was not yet written.
type Step interface {
	Name() string
	Purge(ctx context.Context, tenantID string) error
}

// CheckpointStore persists saga state durably between steps.
type CheckpointStore interface {
	Save(s *Saga) error
	Load(id string) (*Saga, error)
	ListIncomplete() ([]*Saga, error)
}

// Orchestrator drives sagas over an ordered set of purge steps.
type Orchestrator struct {
	steps []Step
	store CheckpointStore
	now   func() time.Time
}

func NewOrchestrator(store CheckpointStore, steps ...Step) *Orchestrator {
	return &Orchestrator{steps: steps, store: store, now: time.Now}
}

// Start creates (or, for a repeated request_id, reloads) a saga and persists
// it before any destructive work begins.
func (o *Orchestrator) Start(requestID, tenantID string) (*Saga, error) {
	if existing, err := o.store.Load(requestID); err == nil && existing != nil {
		return existing, nil // idempotent re-submission
	}
	s := &Saga{
		ID:        requestID,
		TenantID:  tenantID,
		Status:    StatusRunning,
		StepState: make(map[string]StepStatus, len(o.steps)),
		CreatedAt: o.now().UTC(),
	}
	for _, st := range o.steps {
		s.Steps = append(s.Steps, st.Name())
		s.StepState[st.Name()] = StepPending
	}
	if err := o.checkpoint(s); err != nil {
		return nil, fmt.Errorf("persist new saga: %w", err)
	}
	return s, nil
}

// Execute runs the saga forward from its checkpoint. On step failure the
// saga is checkpointed as failed and the error returned; nothing is rolled
// back (purges are compensation-free: the only safe direction is forward).
func (o *Orchestrator) Execute(ctx context.Context, s *Saga) error {
	if s.Status == StatusCompleted {
		return nil
	}
	ctx = WithSagaID(ctx, s.ID)
	s.Status = StatusRunning
	s.Attempts++

	for _, st := range o.steps {
		if s.StepState[st.Name()] == StepDone {
			continue // already committed in a previous run
		}
		if err := st.Purge(ctx, s.TenantID); err != nil {
			s.Status = StatusFailed
			s.LastError = fmt.Sprintf("step %s: %v", st.Name(), err)
			if cerr := o.checkpoint(s); cerr != nil {
				return fmt.Errorf("step %s failed (%v) AND checkpoint failed: %w", st.Name(), err, cerr)
			}
			return fmt.Errorf("saga %s halted at step %s: %w", s.ID, st.Name(), err)
		}
		// Durable commit point: this step will never run again.
		s.StepState[st.Name()] = StepDone
		s.LastError = ""
		if err := o.checkpoint(s); err != nil {
			return fmt.Errorf("checkpoint after step %s: %w", st.Name(), err)
		}
	}

	s.Status = StatusCompleted
	return o.checkpoint(s)
}

// Resume reloads every incomplete saga from the checkpoint store and drives
// it forward. Called on service start and by the retry ticker.
func (o *Orchestrator) Resume(ctx context.Context) (completed, failed int) {
	sagas, err := o.store.ListIncomplete()
	if err != nil {
		return 0, 0
	}
	for _, s := range sagas {
		if err := o.Execute(ctx, s); err != nil {
			failed++
		} else {
			completed++
		}
	}
	return completed, failed
}

func (o *Orchestrator) checkpoint(s *Saga) error {
	s.UpdatedAt = o.now().UTC()
	return o.store.Save(s)
}

// FailingStep returns the first step (in execution order) that has not
// completed — the step Execute halted on when it last returned an error.
// Callers use this to build a failure_mode="step:<name>" log field without
// parsing error strings.
func (s *Saga) FailingStep() (string, bool) {
	for _, name := range s.Steps {
		if s.StepState[name] != StepDone {
			return name, true
		}
	}
	return "", false
}
