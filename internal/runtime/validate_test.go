package runtime

import (
	"strings"
	"testing"
)

func TestValidateServiceSpecAcceptsValidSpec(t *testing.T) {
	spec := ServiceSpec{
		ResourceUID: "orders-1", Name: "orders", Image: "docker.io/library/postgres:17",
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
		ResourceUID: "r", Image: "img",
		Env:       map[string]string{"TOKEN": "a"},
		SecretEnv: map[string]string{"TOKEN": "b"},
	})
	if err == nil || !strings.Contains(err.Error(), "TOKEN") {
		t.Fatalf("err=%v", err)
	}
}

func TestValidateServiceSpecRejectsInvalidEnvKeyAndValue(t *testing.T) {
	if err := ValidateServiceSpec(ServiceSpec{ResourceUID: "r", Image: "img", Env: map[string]string{"BAD-KEY": "x"}}); err == nil {
		t.Fatal("bad key accepted")
	}
	if err := ValidateServiceSpec(ServiceSpec{ResourceUID: "r", Image: "img", SecretEnv: map[string]string{"OK": "line1\nline2"}}); err == nil {
		t.Fatal("newline accepted")
	}
	if err := ValidateServiceSpec(ServiceSpec{ResourceUID: "", Image: "img"}); err == nil {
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
	if err := ValidateServiceSpec(ServiceSpec{ResourceUID: "r", Image: "docker.io/library/postgres:17", Args: []string{"--volume", "/:/host"}}); err != nil {
		t.Fatalf("valid args rejected: %v", err)
	}
	if err := ValidateServiceSpec(ServiceSpec{ResourceUID: "r", Image: "img", Args: []string{"line1\nline2"}}); err == nil {
		t.Fatal("newline in args accepted")
	}
}
