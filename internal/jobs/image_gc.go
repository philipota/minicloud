package jobs

import (
	"context"
	"errors"
	"time"

	"github.com/philipota/minicloud/internal/store"
)

const (
	imageGCJobName  = "image-gc"
	imageGCInterval = 12 * time.Hour
)

// ImageReclaimer prunes unreferenced local OCI images while preserving every
// digest in referenced (active workloads and rollback images).
type ImageReclaimer interface {
	PruneImages(ctx context.Context, referenced map[string]struct{}, keep int) (int, error)
}

type ImageGCHandler struct {
	Store     *store.Store
	Reclaimer ImageReclaimer
	Keep      int
}

var _ Handler = (*ImageGCHandler)(nil)

func NewImageGCHandler(st *store.Store, reclaimer ImageReclaimer, keep int) *ImageGCHandler {
	if keep <= 0 {
		keep = 5
	}
	return &ImageGCHandler{Store: st, Reclaimer: reclaimer, Keep: keep}
}

func (h *ImageGCHandler) Name() string                   { return imageGCJobName }
func (h *ImageGCHandler) DefaultInterval() time.Duration { return imageGCInterval }
func (h *ImageGCHandler) DefaultBatchSize() int          { return 1 }
func (h *ImageGCHandler) Scopes(context.Context) ([]Scope, error) {
	return []Scope{{Key: "platform"}}, nil
}

func (h *ImageGCHandler) Run(ctx context.Context, _ Scope, _ string) (Result, error) {
	result := Result{}
	if h == nil || h.Store == nil {
		return result, errors.New("image gc: store required")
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
		keep = 5
	}
	removed, err := h.Reclaimer.PruneImages(ctx, referenced, keep)
	if err != nil {
		result.Failed = 1
		return result, err
	}
	result.Processed = len(referenced)
	result.Succeeded = removed
	return result, nil
}
