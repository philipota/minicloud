package k3s

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/pki"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
)

type aliasRunner struct {
	recordingRunner
	clusterIP string
}

func (r *aliasRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	line := name + " " + strings.Join(args, " ")
	if strings.Contains(line, "get service") {
		r.calls = append(r.calls, line)
		r.lastArgs = append([]string{}, args...)
		return []byte(r.clusterIP), nil
	}
	return r.recordingRunner.Run(ctx, name, args...)
}

func decodeManifest(t *testing.T, raw string) []map[string]any {
	t.Helper()
	var list struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		t.Fatalf("manifest JSON: %v\n%s", err, raw)
	}
	return list.Items
}

func itemByKind(items []map[string]any, kind string) map[string]any {
	for _, item := range items {
		if item["kind"] == kind {
			return item
		}
	}
	return nil
}

func TestK3sManifestPVCDNSAliasAndNetworkPolicy(t *testing.T) {
	runner := &aliasRunner{clusterIP: "10.43.0.77"}
	d, err := New(Config{StateDir: t.TempDir(), KubectlBin: "kubectl", OwnerUID: 1000, OwnerGID: 1000, InternalDomain: "home.lab", Runner: runner})
	if err != nil {
		t.Fatal(err)
	}
	uid := "uid-k3s-net-1"
	spec := cloudruntime.ServiceSpec{
		ResourceUID: uid, Name: "orders", Image: "docker.io/library/nginx:1.29",
		Env:     map[string]string{"MINICLOUD_INTERNAL_HOST": "orders.prod.acme.home.lab"},
		Ports:   []cloudruntime.Port{{Name: "http", ContainerPort: 80, HostPort: 18080, Protocol: "tcp"}},
		Volumes: []cloudruntime.Volume{{Name: "data", ContainerPath: "/data"}},
	}
	if _, err := d.Ensure(context.Background(), spec); err != nil {
		t.Fatal(err)
	}
	items := decodeManifest(t, runner.manifest)
	pvc := itemByKind(items, "PersistentVolumeClaim")
	if pvc == nil {
		t.Fatalf("missing PVC: %s", runner.manifest)
	}
	pvcName := pvc["metadata"].(map[string]any)["name"].(string)
	if !strings.Contains(pvcName, "minicloud-"+uid+"-data") {
		t.Fatalf("pvc name=%q", pvcName)
	}
	dep := itemByKind(items, "Deployment")
	if dep == nil {
		t.Fatal("missing Deployment")
	}
	depSpec := dep["spec"].(map[string]any)["template"].(map[string]any)["spec"].(map[string]any)
	volumes := depSpec["volumes"].([]any)
	foundPVC := false
	for _, raw := range volumes {
		v := raw.(map[string]any)
		if claim, ok := v["persistentVolumeClaim"].(map[string]any); ok && claim["claimName"] == pvcName {
			foundPVC = true
		}
		if hp, ok := v["hostPath"].(map[string]any); ok {
			path := hp["path"].(string)
			if strings.Contains(path, "/resources/"+uid+"/data/") {
				t.Fatalf("persistent volume still uses hostPath: %s", path)
			}
		}
	}
	if !foundPVC {
		t.Fatalf("deployment does not reference PVC %q: %v", pvcName, volumes)
	}
	aliases, ok := depSpec["hostAliases"].([]any)
	if !ok || len(aliases) != 1 {
		t.Fatalf("hostAliases missing: %v", depSpec["hostAliases"])
	}
	alias := aliases[0].(map[string]any)
	if alias["ip"] != "10.43.0.77" || !strings.Contains(strings.Join(toStrings(alias["hostnames"]), ","), "orders.prod.acme.home.lab") {
		t.Fatalf("alias=%v", alias)
	}
	svc := itemByKind(items, "Service")
	if svc == nil {
		t.Fatal("missing Service")
	}
	svcMeta := svc["metadata"].(map[string]any)
	if svcMeta["annotations"].(map[string]any)["minicloud.internal-host"] != "orders.prod.acme.home.lab" {
		t.Fatalf("service annotations=%v", svcMeta["annotations"])
	}
	ports := svc["spec"].(map[string]any)["ports"].([]any)
	hasLogical, hasInternal := false, false
	for _, raw := range ports {
		p := raw.(map[string]any)
		if p["port"].(float64) == 80 {
			hasLogical = true
		}
		if p["port"].(float64) == 18080 {
			hasInternal = true
		}
	}
	if !hasLogical || !hasInternal {
		t.Fatalf("service ports=%v", ports)
	}
	np := itemByKind(items, "NetworkPolicy")
	if np == nil {
		t.Fatal("missing NetworkPolicy")
	}
	npSpec := np["spec"].(map[string]any)
	types := toStrings(npSpec["policyTypes"])
	if !strings.Contains(strings.Join(types, ","), "Ingress") || !strings.Contains(strings.Join(types, ","), "Egress") {
		t.Fatalf("policyTypes=%v", types)
	}
	rawNP, _ := json.Marshal(np)
	if strings.Contains(string(rawNP), `"namespaceSelector":{}`) {
		t.Fatalf("NetworkPolicy allows all namespaces: %s", rawNP)
	}
	ingress := npSpec["ingress"].([]any)[0].(map[string]any)
	from := ingress["from"].([]any)[0].(map[string]any)
	nsSel := from["namespaceSelector"].(map[string]any)["matchLabels"].(map[string]any)
	if nsSel["kubernetes.io/metadata.name"] != "minicloud" {
		t.Fatalf("ingress namespace selector=%v", nsSel)
	}
	egressRaw, _ := json.Marshal(npSpec["egress"])
	if !strings.Contains(string(egressRaw), `"port":53`) {
		t.Fatalf("egress DNS rule missing: %s", egressRaw)
	}
	if err := d.Delete(context.Background(), uid); err != nil {
		t.Fatal(err)
	}
	foundPVCDelete := false
	for _, c := range runner.calls {
		if strings.Contains(c, "delete deployment,secret") && strings.Contains(c, "persistentvolumeclaim") {
			foundPVCDelete = true
		}
	}
	if !foundPVCDelete {
		t.Fatalf("delete call missing pvc: %v", runner.calls)
	}
}

