package workload

import (
	"context"
	"errors"
	"fmt"
)

// Stepper is the minimal runtime surface needed by the generic rollout helper.
// Providers adapt their existing Apply/probe implementation to this interface.
type Stepper interface {
	ApplyImage(ctx context.Context, image string) error
	HealthCheck(ctx context.Context) error
}

type Result struct {
	AppliedImage    string
	PreviousHealthy string
	FailedDigest    string
	RolledBack      bool
}

// Rollout applies target and verifies its healthcheck, restoring healthy on
// failure. The same helper is shared by manual pinned deployments and released
// updates. A pull/apply failure never triggers a rollback because the running
// workload was not replaced successfully.
func Rollout(ctx context.Context, target, healthy string, step Stepper) (Result, error) {
	if step == nil {
		return Result{}, errors.New("rollout: stepper requis")
	}
	if target == "" {
		return Result{}, errors.New("rollout: image cible requise")
	}
	res := Result{PreviousHealthy: healthy}
	if err := step.ApplyImage(ctx, target); err != nil {
		res.FailedDigest = target
		return res, fmt.Errorf("rollout apply %s: %w", target, err)
	}
	if err := step.HealthCheck(ctx); err != nil {
		res.FailedDigest = target
		if healthy == "" || healthy == target {
			return res, fmt.Errorf("rollout healthcheck %s: %w", target, err)
		}
		if restoreErr := step.ApplyImage(ctx, healthy); restoreErr != nil {
			return res, fmt.Errorf("rollout healthcheck %s: %w; rollback %s: %v", target, err, healthy, restoreErr)
		}
		if checkErr := step.HealthCheck(ctx); checkErr != nil {
			return res, fmt.Errorf("rollout healthcheck %s: %w; rollback %s unhealthy: %v", target, err, healthy, checkErr)
		}
		res.AppliedImage = healthy
		res.RolledBack = true
		return res, fmt.Errorf("rollout healthcheck %s: %w; rolled back to %s", target, err, healthy)
	}
	res.AppliedImage = target
	return res, nil
}
