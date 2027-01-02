package controller

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/jobs"
	"github.com/philipota/minicloud/internal/resources"
	"github.com/philipota/minicloud/internal/store"
)

const workloadReleaseJobName = "workload-release-sync"

// WorkloadReleaseHandler scans tenant resources carrying a spec.release policy
// and runs the standard check-release action. The provider performs release
// resolution, attestation verification and rollout/rollback.
type WorkloadReleaseHandler struct {
	Store     *store.Store
	Resources *resources.Service
}

var _ jobs.Handler = (*WorkloadReleaseHandler)(nil)

func NewWorkloadReleaseHandler(st *store.Store, res *resources.Service) *WorkloadReleaseHandler {
	return &WorkloadReleaseHandler{Store: st, Resources: res}
}

func (h *WorkloadReleaseHandler) Name() string                   { return workloadReleaseJobName }
func (h *WorkloadReleaseHandler) DefaultInterval() time.Duration { return 2 * time.Minute }
func (h *WorkloadReleaseHandler) DefaultBatchSize() int          { return 100 }

func (h *WorkloadReleaseHandler) Scopes(ctx context.Context) ([]jobs.Scope, error) {
	if h == nil || h.Store == nil {
		return nil, errors.New("workload release: store required")
	}
	tenants, err := h.Store.ListTenants(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]jobs.Scope, 0, len(tenants))
	for _, t := range tenants {
		out = append(out, jobs.Scope{Key: "tenant:" + t.UID, TenantUID: t.UID})
	}
	return out, nil
}

func specHasRelease(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) != nil {
		return false
	}
	val, ok := obj["release"]
	return ok && len(strings.TrimSpace(string(val))) > 0 && strings.TrimSpace(string(val)) != "null"
}

func (h *WorkloadReleaseHandler) Run(ctx context.Context, scope jobs.Scope, _ string) (jobs.Result, error) {
	result := jobs.Result{}
	if h == nil || h.Store == nil || h.Resources == nil {
		return result, errors.New("workload release: store and resources required")
	}
	tenantUID := strings.TrimSpace(scope.TenantUID)
	if tenantUID == "" {
		return result, errors.New("workload release: tenant scope required")
	}
	list, err := h.Store.ListResources(ctx, tenantUID, "", "")
	if err != nil {
		return result, err
	}
	sort.Slice(list, func(i, j int) bool { return list[i].UID < list[j].UID })
	var failures []string
	for _, r := range list {
		if !specHasRelease(r.Spec) {
			continue
		}
		result.Processed++
		idempotency := "release-sync:" + r.UID + ":" + time.Now().UTC().Format("200601021504")
		op, err := h.Resources.ActionWithParams(ctx, "system", r, "check-release", nil, idempotency)
		if err != nil {
			result.Failed++
			failures = append(failures, jobs.SanitizeError(err))
			continue
		}
		if op.Status == domain.OpFailed {
			result.Failed++
			failures = append(failures, jobs.SanitizeError(errors.New(op.Error)))
			continue
		}
		result.Succeeded++
	}
	if len(failures) > 0 {
		return result, errors.New(strings.Join(failures, "; "))
	}
	return result, nil
}
