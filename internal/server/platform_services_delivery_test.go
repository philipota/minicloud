package server

import "testing"

func TestPlatformServicesIncludeRegistryAndPipelines(t *testing.T) {
	found := map[string]bool{}
	for _, svc := range platformServices() {
		switch svc.ID {
		case "registry":
			found["registry"] = true
			if svc.Name != "MiniCloud Container Registry" || !svc.Shared || len(svc.Capabilities) == 0 || len(svc.Endpoints) == 0 {
				t.Fatalf("registry service=%+v", svc)
			}
		case "pipelines":
			found["pipelines"] = true
			if svc.Name != "MiniCloud Pipelines" || !svc.Shared || len(svc.Capabilities) == 0 || len(svc.Endpoints) == 0 {
				t.Fatalf("pipelines service=%+v", svc)
			}
		}
	}
	if !found["registry"] || !found["pipelines"] {
		t.Fatalf("delivery platform services missing: %+v", found)
	}
}
