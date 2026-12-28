package runtime

import (
	"strings"
	"testing"
)

const testImage = "docker.io/library/postgres:17@sha256:00bac32e99d4924150fa2a55aa5ae7ef0cea493b04f9484af55219ca20152a57"

func TestValidateServiceSpecAcceptsValidSpec(t *testing.T) {
	spec := ServiceSpec{
		ResourceUID: "orders-1", Name: "orders", Image: "docker.io/library/postgres:17@sha256:00bac32e99d4924150fa2a55aa5ae7ef0cea493b04f9484af55219ca20152a57",
		Env:       map[string]string{"POSTGRES_DB": "orders"},
		SecretEnv: map[string]string{"POSTGRES_PASSWORD": "s3cret"},
		Files:     []FileMount{{Path: "/etc/app.conf", Content: "ok", Mode: 0o600, Secret: true}},
		Volumes:   []Volume{{Name: "data", ContainerPath: "/var/lib/postgresql/data"}},
	}
	if err := ValidateServiceSpec(spec); err != nil {
		t.Fatal(err)
	}
}

func TestValidateServiceSpecRejectsDuplicateEnvAndSecretKey(t *testing.T) {
	err := ValidateServiceSpec(ServiceSpec{
		ResourceUID: "r", Image: testImage,
		Env:       map[string]string{"TOKEN": "a"},
		SecretEnv: map[string]string{"TOKEN": "b"},
	})
	if err == nil || !strings.Contains(err.Error(), "TOKEN") {
		t.Fatalf("err=%v", err)
	}
}

func TestValidateServiceSpecRejectsInvalidEnvKeyAndValue(t *testing.T) {
	if err := ValidateServiceSpec(ServiceSpec{ResourceUID: "r", Image: testImage, Env: map[string]string{"BAD-KEY": "x"}}); err == nil {
		t.Fatal("bad key accepted")
	}
	if err := ValidateServiceSpec(ServiceSpec{ResourceUID: "r", Image: testImage, SecretEnv: map[string]string{"OK": "line1\nline2"}}); err == nil {
		t.Fatal("newline accepted")
	}
	if err := ValidateServiceSpec(ServiceSpec{ResourceUID: "", Image: testImage}); err == nil {
		t.Fatal("empty resource uid accepted")
	}
	if err := ValidateServiceSpec(ServiceSpec{ResourceUID: "r", Image: ""}); err == nil {
		t.Fatal("empty image accepted")
	}
}

func TestValidateServiceSpecRejectsPodmanOptionInjection(t *testing.T) {
	for _, image := range []string{"--privileged", "-v", "http://evil/image", "img --privileged", "img\n--privileged"} {
		if err := ValidateServiceSpec(ServiceSpec{ResourceUID: "r", Image: image}); err == nil {
			t.Fatalf("image %q accepted", image)
		}
	}
	if err := ValidateServiceSpec(ServiceSpec{ResourceUID: "r", Image: "docker.io/library/postgres:17@sha256:00bac32e99d4924150fa2a55aa5ae7ef0cea493b04f9484af55219ca20152a57", Args: []string{"--volume", "/:/host"}}); err != nil {
		t.Fatalf("valid args rejected: %v", err)
	}
	if err := ValidateServiceSpec(ServiceSpec{ResourceUID: "r", Image: testImage, Args: []string{"line1\nline2"}}); err == nil {
		t.Fatal("newline in args accepted")
	}
}

func TestValidateServiceSpecHardeningFields(t *testing.T) {
	base := ServiceSpec{
		ResourceUID: "r", Image: testImage,
		Ports:       []Port{{Name: "http", ContainerPort: 80, BindAddress: "0.0.0.0"}},
		Tmpfs:       []string{"/tmp:size=64m,mode=1777"},
		User:        "10001:10001",
		VolumeOwner: "10001:10001",
	}
	if err := ValidateServiceSpec(base); err != nil {
		t.Fatalf("valid hardened spec rejected: %v", err)
	}
	bad := base
	bad.Ports = []Port{{Name: "http", ContainerPort: 80, BindAddress: "bad address"}}
	if err := ValidateServiceSpec(bad); err == nil {
		t.Fatal("invalid bind address accepted")
	}
	bad = base
	bad.Tmpfs = []string{"relative/path"}
	if err := ValidateServiceSpec(bad); err == nil {
		t.Fatal("invalid tmpfs accepted")
	}
	bad = base
	bad.Tmpfs = []string{"/tmp:size=1m,evil\nline"}
	if err := ValidateServiceSpec(bad); err == nil {
		t.Fatal("tmpfs with control character accepted")
	}
	bad = base
	bad.VolumeOwner = "not-a-uid"
	if err := ValidateServiceSpec(bad); err == nil {
		t.Fatal("invalid volume owner accepted")
	}
	bad = base
	bad.HostNetwork = true
	bad.HostLoopback = true
	if err := ValidateServiceSpec(bad); err == nil || !strings.Contains(err.Error(), "incompatibles") {
		t.Fatalf("HostNetwork+HostLoopback accepted: %v", err)
	}
}

func TestValidateImageRefRequiresSHA256Digest(t *testing.T) {
	if err := ValidateImageRef("docker.io/library/postgres:17@sha256:" + strings.Repeat("a", 64)); err != nil {
		t.Fatalf("valid digest rejected: %v", err)
	}
	for _, image := range []string{
		"docker.io/library/postgres:17",
		"postgres:latest",
		"postgres@sha256:abc",
		"postgres:17@sha512:" + strings.Repeat("a", 64),
		"postgres:17@sha256:" + strings.Repeat("g", 64),
		"@sha256:" + strings.Repeat("a", 64),
	} {
		if err := ValidateImageRef(image); err == nil {
			t.Fatalf("image without valid sha256 digest accepted: %q", image)
		}
	}
}
