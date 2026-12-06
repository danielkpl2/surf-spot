package provisioning

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/danielkpl2/surf-spot/internal/apperr"
	"github.com/danielkpl2/surf-spot/internal/obs"
)

type EventType string

const (
	// EventIdentityChanged: an identity was created or updated; reconcile it
	// (and the identities it owns).
	EventIdentityChanged EventType = "identity.changed"
	// EventCatalogChanged: policies, roles or SoD rules changed; reconcile
	// every identity.
	EventCatalogChanged EventType = "catalog.changed"
)

// Event is an outbox entry written in the same transaction as the change.
type Event struct {
	Seq           int64      `json:"seq"`
	Type          EventType  `json:"type"`
	IdentityID    string     `json:"identityId,omitempty"`
	Status        string     `json:"status"` // pending, processing, done, dead
	Attempts      int        `json:"attempts"`
	NextAttemptAt time.Time  `json:"nextAttemptAt"`
	LastError     string     `json:"lastError,omitempty"`
	CreatedAt     time.Time  `json:"createdAt"`
	ProcessedAt   *time.Time `json:"processedAt,omitempty"`
}

type EventStore interface {
	ClaimDueEvents(ctx context.Context, now time.Time, limit int) ([]Event, error)
	CompleteEvent(ctx context.Context, seq int64) error
	FailEvent(ctx context.Context, seq int64, cause string, next time.Time, dead bool) error
	ReleaseProcessing(ctx context.Context) error
}

// WorkerActor is recorded in the audit log for worker-driven provisioning.
const WorkerActor = "system:worker"

// Worker consumes outbox events and reconciles the affected identities,
// retrying failures with exponential backoff until MaxAttempts, after which
// the event is dead-lettered. The outbox poller is the only part that would
// change if events moved to Kafka: a consumer would call Handle per message.
type Worker struct {
	Service     *Service
	Events      EventStore
	Log         *slog.Logger
	Interval    time.Duration // poll interval
	BaseBackoff time.Duration // first retry delay; doubles per attempt
	MaxBackoff  time.Duration
	MaxAttempts int
	BatchSize   int
}

func NewWorker(svc *Service, events EventStore, log *slog.Logger) *Worker {
	return &Worker{
		Service: svc, Events: events, Log: log,
		Interval: time.Second, BaseBackoff: 2 * time.Second, MaxBackoff: time.Minute, MaxAttempts: 6, BatchSize: 50,
	}
}

// Run polls until ctx is cancelled.
func (w *Worker) Run(ctx context.Context) error {
	if err := w.Events.ReleaseProcessing(ctx); err != nil {
		return err
	}
	w.Log.Info("provisioning worker started", "interval", w.Interval)
	ticker := time.NewTicker(w.Interval)
	defer ticker.Stop()
	for {
		if _, err := w.ProcessDue(ctx); err != nil && ctx.Err() == nil {
			w.Log.Error("worker pass failed", "err", err)
		}
		select {
		case <-ctx.Done():
			w.Log.Info("provisioning worker stopped")
			return nil
		case <-ticker.C:
		}
	}
}

// ProcessDue handles one batch of due events and returns how many it claimed.
// Events in a batch with the same target are handled once (coalesced):
// reconciliation reads current state, so one run covers all of them.
func (w *Worker) ProcessDue(ctx context.Context) (int, error) {
	events, err := w.Events.ClaimDueEvents(ctx, time.Now(), w.BatchSize)
	if err != nil || len(events) == 0 {
		return 0, err
	}
	results := map[string]error{}
	for _, e := range events {
		key := string(e.Type) + "/" + e.IdentityID
		handleErr, seen := results[key]
		if !seen {
			handleErr = w.Handle(ctx, e)
			results[key] = handleErr
		}
		if err := w.finish(ctx, e, handleErr); err != nil {
			return len(events), err
		}
	}
	return len(events), nil
}

// Handle reconciles what one event refers to. Target failures (recorded as
// failed operations) are reported as an error so the event is retried.
func (w *Worker) Handle(ctx context.Context, e Event) error {
	// Correlate SCIM calls and logs made for this event.
	ctx = obs.WithRequestID(ctx, fmt.Sprintf("evt-%d-%d", e.Seq, e.Attempts+1))
	switch e.Type {
	case EventIdentityChanged:
		res, err := w.Service.Provision(ctx, WorkerActor, e.IdentityID)
		if errors.Is(err, apperr.ErrNotFound) {
			return nil // identity no longer exists: nothing to do
		}
		if err != nil {
			return err
		}
		return failedOps(res.Operations)
	case EventCatalogChanged:
		res, err := w.Service.ProvisionAll(ctx, WorkerActor)
		if err != nil {
			return err
		}
		if res.Failed > 0 {
			return fmt.Errorf("%d provisioning operation(s) failed", res.Failed)
		}
		return nil
	default:
		return fmt.Errorf("unknown event type %q", e.Type)
	}
}

func failedOps(ops []Operation) error {
	n := 0
	for _, op := range ops {
		if op.Status == StatusFailed {
			n++
		}
	}
	if n > 0 {
		return fmt.Errorf("%d provisioning operation(s) failed", n)
	}
	return nil
}

func (w *Worker) finish(ctx context.Context, e Event, handleErr error) error {
	if handleErr == nil {
		return w.Events.CompleteEvent(ctx, e.Seq)
	}
	attempt := e.Attempts + 1
	dead := attempt >= w.MaxAttempts
	next := time.Now().Add(w.backoff(attempt))
	w.Log.Warn("event failed", "seq", e.Seq, "type", e.Type, "identityId", e.IdentityID, "attempt", attempt, "dead", dead, "err", handleErr)
	return w.Events.FailEvent(ctx, e.Seq, handleErr.Error(), next, dead)
}

// backoff is BaseBackoff * 2^(attempt-1), capped at MaxBackoff.
func (w *Worker) backoff(attempt int) time.Duration {
	d := w.BaseBackoff
	for i := 1; i < attempt && d < w.MaxBackoff; i++ {
		d *= 2
	}
	return min(d, w.MaxBackoff)
}
