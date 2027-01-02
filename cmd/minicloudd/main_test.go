package main

import (
	"testing"

	"github.com/philipota/minicloud/internal/meetbackend"
)

func TestPlatformStaticRoutesRouteMeetToJitsiWebWhenEmbedded(t *testing.T) {
	routes := platformStaticRoutes("minicloud.example.test", "127.0.0.1:18443", true)
	if routes["minicloud.example.test"] != "http://127.0.0.1:18443" {
		t.Fatalf("platform route=%q", routes["minicloud.example.test"])
	}
	if routes["meet.minicloud.example.test"] != meetbackend.PlatformWebTarget() {
		t.Fatalf("meet route=%q want %q", routes["meet.minicloud.example.test"], meetbackend.PlatformWebTarget())
	}
	if routes["chat.minicloud.example.test"] != "http://127.0.0.1:18443" || routes["vpn.minicloud.example.test"] != "http://127.0.0.1:18443" {
		t.Fatalf("other shared routes=%v", routes)
	}
	if routes["registry.minicloud.example.test"] != "http://127.0.0.1:18443" {
		t.Fatalf("registry shared route=%q", routes["registry.minicloud.example.test"])
	}
	configs := platformStaticRouteConfigs("minicloud.example.test", "127.0.0.1:18443", false, "")
	if configs["registry.minicloud.example.test"].Profile != "registry" {
		t.Fatalf("registry route profile=%q", configs["registry.minicloud.example.test"].Profile)
	}
	legacy := platformStaticRoutes("minicloud.example.test", "127.0.0.1:18443", false)
	if legacy["meet.minicloud.example.test"] != "http://127.0.0.1:18443" {
		t.Fatalf("legacy meet route=%q", legacy["meet.minicloud.example.test"])
	}
}
