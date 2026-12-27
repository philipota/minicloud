package integration

import "testing"

func TestRegistryRejectsDuplicatesAndListsDeterministically(t *testing.T) {
	r := NewRegistry()
	b := Binding{Integration: ServiceIntegration{ServiceID: "s3", InstanceID: "bucket", Kind: KindPaaS}}
	if err := r.Register(b); err != nil {
		t.Fatal(err)
	}
	if err := r.Register(b); err == nil {
		t.Fatal("duplicate binding accepted")
	}
	if _, ok := r.Get("s3", "bucket"); !ok {
		t.Fatal("binding not found")
	}
	r.Register(Binding{Integration: ServiceIntegration{ServiceID: "chat", InstanceID: "shared", Kind: KindSaaS}})
	list := r.List()
	if len(list) != 2 || list[0].Integration.ServiceID != "chat" {
		t.Fatalf("list=%+v", list)
	}
}
