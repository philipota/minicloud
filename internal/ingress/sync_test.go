package ingress

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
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
	profiles, err := RoutesFromStoreWithProfiles(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	if profiles["portal.example.test"].Profile != "browser" || profiles["git.example.test"].Profile != "browser" {
		t.Fatalf("default route profiles=%v", profiles)
	}
	add("hooks", `{"image":"x","exposure":"public","host":"hooks.example.test"}`, `{"host":"127.0.0.1","port":8087}`)
	profiles, err = RoutesFromStoreWithProfiles(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	if profiles["hooks.example.test"].Profile != "service" {
		t.Fatalf("notify-style route must use service profile: %v", profiles)
	}
	add("stream", `{"image":"x","exposure":"public","host":"stream.example.test","edge":{"profile":"streaming"}}`, `{"host":"127.0.0.1","port":8085}`)
	add("upload", `{"image":"x","exposure":"public","host":"upload.example.test","edge":{"profile":"upload"}}`, `{"host":"127.0.0.1","port":8086}`)
	profiles, err = RoutesFromStoreWithProfiles(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	if profiles["stream.example.test"].Profile != "streaming" || profiles["upload.example.test"].Profile != "upload" {
		t.Fatalf("explicit edge profiles not surfaced=%v", profiles)
	}
}

func TestRoutesFromStoreAddsInternalRoutesWithoutBreakingPublic(t *testing.T) {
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
		res := domain.Resource{UID: uid, ID: "acme/prod/apps/sql/postgresql/" + name, Name: name, Provider: "sql", Type: "postgresql", APIVersion: "v1", Tenant: "acme", TenantUID: ten, Project: "prod", ProjectUID: proj, ResourceGroup: "apps", GroupUID: grp, Location: "local", Plan: "small", Spec: json.RawMessage(spec)}
		_ = json.Unmarshal([]byte(outputs), &res.Outputs)
		if err := st.CreateResource(ctx, res); err != nil {
			t.Fatal(err)
		}
	}
	add("orders", `{"storageGb":10,"exposure":"private"}`, `{"host":"127.0.0.1","port":16000,"internalHost":"orders.prod.acme.home.lab","internalPort":16000,"internalUrl":"https://orders.prod.acme.home.lab:16000"}`)
	add("portal", `{"exposure":"public","host":"portal.example.test"}`, `{"host":"127.0.0.1","port":8080,"internalHost":"portal.prod.acme.home.lab","internalPort":8080,"internalUrl":"https://portal.prod.acme.home.lab:8080"}`)
	add("fallback", `{"exposure":"private"}`, `{"host":"10.0.0.5","port":16002,"internalHost":"fallback.prod.acme.home.lab","internalUrl":"https://fallback.prod.acme.home.lab:16003"}`)
	add("invalid", `{"exposure":"private"}`, `{"internalHost":"bad host","internalPort":16004}`)
	routes, err := RoutesFromStore(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"portal.example.test":         "https://127.0.0.1:8080",
		"orders.prod.acme.home.lab":   "https://127.0.0.1:16000",
		"portal.prod.acme.home.lab":   "https://127.0.0.1:8080",
		"fallback.prod.acme.home.lab": "https://10.0.0.5:16003",
	}
	if len(routes) != len(want) {
		t.Fatalf("routes=%v want=%v", routes, want)
	}
	for host, target := range want {
		if routes[host] != target {
			t.Fatalf("route %s=%q want %q (all=%v)", host, routes[host], target, routes)
		}
	}
	if _, exists := routes["bad host"]; exists {
		t.Fatalf("invalid internal host accepted: %v", routes)
	}
}

func TestRoutesFromStoreRoutesBrokerConsolePort(t *testing.T) {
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
	res := domain.Resource{UID: "u-broker", ID: "acme/prod/apps/messaging/broker/broker", Name: "broker", Provider: "messaging", Type: "broker", APIVersion: "v1", Tenant: "acme", TenantUID: ten, Project: "prod", ProjectUID: proj, ResourceGroup: "apps", GroupUID: grp, Location: "local", Plan: "small", Spec: json.RawMessage(`{"exposure":"public","host":"broker.acme.example","tls":true}`), Outputs: map[string]any{"host": "127.0.0.1", "port": float64(16000), "consolePort": float64(16001), "internalUrl": "https://broker.prod.acme.home.lab:16001"}}
	if err := st.CreateResource(ctx, res); err != nil {
		t.Fatal(err)
	}
	routes, err := RoutesFromStore(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	if got := routes["broker.acme.example"]; got != "https://127.0.0.1:16000" {
		t.Fatalf("single-host broker must keep its host on the MQTT port, got %q (all=%v)", got, routes)
	}
	if _, exists := routes["console.acme.example"]; exists {
		t.Fatalf("unexpected console route without consoleHost: %v", routes)
	}
}

func TestRoutesFromStoreSkipsDuplicateHostInsteadOfStallingAllRoutes(t *testing.T) {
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
	for _, name := range []string{"one", "two", "other"} {
		host, port := "dup.example.test", 8080
		if name == "other" {
			host, port = "ok.example.test", 8081
		}
		res := domain.Resource{UID: "u-" + name, ID: "acme/prod/apps/compute/container-app/" + name, Name: name, Provider: "compute", Type: "container-app", APIVersion: "v1", Tenant: "acme", TenantUID: ten, Project: "prod", ProjectUID: proj, ResourceGroup: "apps", GroupUID: grp, Location: "local", Plan: "small", Spec: json.RawMessage(`{"image":"x","exposure":"public","host":"` + host + `"}`), Outputs: map[string]any{"host": "127.0.0.1", "port": float64(port)}}
		if err := st.CreateResource(ctx, res); err != nil {
			t.Fatal(err)
		}
	}
	routes, err := RoutesFromStore(ctx, st)
	if err != nil {
		t.Fatalf("duplicate legacy host stalled all routes: %v", err)
	}
	if routes["ok.example.test"] != "127.0.0.1:8081" || routes["dup.example.test"] == "" {
		t.Fatalf("valid routes missing: %v", routes)
	}
}

func TestRoutesFromStoreRoutesBrokerConsoleHostSeparately(t *testing.T) {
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
	res := domain.Resource{UID: "u-broker", ID: "acme/prod/apps/messaging/broker/broker", Name: "broker", Provider: "messaging", Type: "broker", APIVersion: "v1", Tenant: "acme", TenantUID: ten, Project: "prod", ProjectUID: proj, ResourceGroup: "apps", GroupUID: grp, Location: "local", Plan: "small",
		Spec:    json.RawMessage(`{"exposure":"public","host":"mqtt.acme.example","consoleHost":"broker.acme.example","tls":true}`),
		Outputs: map[string]any{"host": "127.0.0.1", "port": float64(16000), "consolePort": float64(16001), "internalUrl": "https://broker.prod.acme.home.lab:16000"}}
	if err := st.CreateResource(ctx, res); err != nil {
		t.Fatal(err)
	}
	routes, err := RoutesFromStore(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	if got := routes["mqtt.acme.example"]; got != "https://127.0.0.1:16000" {
		t.Fatalf("broker MQTT host must stay on the MQTT port, got %q (all=%v)", got, routes)
	}
	if got := routes["broker.acme.example"]; got != "https://127.0.0.1:16001" {
		t.Fatalf("broker console host must route to the console port, got %q (all=%v)", got, routes)
	}
}
