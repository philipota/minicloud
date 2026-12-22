package server

import (
	"encoding/json"
	"testing"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
)

func TestArchitecturePublicEndpointUsesSpecHost(t *testing.T) {
	r := domain.Resource{Provider: "compute", Type: "container-app", Spec: json.RawMessage(`{"exposure":"public","host":"portal.example.test"}`), Outputs: map[string]any{"host": "127.0.0.1", "port": 8080.0, "appUrl": "/"}}
	eps := architectureEndpoints(r)
	var publicAddr string
	for _, ep := range eps {
		if ep.Visibility == "public" {
			publicAddr = ep.Address
		}
	}
	if publicAddr != "https://portal.example.test/" {
		t.Fatalf("public endpoint=%q eps=%+v", publicAddr, eps)
	}
}
