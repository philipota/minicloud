package ingress

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/internal/store"
)

func TestRoutesFromStoreOnlyPublicHostResourcesWithPorts(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open("file:" + t.TempDir() + "/s.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	ten, proj, grp := "t1", "p1", "g1"
	_ = st.CreateTenant(ctx, domain.Tenant{UID: ten, Name: "acme"})
	_ = st.CreateProject(ctx, domain.Project{UID: proj, TenantUID: ten, Name: "prod"})
	_ = st.CreateResourceGroup(ctx, domain.ResourceGroup{UID: grp, ProjectUID: proj, Name: "apps"})
	add := func(name, spec, outputs string) {
		uid := "u-" + name
		res := domain.Resource{UID: uid, ID: "acme/prod/apps/compute/container-app/" + name, Name: name, Provider: "compute", Type: "container-app", APIVersion: "v1", Tenant: "acme", TenantUID: ten, Project: "prod", ProjectUID: proj, ResourceGroup: "apps", GroupUID: grp, Location: "local", Plan: "small", Spec: json.RawMessage(spec)}
		_ = json.Unmarshal([]byte(outputs), &res.Outputs)
		if err := st.CreateResource(ctx, res); err != nil {
			t.Fatal(err)
		}
	}
	add("portal", `{"image":"nginx","exposure":"public","host":"portal.example.test"}`, `{"host":"127.0.0.1","port":8080}`)
	add("git", `{"image":"forgejo","exposure":"public","host":"git.example.test"}`, `{"host":"127.0.0.1","port":8081,"appUrl":"/"}`)
	add("private", `{"image":"x","exposure":"private","host":"private.example.test"}`, `{"host":"127.0.0.1","port":8082}`)
	add("nohost", `{"image":"x","exposure":"public"}`, `{"host":"127.0.0.1","port":8083}`)
	add("badhost", `{"image":"x","exposure":"public","host":"bad host"}`, `{"host":"127.0.0.1","port":8084}`)
	add("noport", `{"image":"x","exposure":"public","host":"noport.example.test"}`, `{"host":"127.0.0.1"}`)
	routes, err := RoutesFromStore(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	if len(routes) != 2 || routes["portal.example.test"] != "127.0.0.1:8080" || routes["git.example.test"] != "127.0.0.1:8081" {
		t.Fatalf("routes=%v", routes)
	}
}
