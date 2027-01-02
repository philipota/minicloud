package jobs

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

type fakeImageReclaimer struct {
	refs   map[string]struct{}
	keep   int
	pruned int
}

func (f *fakeImageReclaimer) PruneImages(_ context.Context, refs map[string]struct{}, keep int) (int, error) {
	f.refs = refs
	f.keep = keep
	return f.pruned, nil
}

func TestImageGCHandlerNoopWithoutReclaimerAndPruneWithOne(t *testing.T) {
	dir := t.TempDir()
	st := openTestStore(t, dir)
	defer st.Close()
	ctx := context.Background()
	h := NewImageGCHandler(st, nil, 3)
	res, err := h.Run(ctx, Scope{Key: "platform"}, "")
	if err != nil || res.Skipped != 1 || res.Failed != 0 {
		t.Fatalf("noop result=%+v err=%v", res, err)
	}
	rec := &fakeImageReclaimer{pruned: 4}
	h = NewImageGCHandler(st, rec, 3)
	res, err = h.Run(ctx, Scope{Key: "platform"}, "")
	if err != nil || res.Failed != 0 || res.Succeeded != 4 || rec.keep != 3 {
		t.Fatalf("result=%+v keep=%d err=%v", res, rec.keep, err)
	}
}

func TestPlanPodmanImagePruneProtectsReferencedUsedAndKeepsNewest(t *testing.T) {
	covered := "sha256:" + strings.Repeat("a", 64)
	usedID := strings.Repeat("b", 64)
	oldID := strings.Repeat("c", 64)
	keepID := strings.Repeat("d", 64)
	images := []PodmanImage{
		{ID: covered, RepoDigests: []string{"localhost/app@sha256:" + strings.Repeat("a", 64)}, Created: 10},
		{ID: usedID, RepoDigests: []string{"localhost/active@sha256:" + strings.Repeat("e", 64)}, Created: 20},
		{ID: keepID, RepoDigests: []string{"localhost/keep@sha256:" + strings.Repeat("f", 64)}, Created: 30},
		{ID: oldID, RepoDigests: []string{"localhost/old@sha256:" + strings.Repeat("1", 64)}, Created: 1},
	}
	got := PlanPodmanImagePrune(images, map[string]bool{usedID: true}, map[string]struct{}{covered: {}}, 1)
	if len(got) != 1 || got[0] != oldID {
		t.Fatalf("remove=%v want [%s]", got, oldID)
	}
	// keep=2 keeps both keepID and oldID.
	if got := PlanPodmanImagePrune(images, map[string]bool{usedID: true}, map[string]struct{}{covered: {}}, 2); len(got) != 0 {
		t.Fatalf("keep=2 remove=%v want none", got)
	}
}

func TestPodmanImageReclaimerUsesPodmanCommands(t *testing.T) {
	var calls []string
	imagesJSON := `[{"Id":"old","RepoDigests":["localhost/old@sha256:` + strings.Repeat("1", 64) + `"],"Created":1},{"Id":"new","RepoDigests":["localhost/new@sha256:` + strings.Repeat("2", 64) + `"],"Created":2}]`
	rec := &PodmanImageReclaimer{Run: func(_ context.Context, name string, args ...string) ([]byte, error) {
		calls = append(calls, name+" "+strings.Join(args, " "))
		switch strings.Join(args, " ") {
		case "images --format json":
			return []byte(imagesJSON), nil
		case "ps -aq --all":
			return []byte(""), nil
		case "image rm -f old":
			return []byte("old\n"), nil
		default:
			return nil, fmt.Errorf("unexpected: %s %v", name, args)
		}
	}}
	n, err := rec.PruneImages(context.Background(), map[string]struct{}{}, 1)
	if err != nil || n != 1 {
		t.Fatalf("removed=%d err=%v calls=%v", n, err, calls)
	}
}

func TestPlanPodmanImagePruneProtectsPinnedToolchainsAndPlatformImages(t *testing.T) {
	toolchainDigest := "sha256:" + strings.Repeat("9", 64)
	toolchainID := strings.Repeat("a", 64)
	localAgentID := strings.Repeat("b", 64)
	newestID := strings.Repeat("c", 64)
	oldID := strings.Repeat("d", 64)
	images := []PodmanImage{
		{ID: toolchainID, Names: []string{"docker.io/library/golang:1.27.5-bookworm"}, RepoDigests: []string{"docker.io/library/golang@" + toolchainDigest}, Created: 1},
		{ID: localAgentID, Names: []string{"localhost/minicloud/pipelines-agent:13"}, Created: 2},
		{ID: newestID, Names: []string{"localhost/newest:latest"}, Created: 10},
		{ID: oldID, Names: []string{"localhost/old:latest"}, Created: 3},
	}
	pinned := []string{
		"docker.io/library/golang:1.27.5-bookworm@" + toolchainDigest,
		"localhost/minicloud/pipelines-agent:13@sha256:" + strings.Repeat("8", 64),
	}
	got := PlanPodmanImagePruneProtected(images, map[string]bool{}, map[string]struct{}{}, pinned, 1)
	if len(got) != 1 || got[0] != oldID {
		t.Fatalf("remove=%v want [%s]", got, oldID)
	}
}

func TestPodmanImageReclaimerNeverRemovesPinnedReferences(t *testing.T) {
	var removed []string
	rec := &PodmanImageReclaimer{Run: func(_ context.Context, name string, args ...string) ([]byte, error) {
		switch strings.Join(args, " ") {
		case "images --format json":
			return []byte(`[{"Id":"pinned","Names":["localhost/minicloud/pipelines-agent:13"],"Created":1},{"Id":"old","Names":["localhost/old:latest"],"Created":2}]`), nil
		case "ps -aq --all":
			return []byte(""), nil
		default:
			if len(args) == 4 && args[0] == "image" && args[1] == "rm" && args[2] == "-f" {
				removed = append(removed, args[3])
				return []byte(args[3] + "\n"), nil
			}
			return nil, fmt.Errorf("unexpected: %s %v", name, args)
		}
	}}
	n, err := rec.PruneImages(context.Background(), map[string]struct{}{}, 0)
	if err != nil || n != 1 {
		t.Fatalf("removed=%d err=%v removedIDs=%v", n, err, removed)
	}
	if len(removed) != 1 || removed[0] != "old" {
		t.Fatalf("removedIDs=%v want [old]", removed)
	}
}
