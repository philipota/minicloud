package workload

import (
	"context"
	"errors"
	"testing"
)

type fakeStep struct {
	applied      []string
	healthyImage string
	applyErr     error
	healthErr    map[string]error
}

func (f *fakeStep) ApplyImage(_ context.Context, image string) error {
	f.applied = append(f.applied, image)
	if f.applyErr != nil {
		return f.applyErr
	}
	return nil
}
func (f *fakeStep) HealthCheck(_ context.Context) error {
	if f.healthErr != nil {
		if err := f.healthErr[f.applied[len(f.applied)-1]]; err != nil {
			return err
		}
	}
	return nil
}

func TestRolloutHealthyAndRollback(t *testing.T) {
	ctx := context.Background()
	ok := &fakeStep{}
	res, err := Rollout(ctx, "img:v2", "img:v1", ok)
	if err != nil || res.AppliedImage != "img:v2" || res.PreviousHealthy != "img:v1" || res.RolledBack {
		t.Fatalf("success res=%+v err=%v applied=%v", res, err, ok.applied)
	}

	bad := &fakeStep{healthErr: map[string]error{"img:v2": errors.New("unhealthy")}}
	res, err = Rollout(ctx, "img:v2", "img:v1", bad)
	if err == nil || !res.RolledBack || res.FailedDigest != "img:v2" || res.AppliedImage != "img:v1" {
		t.Fatalf("rollback res=%+v err=%v applied=%v", res, err, bad.applied)
	}
	if len(bad.applied) != 2 || bad.applied[0] != "img:v2" || bad.applied[1] != "img:v1" {
		t.Fatalf("applied=%v", bad.applied)
	}

	pullFail := &fakeStep{applyErr: errors.New("pull failed")}
	res, err = Rollout(ctx, "img:v2", "img:v1", pullFail)
	if err == nil || res.RolledBack {
		t.Fatalf("apply failure res=%+v err=%v", res, err)
	}
}
