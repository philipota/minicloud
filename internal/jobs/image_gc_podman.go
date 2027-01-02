package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"sort"
	"strings"

	platformimages "github.com/philipota/minicloud/internal/images"
)

// PodmanImage is the subset of `podman images --format json` needed by GC.
type PodmanImage struct {
	ID          string   `json:"Id"`
	Names       []string `json:"Names"`
	RepoDigests []string `json:"RepoDigests"`
	Digest      string   `json:"Digest"`
	Created     int64    `json:"Created"`
	Size        int64    `json:"Size"`
}

// PodmanImageReclaimer removes unreferenced local OCI images while preserving
// every digest referenced by a workload/rollback and every image used by an
// existing container. It keeps the newest `keep` unreferenced images.
type PodmanImageReclaimer struct {
	Binary string
	Run    func(ctx context.Context, name string, args ...string) ([]byte, error)
}

func (r *PodmanImageReclaimer) binary() string {
	if r != nil && strings.TrimSpace(r.Binary) != "" {
		return strings.TrimSpace(r.Binary)
	}
	return "podman"
}

func (r *PodmanImageReclaimer) run(ctx context.Context, args ...string) ([]byte, error) {
	if r != nil && r.Run != nil {
		return r.Run(ctx, r.binary(), args...)
	}
	return exec.CommandContext(ctx, r.binary(), args...).CombinedOutput()
}

func imageDigestSet(img PodmanImage) map[string]bool {
	out := map[string]bool{}
	add := func(raw string) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return
		}
		if idx := strings.LastIndex(raw, "@"); idx >= 0 {
			raw = raw[idx+1:]
		}
		if strings.HasPrefix(raw, "sha256:") {
			out[raw] = true
		}
	}
	add(img.Digest)
	for _, item := range img.RepoDigests {
		add(item)
	}
	return out
}

// pinnedRefParts splits a pinned reference into its digest and its
// tag-qualified name (without digest) for local image name matching.
func pinnedRefParts(ref string) (digest, name string) {
	ref = strings.TrimSpace(ref)
	if idx := strings.LastIndex(ref, "@"); idx >= 0 {
		digest = ref[idx+1:]
		name = ref[:idx]
	} else {
		name = ref
	}
	return digest, name
}

func imageProtected(img PodmanImage, referenced map[string]struct{}, pinned []string) bool {
	digests := imageDigestSet(img)
	for digest := range digests {
		if _, ok := referenced[digest]; ok {
			return true
		}
	}
	names := map[string]bool{}
	for _, name := range img.Names {
		names[strings.TrimSpace(name)] = true
	}
	for _, ref := range pinned {
		pinDigest, pinName := pinnedRefParts(ref)
		if pinDigest != "" {
			if _, ok := digests[pinDigest]; ok {
				return true
			}
		}
		if pinName != "" && names[pinName] {
			return true
		}
	}
	return false
}

// PlanPodmanImagePrune returns the IDs of unreferenced/unused images to remove.
func PlanPodmanImagePrune(images []PodmanImage, usedImageIDs map[string]bool, referenced map[string]struct{}, keep int) []string {
	return PlanPodmanImagePruneProtected(images, usedImageIDs, referenced, nil, keep)
}

// PlanPodmanImagePruneProtected is PlanPodmanImagePrune with additional pinned
// references (digest or tag-qualified name) that must never be removed.
func PlanPodmanImagePruneProtected(images []PodmanImage, usedImageIDs map[string]bool, referenced map[string]struct{}, protectedRefs []string, keep int) []string {
	if keep < 0 {
		keep = 0
	}
	var candidates []PodmanImage
	for _, img := range images {
		if usedImageIDs[img.ID] {
			continue
		}
		if imageProtected(img, referenced, protectedRefs) {
			continue
		}
		candidates = append(candidates, img)
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].Created == candidates[j].Created {
			return candidates[i].ID > candidates[j].ID
		}
		return candidates[i].Created > candidates[j].Created
	})
	if len(candidates) <= keep {
		return nil
	}
	candidates = candidates[keep:]
	out := make([]string, 0, len(candidates))
	for _, img := range candidates {
		out = append(out, img.ID)
	}
	return out
}

func (r *PodmanImageReclaimer) activeImageIDs(ctx context.Context) (map[string]bool, error) {
	raw, err := r.run(ctx, "ps", "-aq", "--all")
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	var ids []string
	for _, line := range strings.Split(string(raw), "\n") {
		if id := strings.TrimSpace(line); id != "" {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	args := append([]string{"inspect", "--format", "{{.Image}}"}, ids...)
	raw, err = r.run(ctx, args...)
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if id := strings.TrimSpace(line); id != "" {
			out[id] = true
		}
	}
	return out, nil
}

func (r *PodmanImageReclaimer) PruneImages(ctx context.Context, referenced map[string]struct{}, keep int) (int, error) {
	raw, err := r.run(ctx, "images", "--format", "json")
	if err != nil {
		return 0, fmt.Errorf("image gc: liste Podman: %w", err)
	}
	var images []PodmanImage
	if err := json.Unmarshal(raw, &images); err != nil {
		return 0, errors.New("image gc: réponse Podman invalide")
	}
	used, err := r.activeImageIDs(ctx)
	if err != nil {
		return 0, fmt.Errorf("image gc: inspection conteneurs: %w", err)
	}
	pinned := platformimages.PinnedReferences()
	remove := PlanPodmanImagePruneProtected(images, used, referenced, pinned, keep)
	removed := 0
	var failures []string
	for _, id := range remove {
		if out, err := r.run(ctx, "image", "rm", "-f", id); err != nil {
			msg := strings.TrimSpace(string(out))
			if len(msg) > 200 {
				msg = msg[:200]
			}
			failures = append(failures, fmt.Sprintf("%s: %v", id, err))
			continue
		}
		removed++
	}
	if len(failures) > 0 {
		return removed, fmt.Errorf("image gc: %d suppression(s) impossible(s)", len(failures))
	}
	return removed, nil
}
