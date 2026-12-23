package k3s

import (
	"context"
	"strings"
	"testing"

	cloudruntime "github.com/philipota/minicloud/internal/runtime"
)

type recordingRunner struct {
	manifest string
	calls    []string
	lastArgs []string
}

func (r *recordingRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	line := name + " " + strings.Join(args, " ")
	r.calls = append(r.calls, line)
	r.lastArgs = append([]string{}, args...)
	if strings.Contains(line, "get pods") {
		return []byte("pod-123"), nil
	}
	if strings.Contains(line, "get deployment") {
		return []byte(`{"status":{"availableReplicas":1}}`), nil
	}
	return []byte("ok"), nil
}

func (r *recordingRunner) RunWithEnv(ctx context.Context, env map[string]string, stdin []byte, name string, args ...string) ([]byte, error) {
	r.calls = append(r.calls, name+" "+strings.Join(args, " "))
	r.lastArgs = append([]string{}, args...)
	if len(stdin) > 0 {
		r.manifest = string(stdin)
	}
	return []byte("pod-123"), nil
}

func TestK3sEnsureGeneratesPodWithSidecarsAndLifecycle(t *testing.T) {
	runner := &recordingRunner{}
	d, err := New(Config{StateDir: t.TempDir(), KubectlBin: "kubectl", OwnerUID: 1000, OwnerGID: 1000, InternalDomain: "home.lab", Runner: runner})
	if err != nil {
		t.Fatal(err)
	}
	spec := cloudruntime.ServiceSpec{
		ResourceUID: "0193f4c2-7b3d-7c4e-9a10-2f6d8a1b3c4d", Name: "portal", Image: "docker.io/library/nginx:1.29",
		Env: map[string]string{"APP_MODE": "prod"}, SecretEnv: map[string]string{"SECRET_TOKEN": "s3cret-value"},
		Ports:         []cloudruntime.Port{{Name: "http", ContainerPort: 80, HostPort: 18080, Protocol: "tcp"}},
		Volumes:       []cloudruntime.Volume{{Name: "data", ContainerPath: "/data"}},
		CPUMillicores: 250, MemoryMB: 256,
	}
	obs, err := d.Ensure(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	if !obs.Running || obs.HostPorts["http"] != 18080 {
		t.Fatalf("obs=%+v", obs)
	}
	for _, want := range []string{
		`"kind":"Deployment"`, `"kind":"Secret"`, `"kind":"Service"`, `"kind":"NetworkPolicy"`,
		`"name":"msi-sidecar"`, `"name":"tls-sidecar"`, `"hostPort":18080`, `"containerPort":41000`,
		`"name":"MSI_CONFIG_FILE","value":"/run/minicloud/msi/config.json"`,
		`"name":"MSI_IDENTITY_HEADER","value":"minicloud"`,
		`"name":"APP_MODE"`, `"name":"IDENTITY_ENDPOINT"`, `"name":"IDENTITY_HEADER","value":"minicloud"`,
		`"name":"MSI_ENDPOINT"`, `"name":"MSI_SECRET"`, `"name":"AZURE_POD_IDENTITY_AUTHORITY_HOST"`,
	} {
		if !strings.Contains(runner.manifest, want) {
			t.Fatalf("manifest missing %q:\n%s", want, runner.manifest)
		}
	}
	for _, forbidden := range []string{"IDENTITY_SERVER_THUMBPRINT", "IMDS_ENDPOINT", "MSAL_FORCE_REGION", "REGION_NAME"} {
		if strings.Contains(runner.manifest, forbidden) {
			t.Fatalf("manifest must not contain %q", forbidden)
		}
	}
	if strings.Contains(strings.Join(runner.lastArgs, " "), "s3cret-value") {
		t.Fatal("secret leaked in kubectl argv")
	}
	// Observe reads deployment status.
	o, err := d.Observe(context.Background(), spec.ResourceUID)
	if err != nil || !o.Running {
		t.Fatalf("observe=%+v err=%v", o, err)
	}
	// Exec passes env and stdin without stdin secrets in argv.
	out, err := d.Exec(context.Background(), spec.ResourceUID, []string{"app-admin", "create"}, map[string]string{"ADMIN_PASSWORD": "pw"}, []byte("pw"))
	if err != nil || string(out) != "pod-123" {
		t.Fatalf("exec out=%q err=%v", out, err)
	}
	if err := d.Delete(context.Background(), spec.ResourceUID); err != nil {
		t.Fatal(err)
	}
	foundDelete := false
	for _, c := range runner.calls {
		if strings.Contains(c, "delete deployment,secret") {
			foundDelete = true
		}
	}
	if !foundDelete {
		t.Fatalf("delete call missing: %v", runner.calls)
	}
}