func TestK3sNativeTLSMountsLiveLeafDirectory(t *testing.T) {
	runner := &recordingRunner{}
	stateDir := t.TempDir()
	d, err := New(Config{StateDir: stateDir, KubectlBin: "kubectl", OwnerUID: 1000, OwnerGID: 1000, InternalDomain: "home.lab", Runner: runner})
	if err != nil {
		t.Fatal(err)
	}
	uid := "uid-k3s-tls-1"
	req := pki.ServerLeafRequest(uid, "home.lab")
	if _, _, _, err := d.pki.EnsureLeaf("tls-"+uid, req, time.Time{}); err != nil {
		t.Fatal(err)
	}
	leafDir, err := d.pki.LeafPath("tls-" + uid)
	if err != nil {
		t.Fatal(err)
	}
	spec := cloudruntime.ServiceSpec{
		ResourceUID: uid, Name: "orders", Image: "docker.io/library/postgres:17", NativeTLS: true,
		Env: map[string]string{"MINICLOUD_INTERNAL_HOST": "orders.prod.acme.home.lab"},
		Files: []cloudruntime.FileMount{
			{Path: "/etc/minicloud/pg/tls/fullchain.pem", Content: "old-cert", Mode: 0o644},
			{Path: "/etc/minicloud/pg/tls/key.pem", Content: "old-key", Mode: 0o600, Secret: true},
			{Path: "/etc/minicloud/pg/tls/ca.crt", Content: "old-ca", Mode: 0o644},
			{Path: "/etc/minicloud/pg/pg_hba.conf", Content: "hostssl all all all all", Mode: 0o644},
		},
		Ports: []cloudruntime.Port{{Name: "postgres", ContainerPort: 5432, HostPort: 15432, Protocol: "tcp"}},
	}
	if _, err := d.Ensure(context.Background(), spec); err != nil {
		t.Fatal(err)
	}
	items := decodeManifest(t, runner.manifest)
	dep := itemByKind(items, "Deployment")
	depSpec := dep["spec"].(map[string]any)["template"].(map[string]any)["spec"].(map[string]any)
	foundLive := false
	for _, raw := range depSpec["volumes"].([]any) {
		v := raw.(map[string]any)
		if hp, ok := v["hostPath"].(map[string]any); ok && hp["path"] == leafDir {
			foundLive = true
		}
	}
	if !foundLive {
		t.Fatalf("live leaf directory not mounted: %v", depSpec["volumes"])
	}
	app := depSpec["containers"].([]any)[0].(map[string]any)
	foundMount := false
	for _, raw := range app["volumeMounts"].([]any) {
		m := raw.(map[string]any)
		if m["mountPath"] == "/etc/minicloud/pg/tls" && m["readOnly"] == true {
			foundMount = true
		}
	}
	if !foundMount {
		t.Fatalf("live TLS mount missing: %v", app["volumeMounts"])
	}
	if strings.Contains(runner.manifest, "old-key") {
		t.Fatal("static native TLS key leaked into manifest")
	}
}

func toStrings(v any) []string {
	raw, ok := v.([]any)
	if !ok {
		if list, ok := v.([]string); ok {
			return list
		}
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}
