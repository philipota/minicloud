package dbstudio

import (
	"context"
	"testing"
	"time"
)

func TestPublisherNotConfiguredAndStatusDerivation(t *testing.T) {
	var p *Publisher
	if _, err := OpenPublisher(context.Background(), GovernanceConfig{}); err == nil {
		t.Fatal("expected missing DSN error")
	}
	st, err := p.Status(context.Background())
	if err != nil || st.State != "not_configured" {
		t.Fatalf("nil publisher status=%+v err=%v", st, err)
	}
}

func TestPublishSettingsAndApplyRequirePublisher(t *testing.T) {
	var p *Publisher
	if err := p.PublishSettings(context.Background(), map[string]any{"ai.enabled": false}); err == nil {
		t.Fatal("expected settings error")
	}
	if err := p.Apply(context.Background(), "t", Projection{}, nil); err == nil {
		t.Fatal("expected apply error")
	}
	if err := p.RevokeSessions(context.Background(), []string{"sub"}, time.Now()); err == nil {
		t.Fatal("expected revoke error")
	}
}
