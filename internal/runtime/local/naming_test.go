package local

import (
	"regexp"
	"strings"
	"testing"

	cloudruntime "github.com/philipota/minicloud/internal/runtime"
)

func TestSecretNameUsesDescriptiveFormAndHashedFallback(t *testing.T) {
	if got := secretName("uid-1", "env", "POSTGRES_PASSWORD"); got != "minicloud-uid-1-env-POSTGRES_PASSWORD" {
		t.Fatalf("got=%q", got)
	}
	long := strings.Repeat("A", 300)
	a := secretName("uid-1", "env", long)
	b := secretName("uid-1", "env", long)
	c := secretName("uid-1", "env", long+"B")
	if a != b || a == c || len(a) > 200 || !regexp.MustCompile(`^minicloud-[0-9a-f]{16}$`).MatchString(a) {
		t.Fatalf("a=%q c=%q", a, c)
	}
}

func TestBuildSecretPlanIsDeterministicAndTargetsSecrets(t *testing.T) {
	spec := cloudruntime.ServiceSpec{SecretEnv: map[string]string{"B": "2", "A": "1"}, Files: []cloudruntime.FileMount{
		{Path: "/etc/app.conf", Content: "public"},
		{Path: "/run/secrets/token", Content: "top-secret", Secret: true},
		{Path: "/run/secrets/key", Content: "pem", Mode: 0o400, Secret: true},
	}}
	plan := buildSecretPlan("uid-1", spec)
	if len(plan) != 4 || plan[0].Target != "A" || plan[1].Target != "B" || plan[2].Target != "/run/secrets/token" || plan[3].Target != "/run/secrets/key" {
		t.Fatalf("plan=%+v", plan)
	}
	if plan[0].Kind != "env" || plan[2].Kind != "file" || plan[2].Mode != 0o600 || plan[2].Name != "minicloud-uid-1-file-1" || plan[3].Mode != 0o400 || plan[3].Name != "minicloud-uid-1-file-2" {
		t.Fatalf("plan=%+v", plan)
	}
}

func TestBuildSecretPlanScopesSidecarSecrets(t *testing.T) {
	spec := cloudruntime.ServiceSpec{
		SecretEnv: map[string]string{"APP_TOKEN": "app-secret"},
		Sidecars: []cloudruntime.Sidecar{{
			Name:      "db",
			Env:       map[string]string{"MARIADB_DATABASE": "syncin"},
			SecretEnv: map[string]string{"MARIADB_ROOT_PASSWORD": "db-secret"},
			Files: []cloudruntime.FileMount{
				{Path: "/etc/db/plain.conf", Content: "public"},
				{Path: "/etc/db/secret.conf", Content: "file-secret", Mode: 0o400, Secret: true},
				{Path: "/run/secrets/db", Content: "sidecar-file-secret", Secret: true},
			},
		}},
	}
	plan := buildSecretPlan("uid-1", spec)
	if len(plan) != 4 {
		t.Fatalf("plan=%+v", plan)
	}
	if plan[0].Name != "minicloud-uid-1-env-APP_TOKEN" || plan[0].Scope != "app" || plan[0].Target != "APP_TOKEN" {
		t.Fatalf("app secret=%+v", plan[0])
	}
	if plan[1].Name != "minicloud-uid-1-sidecar-db-env-MARIADB_ROOT_PASSWORD" || plan[1].Scope != "sidecar:db" || plan[1].Target != "MARIADB_ROOT_PASSWORD" || plan[1].Value != "db-secret" {
		t.Fatalf("sidecar env secret=%+v", plan[1])
	}
	if plan[2].Name != "minicloud-uid-1-sidecar-db-file-1" || plan[2].Scope != "sidecar:db" ||
		plan[2].Kind != "file" || plan[2].Target != "/etc/db/secret.conf" || plan[2].Value != "file-secret" || plan[2].Mode != 0o400 {
		t.Fatalf("sidecar secret file=%+v", plan[2])
	}
	if plan[3].Name != "minicloud-uid-1-sidecar-db-file-2" || plan[3].Scope != "sidecar:db" ||
		plan[3].Kind != "file" || plan[3].Target != "/run/secrets/db" || plan[3].Mode != 0o600 ||
		plan[3].Value != "sidecar-file-secret" {
		t.Fatalf("sidecar default file secret=%+v", plan[3])
	}
}

func TestDeploymentNamesIncludeSecretSyncSidecar(t *testing.T) {
	names := deploymentNamesFor(cloudruntime.ServiceSpec{
		ResourceUID: "0193f4c2-7b3d-7c4e-9a10-2f6d8a1b3c4d",
		Tenant:      "Homelab", ServiceType: "PaaS", Service: "PostgreSQL",
	})
	if names.SecretSync != names.Base+"-secret-sync" {
		t.Fatalf("secret-sync name=%q base=%q", names.SecretSync, names.Base)
	}
	legacy := deploymentNamesFor(cloudruntime.ServiceSpec{ResourceUID: "uid-1"})
	if legacy.SecretSync != "minicloud-uid-1-secret-sync" {
		t.Fatalf("legacy secret-sync name=%q", legacy.SecretSync)
	}
	if secretProjectionMount != "/run/minicloud/secrets" {
		t.Fatalf("projection mount=%q", secretProjectionMount)
	}
}

