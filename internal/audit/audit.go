// Package audit defines the append-only, application-level audit log.
package audit

import (
	"context"
	"encoding/json"
	"time"
)

// Actor used for changes made by the platform itself.
const System = "system"

type Event struct {
	ID         string          `json:"id"`
	Actor      string          `json:"actor"`
	Action     string          `json:"action"`
	EntityType string          `json:"entityType"`
	EntityID   string          `json:"entityId"`
	Details    json.RawMessage `json:"details"`
	CreatedAt  time.Time       `json:"createdAt"`
}

// Query filters audit events; empty fields match everything.
type Query struct {
	EntityType string
	EntityID   string
	Limit      int
}

type Recorder interface {
	RecordAudit(ctx context.Context, e Event) error
}

// Details marshals v for Event.Details, falling back to an empty object.
func Details(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return b
}
