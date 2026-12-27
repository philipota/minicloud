package integration

import "testing"

func TestServiceIntegrationValidateAndCapabilities(t *testing.T) {
	i := ServiceIntegration{ServiceID: "chat", InstanceID: "shared", Kind: KindSaaS, TenantUID: "t1", Capabilities: []Capability{CapabilityOIDC, CapabilityDirectorySync}}
	if err := i.Validate(); err != nil {
		t.Fatal(err)
	}
	if !i.Has(CapabilityOIDC) || i.Has(CapabilityBackup) {
		t.Fatalf("capabilities=%v", i.Capabilities)
	}
	bad := ServiceIntegration{ServiceID: "", InstanceID: "shared", Kind: KindSaaS}
	if err := bad.Validate(); err == nil {
		t.Fatal("empty serviceId accepted")
	}
	if err := (ServiceIntegration{ServiceID: "x", InstanceID: "i", Kind: "bad"}).Validate(); err == nil {
		t.Fatal("unknown kind accepted")
	}
	dup := ServiceIntegration{ServiceID: "x", InstanceID: "i", Kind: KindNative, Capabilities: []Capability{CapabilityOIDC, CapabilityOIDC}}
	if err := dup.Validate(); err == nil {
		t.Fatal("duplicate capability accepted")
	}
}