func TestValidateLocalSpecRejectsUnsafeSidecarVolumes(t *testing.T) {
	base := cloudruntime.ServiceSpec{
		ResourceUID: "r", Image: testImage,
		Sidecars: []cloudruntime.Sidecar{{
			Name: "db", Image: testImage,
			Volumes: []cloudruntime.Volume{{Name: "db", ContainerPath: "/var/lib/mysql"}},
		}},
	}
	if err := validateLocalSpec(base); err != nil {
		t.Fatalf("valid sidecar rejected: %v", err)
	}
	badName := base
	badName.Sidecars = []cloudruntime.Sidecar{{Name: "db", Image: testImage, Volumes: []cloudruntime.Volume{{Name: "../escape", ContainerPath: "/data"}}}}
	if err := validateLocalSpec(badName); err == nil {
		t.Fatal("sidecar volume traversal accepted")
	}
	badPath := base
	badPath.Sidecars = []cloudruntime.Sidecar{{Name: "db", Image: testImage, Volumes: []cloudruntime.Volume{{Name: "db", ContainerPath: "/data,bad"}}}}
	if err := validateLocalSpec(badPath); err == nil {
		t.Fatal("sidecar volume separator accepted")
	}
	for _, path := range []string{"relative.lua", "/etc/x:y", "/etc/../escape"} {
		badFile := base
		badFile.Sidecars = []cloudruntime.Sidecar{{Name: "db", Image: testImage, Files: []cloudruntime.FileMount{{Path: path, Content: "x"}}}}
		if err := validateLocalSpec(badFile); err == nil {
			t.Fatalf("sidecar file path %q accepted", path)
		}
	}
}

func TestValidateLocalSpecRejectsUnsafePathsAndVolumeNames(t *testing.T) {
	base := cloudruntime.ServiceSpec{ResourceUID: "r", Image: testImage}
	cases := []cloudruntime.ServiceSpec{
		{ResourceUID: "r", Image: testImage, Files: []cloudruntime.FileMount{{Path: "relative", Content: "x"}}},
		{ResourceUID: "r", Image: testImage, Files: []cloudruntime.FileMount{{Path: "/etc/x:y", Content: "x"}}},
		{ResourceUID: "r", Image: testImage, Volumes: []cloudruntime.Volume{{Name: "../escape", ContainerPath: "/data"}}},
		{ResourceUID: "r", Image: testImage, Volumes: []cloudruntime.Volume{{Name: "data", ContainerPath: "/data,bad"}}},
		{ResourceUID: "r", Image: testImage, WorkingDir: "relative"},
	}
	for i, spec := range cases {
		if err := validateLocalSpec(spec); err == nil {
			t.Fatalf("case %d accepted", i)
		}
	}
	if err := validateLocalSpec(base); err != nil {
		t.Fatal(err)
	}
}

func TestDeploymentNamesAreReadableTenantAndServiceAware(t *testing.T) {
	spec := cloudruntime.ServiceSpec{
		ResourceUID: "0193f4c2-7b3d-7c4e-9a10-2f6d8a1b3c4d",
		Name:        "Homelab DB",
		Tenant:      "Homelab",
		ServiceType: "PaaS",
		Service:     "PostgreSQL",
		Instance:    "Homelab DB",
	}
	names := deploymentNamesFor(spec)
	if names.Legacy || names.Base != "minicloud-paas-homelab-postgresql-homelab-db-0193f4c2" {
		t.Fatalf("names=%+v", names)
	}
	if names.Pod != names.Base+"-pod" || names.App != names.Base || names.MSI != names.Base+"-msi" || names.TLS != names.Base+"-tls" || names.Unit != names.Base+".service" {
		t.Fatalf("derived names=%+v", names)
	}
	dir := "pods/paas/homelab/postgresql-homelab-db-0193f4c2"
	if names.DirSlug != "postgresql-homelab-db-0193f4c2" || dir == "" {
		t.Fatalf("slug=%q", names.DirSlug)
	}
	labels := strings.Join(deploymentLabels(names, spec.ResourceUID, "app"), " ")
	for _, want := range []string{
		"minicloud.resource=0193f4c2-7b3d-7c4e-9a10-2f6d8a1b3c4d",
		"minicloud.role=app",
		"minicloud.deployment=" + names.Base,
		"minicloud.tenant=homelab",
		"minicloud.service.type=paas",
		"minicloud.service=postgresql",
		"minicloud.instance=homelab-db",
	} {
		if !strings.Contains(labels, want) {
			t.Fatalf("labels missing %q: %s", want, labels)
		}
	}
	// Duplicate service/instance segment is collapsed for readability.
	dup := spec
	dup.Service, dup.Instance = "broker", "broker"
	if got := deploymentNamesFor(dup).DirSlug; got != "broker-0193f4c2" {
		t.Fatalf("duplicate slug=%q", got)
	}
	// Non-UUID platform identifiers keep a deterministic short hash.
	edge := cloudruntime.ServiceSpec{ResourceUID: "platform-edge-corvus", Name: "MiniCloud Edge Corvus", Tenant: "global", ServiceType: "platform", Service: "edge", Instance: "corvus"}
	if got := deploymentNamesFor(edge).Base; got != "minicloud-platform-global-edge-corvus-4e5ab096" {
		t.Fatalf("edge base=%q", got)
	}
}
