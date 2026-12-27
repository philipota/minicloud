package jobs

import (
	"context"
	"time"
)

// Scope identifies one isolated execution domain for a job. Every scope owns
// its own definition, cursor and retry state so a failure in one scope never
// blocks another.
type Scope struct {
	Key         string
	TenantUID   string
	InstanceUID string
}

// Result reports the work performed by one Handler.Run invocation. Cursor is
// the new opaque resume cursor; an empty cursor preserves the previous cursor.
type Result struct {
	Processed int
	Succeeded int
	Failed    int
	Skipped   int
	Cursor    string
}

// Handler is implemented by background jobs registered with the Scheduler.
// Handlers must be idempotent because execution is at-least-once.
type Handler interface {
	Name() string
	DefaultInterval() time.Duration
	DefaultBatchSize() int
	Scopes(ctx context.Context) ([]Scope, error)
	Run(ctx context.Context, scope Scope, cursor string) (Result, error)
}
