package serviceendpoint

import "testing"

func TestBuildStableInternalHostAndURL(t *testing.T) {
	ep := Build("Acme", "Prod", "Orders_DB", "home.lab", 5432, 16000, "127.0.0.1")
	if ep.InternalHost != "orders-db.prod.acme.home.lab" || ep.InternalPort != 5432 {
		t.Fatalf("endpoint=%+v", ep)
	}
	if ep.InternalURL != "https://orders-db.prod.acme.home.lab:5432" {
		t.Fatalf("url=%q", ep.InternalURL)
	}
	if ep.LegacyHost != "127.0.0.1" || ep.LegacyPort != 16000 {
		t.Fatalf("legacy outputs changed: %+v", ep)
	}
}
