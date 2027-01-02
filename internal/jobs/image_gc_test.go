package jobs

import (
	"context"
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
