package local

import (
	"context"
	"testing"

	cloudruntime "github.com/philipota/minicloud/internal/runtime"
)

func rotationTestSpec(uid string, noRestart bool) cloudruntime.ServiceSpec {
	return cloudruntime.ServiceSpec{
		ResourceUID: uid, Name: "orders",
		Image:         "docker.io/library/postgres:17@sha256:00bac32e99d4924150fa2a55aa5ae7ef0cea493b04f9484af55219ca20152a57",
		Env:           map[string]string{"POSTGRES_DB": "orders"},
		Ports:         []cloudruntime.Port{{Name: "postgres", ContainerPort: 5432, Protocol: "tcp"}},
		Volumes:       []cloudruntime.Volume{{Name: "data", ContainerPath: "/var/lib/postgresql/data"}},
		CPUMillicores: 250, MemoryMB: 256,
		NoRestart: noRestart,
	}
}

// TestDriverEnsureNoRestartSkipsRestart verifies that a rotation apply with
// NoRestart writes the unit without restarting it (the rotation scheduler issues
// the single restart later), while a normal apply restarts an active unit.
func TestDriverEnsureNoRestartSkipsRestart(t *testing.T) {
	uid := "0193f4c2-7b3d-7c4e-9a10-2f6d8a1b3c4d"
	restartCall := systemctlLine("restart", "minicloud-"+uid+".service")

	runner := &fakeRunner{active: true}
	d, _ := newTestDriver(t, "", "", runner)
	if _, err := d.Ensure(context.Background(), rotationTestSpec(uid, true)); err != nil {
		t.Fatal(err)
	}
	if runner.hasCall(restartCall) {
		t.Fatalf("NoRestart apply restarted unit:\n%s", runner.joined())
	}

	runner2 := &fakeRunner{active: true}
	d2, _ := newTestDriver(t, "", "", runner2)
	if _, err := d2.Ensure(context.Background(), rotationTestSpec(uid, false)); err != nil {
		t.Fatal(err)
	}
	if !runner2.hasCall(restartCall) {
		t.Fatalf("normal apply did not restart active unit:\n%s", runner2.joined())
	}
}
