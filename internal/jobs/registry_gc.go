package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

const (
	registryGCJobName  = "registry-gc"
	registryGCInterval = 6 * time.Hour
)

var digestRefRE = regexp.MustCompile(`sha256:[0-9a-f]{64}`)

// RegistryReclaimer removes unreferenced registry manifests/blobs and returns
// the number of removed digests/tags. Implementations must never remove a
// digest present in referenced.
type RegistryReclaimer interface {
	PruneRegistry(ctx context.Context, referenced map[string]struct{}, keep int) (int, error)
}

type RegistryGCHandler struct {
	Store     *store.Store
	Reclaimer RegistryReclaimer
	Keep      int
}

var _ Handler = (*RegistryGCHandler)(nil)

func NewRegistryGCHandler(st *store.Store, reclaimer RegistryReclaimer, keep int) *RegistryGCHandler {
	if keep <= 0 {
		keep = 10
	}
	return &RegistryGCHandler{Store: st, Reclaimer: reclaimer, Keep: keep}
}

func (h *RegistryGCHandler) Name() string                   { return registryGCJobName }
func (h *RegistryGCHandler) DefaultInterval() time.Duration { return registryGCInterval }
func (h *RegistryGCHandler) DefaultBatchSize() int          { return 1 }
func (h *RegistryGCHandler) Scopes(context.Context) ([]Scope, error) {
	return []Scope{{Key: "platform"}}, nil
}

func collectReferencedDigests(resources []domain.Resource) map[string]struct{} {
	referenced := map[string]struct{}{}
	var addStrings func(any)
	addStrings = func(value any) {
		switch typed := value.(type) {
		case string:
			for _, match := range digestRefRE.FindAllString(typed, -1) {
				referenced[match] = struct{}{}
			}
		case []any:
			for _, item := range typed {
				addStrings(item)
			}
		case map[string]any:
			for _, item := range typed {
				addStrings(item)
			}
		}
	}
	for _, r := range resources {
		addStrings(map[string]any(r.Outputs))
		if len(r.Spec) > 0 {
			var raw any
			if json.Unmarshal(r.Spec, &raw) == nil {
				addStrings(raw)
			}
		}
	}
	return referenced
}

func (h *RegistryGCHandler) Run(ctx context.Context, _ Scope, _ string) (Result, error) {
	result := Result{}
	if h == nil || h.Store == nil {
		return result, errors.New("registry gc: store required")
	}
	if h.Reclaimer == nil {
		result.Skipped = 1
		return result, nil
	}
	list, err := h.Store.ListResources(ctx, "", "", "")
	if err != nil {
		return result, err
	}
	referenced := collectReferencedDigests(list)
	keep := h.Keep
	if keep <= 0 {
		keep = 10
	}
	removed, err := h.Reclaimer.PruneRegistry(ctx, referenced, keep)
	if err != nil {
		result.Failed = 1
		return result, err
	}
	result.Processed = len(referenced)
	result.Succeeded = removed
	result.Cursor = strings.TrimSpace(time.Now().UTC().Format(time.RFC3339))
	return result, nil
}
