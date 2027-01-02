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
		Files:     []FileMount{{Path: "/etc/app.conf", Content: "ok", Mode: 0o600}},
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

func TestValidateServiceSpecRejectsReservedSidecarNames(t *testing.T) {
	base := ServiceSpec{ResourceUID: "r", Image: testImage}
	for _, name := range []string{"msi", "tls", "pod", "secret-sync"} {
		bad := base
		bad.Sidecars = []Sidecar{{Name: name, Image: testImage}}
		if err := ValidateServiceSpec(bad); err == nil {
			t.Fatalf("reserved sidecar name %q accepted", name)
		}
		badBridge := base
		badBridge.TCPTLSBridges = []TCPTLSBridge{{Name: name, ListenPort: 18884, TargetHost: "127.0.0.1", TargetPort: 20011, ServerName: "x.home.lab"}}
		if err := ValidateServiceSpec(badBridge); err == nil {
			t.Fatalf("reserved bridge name %q accepted", name)
		}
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

func TestValidateServiceSpecSidecars(t *testing.T) {
	base := ServiceSpec{
		ResourceUID: "r", Image: testImage,
		Sidecars: []Sidecar{{
			Name: "db", Image: testImage,
			Command:      []string{"/bin/sh"},
			Args:         []string{"-c", "true"},
			Env:          map[string]string{"DB_NAME": "app"},
			SecretEnv:    map[string]string{"DB_PASSWORD": "s3cret"},
			Volumes:      []Volume{{Name: "db", ContainerPath: "/var/lib/mysql"}},
			Capabilities: []string{"CAP_CHOWN", "CAP_FOWNER"},
		}},
	}
	if err := ValidateServiceSpec(base); err != nil {
		t.Fatalf("valid sidecar rejected: %v", err)
	}
	badName := base
	badName.Sidecars = append([]Sidecar(nil), base.Sidecars...)
	for _, name := range []string{"", "Bad", "../db", "msi", "tls", "pod", "db/extra"} {
		badName.Sidecars[0].Name = name
		if err := ValidateServiceSpec(badName); err == nil {
			t.Fatalf("sidecar name %q accepted", name)
		}
	}
	dup := base
	dup.Sidecars = []Sidecar{base.Sidecars[0], base.Sidecars[0]}
	if err := ValidateServiceSpec(dup); err == nil {
		t.Fatal("duplicate sidecar accepted")
	}
	badImage := base
	badImage.Sidecars = []Sidecar{base.Sidecars[0]}
	badImage.Sidecars[0].Image = "docker.io/library/mariadb:11.4"
	if err := ValidateServiceSpec(badImage); err == nil {
		t.Fatal("sidecar image without digest accepted")
	}
	badEnv := base
	badEnv.Sidecars = []Sidecar{base.Sidecars[0]}
	badEnv.Sidecars[0].SecretEnv = map[string]string{"DB_NAME": "duplicate"}
	if err := ValidateServiceSpec(badEnv); err == nil {
		t.Fatal("sidecar env/secret conflict accepted")
	}
	badValue := base
	badValue.Sidecars = []Sidecar{base.Sidecars[0]}
	badValue.Sidecars[0].Args = []string{"line1\nline2"}
	if err := ValidateServiceSpec(badValue); err == nil {
		t.Fatal("sidecar newline argument accepted")
	}
	badCap := base
	badCap.Sidecars = []Sidecar{base.Sidecars[0]}
	badCap.Sidecars[0].Capabilities = []string{"CHOWN,evil"}
	if err := ValidateServiceSpec(badCap); err == nil {
		t.Fatal("sidecar capability with comma accepted")
	}
	withExtensions := base
	withExtensions.Sidecars = []Sidecar{base.Sidecars[0]}
	withExtensions.Sidecars[0].Files = []FileMount{
		{Path: "/etc/plugin.lua", Content: "ok"},
	}
	withExtensions.Sidecars[0].SecretBindings = []SecretBinding{
		{Name: "token", Ref: "secret://orders/token", Path: "token", Mode: 0o600},
	}
	withExtensions.Sidecars[0].User = "1000:2000"
	withExtensions.Sidecars[0].Tmpfs = []string{"/run:size=32M,mode=1777,exec"}
	if err := ValidateServiceSpec(withExtensions); err != nil {
		t.Fatalf("valid sidecar extensions rejected: %v", err)
	}
	withUserFiles := base
	withUserFiles.Sidecars = []Sidecar{base.Sidecars[0]}
	withUserFiles.Sidecars[0].User = "0:0"
	withUserFiles.Sidecars[0].Files = []FileMount{{Path: "/etc/app.conf", Content: "ok", Mode: 0o644}}
	if err := ValidateServiceSpec(withUserFiles); err != nil {
		t.Fatalf("valid sidecar user/files rejected: %v", err)
	}
	for _, path := range []string{"relative.lua", "relative", "/etc/x:y", "/etc/../escape", "/etc/bad,path", "/etc/bad\npath"} {
		badFile := withExtensions
		badFile.Sidecars = []Sidecar{base.Sidecars[0]}
		badFile.Sidecars[0].Files = []FileMount{{Path: path, Content: "x"}}
		if err := ValidateServiceSpec(badFile); err == nil {
			t.Fatalf("sidecar file path %q accepted by common validation", path)
		}
	}
	duplicateFiles := withExtensions
	duplicateFiles.Sidecars = []Sidecar{base.Sidecars[0]}
	duplicateFiles.Sidecars[0].Files = []FileMount{
		{Path: "/etc/app.conf", Content: "one"},
		{Path: "/etc/app.conf", Content: "two"},
	}
	if err := ValidateServiceSpec(duplicateFiles); err == nil {
		t.Fatal("duplicate sidecar file path accepted")
	}
	badAppFile := base
	badAppFile.Files = []FileMount{{Path: "relative.conf", Content: "x"}}
	if err := ValidateServiceSpec(badAppFile); err == nil {
		t.Fatal("relative application file path accepted by common validation")
	}
	for _, user := range []string{"--privileged", "root"} {
		badUser := withExtensions
		badUser.Sidecars = []Sidecar{base.Sidecars[0]}
		badUser.Sidecars[0].User = user
		if err := ValidateServiceSpec(badUser); err == nil {
			t.Fatalf("invalid sidecar user %q accepted", user)
		}
	}
	badTmpfs := withExtensions
	badTmpfs.Sidecars = []Sidecar{base.Sidecars[0]}
	badTmpfs.Sidecars[0].Tmpfs = []string{"/run:size=1m,evil\nline"}
	if err := ValidateServiceSpec(badTmpfs); err == nil {
		t.Fatal("invalid sidecar tmpfs accepted")
	}
}

func TestValidateSecretBindings(t *testing.T) {
	valid := []SecretBinding{
		{Name: "token", Ref: "secret://orders/token", Version: "v2", Mode: 0o600, Path: "token", ReloadMode: "file-reload"},
		{Name: "key", Ref: "secret://orders/key", Mode: 0o440, Path: "keys/private.pem"},
		{Name: "dbpw", Ref: "secret://orders/dbpw", Mode: 0o640, Path: "dbpw", ReloadMode: "container-restart"},
	}
	if err := validateSecretBindings(valid); err != nil {
		t.Fatalf("valid bindings rejected: %v", err)
	}
	for name, bindings := range map[string][]SecretBinding{
		"empty-name":      {{Name: "", Ref: "secret://v/x", Path: "x"}},
		"duplicate-name":  {{Name: "a", Ref: "secret://v/x", Path: "x"}, {Name: "a", Ref: "secret://v/y", Path: "y"}},
		"absolute-path":   {{Name: "a", Ref: "secret://v/x", Path: "/etc/passwd"}},
		"traversal-path":  {{Name: "a", Ref: "secret://v/x", Path: "../escape"}},
		"world-readable":  {{Name: "a", Ref: "secret://v/x", Path: "x", Mode: 0o644}},
		"bad-reload-mode": {{Name: "a", Ref: "secret://v/x", Path: "x", ReloadMode: "sometimes"}},
		"empty-ref":       {{Name: "a", Ref: "", Path: "x"}},
		"empty-path":      {{Name: "a", Ref: "secret://v/x"}},
		"group-writable":  {{Name: "a", Ref: "secret://v/x", Path: "x", Mode: 0o660}},
	} {
		if err := validateSecretBindings(bindings); err == nil {
			t.Fatalf("%s accepted", name)
		}
	}
}

func TestValidateServiceSpecSecretBindings(t *testing.T) {
	base := ServiceSpec{ResourceUID: "r", Image: testImage}
	if err := ValidateServiceSpec(base); err != nil {
		t.Fatal(err)
	}
	ok := base
	ok.SecretBindings = []SecretBinding{{Name: "t", Ref: "secret://v/t", Path: "t"}}
	ok.Sidecars = []Sidecar{{Name: "db", Image: testImage, SecretBindings: []SecretBinding{{Name: "d", Ref: "secret://v/d", Path: "d", Mode: 0o640}}}}
	if err := ValidateServiceSpec(ok); err != nil {
		t.Fatalf("valid bindings rejected: %v", err)
	}
	bad := base
	bad.SecretBindings = []SecretBinding{{Name: "a", Ref: "secret://v/a", Path: "/abs"}}
	if err := ValidateServiceSpec(bad); err == nil {
		t.Fatal("absolute binding path accepted")
	}
	badSidecar := base
	badSidecar.Sidecars = []Sidecar{{Name: "db", Image: testImage, SecretBindings: []SecretBinding{{Name: "a", Ref: "secret://v/a", Path: "x", Mode: 0o777}}}}
	if err := ValidateServiceSpec(badSidecar); err == nil {
		t.Fatal("sidecar world-readable binding mode accepted")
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

func TestValidateServiceSpecPortRange(t *testing.T) {
	base := ServiceSpec{
		ResourceUID: "0193f4c2-7b3d-7c4e-9a10-2f6d8a1b3c4d",
		Image:       "docker.io/library/postgres:17@sha256:" + strings.Repeat("a", 64),
		Ports: []Port{{
			Name: "relay", ContainerPort: 49200, ContainerPortEnd: 49400,
			HostPort: 49200, HostPortEnd: 49400, Protocol: "udp", BindAddress: "0.0.0.0", NoTLS: true,
		}},
	}
	if err := ValidateServiceSpec(base); err != nil {
		t.Fatalf("valid UDP range rejected: %v", err)
	}
	for name, mutate := range map[string]func(*ServiceSpec){
		"notls":        func(s *ServiceSpec) { s.Ports[0].NoTLS = false },
		"size":         func(s *ServiceSpec) { s.Ports[0].HostPortEnd = 49300 },
		"too-large":    func(s *ServiceSpec) { s.Ports[0].ContainerPortEnd = 50250; s.Ports[0].HostPortEnd = 50250 },
		"bad-protocol": func(s *ServiceSpec) { s.Ports[0].Protocol = "sctp" },
	} {
		spec := base
		spec.Ports = append([]Port(nil), base.Ports...)
		mutate(&spec)
		if err := ValidateServiceSpec(spec); err == nil {
			t.Fatalf("invalid range %s accepted", name)
		}
	}
}

func TestValidateServiceSpecDevicesAllowlist(t *testing.T) {
	base := ServiceSpec{ResourceUID: "r", Image: testImage}
	ok := base
	ok.Devices = []string{"/dev/fuse"}
	if err := ValidateServiceSpec(ok); err != nil {
		t.Fatalf("allowlisted device rejected: %v", err)
	}
	for _, bad := range [][]string{{"/dev/kvm"}, {"/dev/fuse", "../dev/fuse"}, {"/dev/fuse\n"}, {"/dev/fuse", "/dev/null"}} {
		spec := base
		spec.Devices = bad
		if err := ValidateServiceSpec(spec); err == nil {
			t.Fatalf("invalid devices accepted: %v", bad)
		}
	}
}

func TestValidateServiceSpecSecurityOptsAllowlist(t *testing.T) {
	base := ServiceSpec{ResourceUID: "uid-1", Name: "agent", Image: "localhost/minicloud/pipelines-agent:13@sha256:" + strings.Repeat("a", 64)}
	base.SecurityOpts = []string{"label=disable", "seccomp=unconfined"}
	if err := ValidateServiceSpec(base); err != nil {
		t.Fatalf("allowlisted security opts rejected: %v", err)
	}
	for _, bad := range []string{"privileged", "label=type:spc_t", "seccomp=unconfined,foo"} {
		base.SecurityOpts = []string{bad}
		if err := ValidateServiceSpec(base); err == nil {
			t.Fatalf("unallowlisted security opt accepted: %q", bad)
		}
	}
}
