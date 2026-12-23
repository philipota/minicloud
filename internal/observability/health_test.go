package observability

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

type fakeProbe struct {
	name   string
	delay  time.Duration
	result ComponentStatus
}

func (f *fakeProbe) Name() string { return f.name }

func (f *fakeProbe) Check(ctx context.Context) ComponentStatus {
	if f.delay > 0 {
		select {
		case <-time.After(f.delay):
		case <-ctx.Done():
			return ComponentStatus{Status: StatusUnavailable, Message: "annulé"}
		}
	}
	return f.result
}

type blockingProbe struct {
	name string
}

func (b *blockingProbe) Name() string { return b.name }

func (b *blockingProbe) Check(ctx context.Context) ComponentStatus {
	<-ctx.Done()
	return ComponentStatus{Status: StatusOK, Message: "trop tard"}
}

type panickingProbe struct {
	name string
}

func (p *panickingProbe) Name() string { return p.name }

func (p *panickingProbe) Check(context.Context) ComponentStatus {
	panic("boom")
}

func TestAggregatorReportOrderLatencyAndTimestamp(t *testing.T) {
	now := time.Date(2026, 12, 23, 10, 30, 0, 0, time.UTC)
	agg := NewAggregator(Options{
		Timeout: time.Second,
		Now:     func() time.Time { return now },
	},
		&fakeProbe{name: "alpha", delay: 15 * time.Millisecond, result: ComponentStatus{Status: StatusOK, Message: "en marche"}},
		&fakeProbe{name: "beta", result: ComponentStatus{Status: StatusDegraded, Message: "ralenti"}},
	)

	report := agg.Check(context.Background())
	if report.Status != StatusDegraded {
		t.Fatalf("global status = %q, want degraded", report.Status)
	}
	if !report.Timestamp.Equal(now) {
		t.Fatalf("timestamp = %s, want %s", report.Timestamp, now)
	}
	if len(report.Components) != 2 {
		t.Fatalf("components = %d, want 2", len(report.Components))
	}
	if report.Components[0].Name != "alpha" || report.Components[1].Name != "beta" {
		t.Fatalf("components order = %+v, want alpha then beta", report.Components)
	}
	if report.Components[0].LatencyMS < 10 {
		t.Fatalf("alpha latency = %dms, want >= 10ms", report.Components[0].LatencyMS)
	}
	if report.Components[0].Status != StatusOK || report.Components[0].Message != "en marche" {
		t.Fatalf("alpha = %+v", report.Components[0])
	}
	if report.Components[1].Status != StatusDegraded || report.Components[1].Message != "ralenti" {
		t.Fatalf("beta = %+v", report.Components[1])
	}
}

func TestAggregatorStatusPrecedenceAndEmpty(t *testing.T) {
	agg := NewAggregator(Options{},
		&fakeProbe{name: "ok", result: ComponentStatus{Status: StatusOK}},
		&fakeProbe{name: "degraded", result: ComponentStatus{Status: StatusDegraded}},
		&fakeProbe{name: "down", result: ComponentStatus{Status: StatusUnavailable}},
	)
	if report := agg.Check(context.Background()); report.Status != StatusUnavailable {
		t.Fatalf("global status = %q, want unavailable", report.Status)
	}

	empty := NewAggregator(Options{}).Check(context.Background())
	if empty.Status != StatusUnavailable {
		t.Fatalf("empty aggregator status = %q, want unavailable", empty.Status)
	}
	if len(empty.Components) != 0 {
		t.Fatalf("empty aggregator components = %d, want 0", len(empty.Components))
	}
}

func TestAggregatorTimeoutAndPanic(t *testing.T) {
	start := time.Now()
	agg := NewAggregator(Options{Timeout: 20 * time.Millisecond},
		&blockingProbe{name: "slow"},
		&panickingProbe{name: "boom"},
	)
	report := agg.Check(context.Background())
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("check took %s, timeout was 20ms", elapsed)
	}
	if report.Status != StatusUnavailable {
		t.Fatalf("global status = %q, want unavailable", report.Status)
	}

	slow := report.Components[0]
	if slow.Status != StatusUnavailable {
		t.Fatalf("slow status = %q, want unavailable", slow.Status)
	}
	if slow.LatencyMS < 10 {
		t.Fatalf("slow latency = %dms, want >= 10ms", slow.LatencyMS)
	}
	if !strings.Contains(slow.Message, "délai") {
		t.Fatalf("slow message = %q, want timeout explanation", slow.Message)
	}

	boom := report.Components[1]
	if boom.Status != StatusUnavailable || !strings.Contains(boom.Message, "panne") {
		t.Fatalf("panic component = %+v, want unavailable panic message", boom)
	}
}

func TestAggregatorUnknownStatusBecomesUnavailable(t *testing.T) {
	report := NewAggregator(Options{},
		&fakeProbe{name: "weird", result: ComponentStatus{Status: Status("unknown"), Message: "token" + "=" + "hidden-value"}},
	).Check(context.Background())
	if report.Status != StatusUnavailable {
		t.Fatalf("global status = %q, want unavailable", report.Status)
	}
	component := report.Components[0]
	if component.Status != StatusUnavailable {
		t.Fatalf("component status = %q, want unavailable", component.Status)
	}
	if !strings.Contains(component.Message, "invalide") {
		t.Fatalf("component message = %q, want invalid status message", component.Message)
	}
	if strings.Contains(component.Message, "hidden-value") {
		t.Fatalf("secret leaked in message %q", component.Message)
	}
}

func TestPKIProbeExpiredExpiringAndValid(t *testing.T) {
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	newProbe := func(certs []CertificateMetadata, loadErr error) *PKIProbe {
		probe := NewPKIProbe(func(context.Context) ([]CertificateMetadata, error) {
			return certs, loadErr
		}, 30*24*time.Hour)
		probe.Now = func() time.Time { return now }
		return probe
	}

	t.Run("expired", func(t *testing.T) {
		probe := newProbe([]CertificateMetadata{
			{Name: "leaf-web", NotAfter: now.Add(-time.Hour)},
			{Name: "root", NotAfter: now.Add(365 * 24 * time.Hour)},
		}, nil)
		got := probe.Check(context.Background())
		if got.Status != StatusUnavailable {
			t.Fatalf("status = %q, want unavailable", got.Status)
		}
		if !strings.Contains(got.Message, "expiré") || !strings.Contains(got.Message, "leaf-web") {
			t.Fatalf("message = %q, want expired leaf details", got.Message)
		}
	})

	t.Run("expiring", func(t *testing.T) {
		probe := newProbe([]CertificateMetadata{
			{Name: "leaf-api", NotAfter: now.Add(5 * 24 * time.Hour)},
		}, nil)
		got := probe.Check(context.Background())
		if got.Status != StatusDegraded {
			t.Fatalf("status = %q, want degraded", got.Status)
		}
		if !strings.Contains(got.Message, "expirant") || !strings.Contains(got.Message, "leaf-api") {
			t.Fatalf("message = %q, want expiring leaf details", got.Message)
		}
	})

	t.Run("valid", func(t *testing.T) {
		probe := newProbe([]CertificateMetadata{
			{Name: "leaf-api", NotAfter: now.Add(90 * 24 * time.Hour)},
		}, nil)
		got := probe.Check(context.Background())
		if got.Status != StatusOK {
			t.Fatalf("status = %q, want ok", got.Status)
		}
		if probe.Name() != "pki" {
			t.Fatalf("name = %q, want pki", probe.Name())
		}
	})

	t.Run("invalid metadata", func(t *testing.T) {
		probe := newProbe([]CertificateMetadata{{Name: "broken"}}, nil)
		got := probe.Check(context.Background())
		if got.Status != StatusUnavailable || !strings.Contains(got.Message, "invalides") {
			t.Fatalf("got = %+v, want unavailable invalid metadata", got)
		}
	})

	t.Run("load error redacted", func(t *testing.T) {
		probe := newProbe(nil, errors.New("password"+"="+"pki-secret"))
		got := probe.Check(context.Background())
		if got.Status != StatusUnavailable {
			t.Fatalf("status = %q, want unavailable", got.Status)
		}
		if strings.Contains(got.Message, "pki-secret") {
			t.Fatalf("secret leaked in message %q", got.Message)
		}
		if !strings.Contains(got.Message, "[REDACTED]") {
			t.Fatalf("message = %q, want redaction marker", got.Message)
		}
	})

	t.Run("not configured", func(t *testing.T) {
		got := NewPKIProbe(nil, time.Hour).Check(context.Background())
		if got.Status != StatusUnavailable {
			t.Fatalf("status = %q, want unavailable", got.Status)
		}
	})
}

func TestStoreProbePingAndQuery(t *testing.T) {
	t.Run("ok", func(t *testing.T) {
		pings, queries := 0, 0
		probe := NewStoreProbe(
			func(context.Context) error { pings++; return nil },
			func(context.Context) error { queries++; return nil },
		)
		got := probe.Check(context.Background())
		if got.Status != StatusOK {
			t.Fatalf("status = %q, want ok", got.Status)
		}
		if pings != 1 || queries != 1 {
			t.Fatalf("calls ping=%d query=%d, want 1/1", pings, queries)
		}
		if probe.Name() != "store" {
			t.Fatalf("name = %q, want store", probe.Name())
		}
	})

	t.Run("ping down", func(t *testing.T) {
		probe := NewStoreProbe(func(context.Context) error {
			return errors.New("dial failed: password" + "=" + "db-secret")
		}, nil)
		got := probe.Check(context.Background())
		if got.Status != StatusUnavailable {
			t.Fatalf("status = %q, want unavailable", got.Status)
		}
		if strings.Contains(got.Message, "db-secret") {
			t.Fatalf("secret leaked in message %q", got.Message)
		}
		if !strings.Contains(got.Message, "inaccessible") {
			t.Fatalf("message = %q, want inaccessible", got.Message)
		}
	})

	t.Run("query down", func(t *testing.T) {
		probe := NewStoreProbe(
			func(context.Context) error { return nil },
			func(context.Context) error { return errors.New("query failed: token" + "=" + "query-secret") },
		)
		got := probe.Check(context.Background())
		if got.Status != StatusUnavailable {
			t.Fatalf("status = %q, want unavailable", got.Status)
		}
		if strings.Contains(got.Message, "query-secret") {
			t.Fatalf("secret leaked in message %q", got.Message)
		}
		if !strings.Contains(got.Message, "requête") {
			t.Fatalf("message = %q, want query failure", got.Message)
		}
	})

	t.Run("not configured", func(t *testing.T) {
		got := NewStoreProbe(nil, nil).Check(context.Background())
		if got.Status != StatusUnavailable {
			t.Fatalf("status = %q, want unavailable", got.Status)
		}
	})
}

func TestDNSProvidersProbe(t *testing.T) {
	t.Run("only configured providers checked", func(t *testing.T) {
		probe := NewDNSProvidersProbe(func(context.Context) ([]DNSProviderStatus, error) {
			return []DNSProviderStatus{
				{Name: "unused", Configured: false, Err: errors.New("must be ignored")},
				{Name: "ovh", Configured: true},
			}, nil
		})
		got := probe.Check(context.Background())
		if got.Status != StatusOK {
			t.Fatalf("status = %q, want ok", got.Status)
		}
		if strings.Contains(got.Message, "unused") || strings.Contains(got.Message, "must be ignored") {
			t.Fatalf("unconfigured provider leaked in message %q", got.Message)
		}
		if probe.Name() != "dns-providers" {
			t.Fatalf("name = %q, want dns-providers", probe.Name())
		}
	})

	t.Run("partial failure degraded", func(t *testing.T) {
		probe := NewDNSProvidersProbe(func(context.Context) ([]DNSProviderStatus, error) {
			return []DNSProviderStatus{
				{Name: "ovh", Configured: true},
				{Name: "cloudflare", Configured: true, Err: errors.New("password" + "=" + "dns-secret")},
			}, nil
		})
		got := probe.Check(context.Background())
		if got.Status != StatusDegraded {
			t.Fatalf("status = %q, want degraded", got.Status)
		}
		if !strings.Contains(got.Message, "1/2") || strings.Contains(got.Message, "dns-secret") {
			t.Fatalf("message = %q, want sanitized partial failure", got.Message)
		}
	})

	t.Run("all configured failures unavailable", func(t *testing.T) {
		probe := NewDNSProvidersProbe(func(context.Context) ([]DNSProviderStatus, error) {
			return []DNSProviderStatus{
				{Name: "ovh", Configured: true, Err: errors.New("timeout")},
				{Name: "cloudflare", Configured: true, Err: errors.New("refused")},
			}, nil
		})
		got := probe.Check(context.Background())
		if got.Status != StatusUnavailable {
			t.Fatalf("status = %q, want unavailable", got.Status)
		}
	})

	t.Run("none configured ok", func(t *testing.T) {
		probe := NewDNSProvidersProbe(func(context.Context) ([]DNSProviderStatus, error) {
			return []DNSProviderStatus{{Name: "ovh", Configured: false}}, nil
		})
		got := probe.Check(context.Background())
		if got.Status != StatusOK || !strings.Contains(got.Message, "aucun") {
			t.Fatalf("got = %+v, want ok no provider configured", got)
		}
	})

	t.Run("loader error", func(t *testing.T) {
		probe := NewDNSProvidersProbe(func(context.Context) ([]DNSProviderStatus, error) {
			return nil, errors.New("token" + "=" + "dns-loader-secret")
		})
		got := probe.Check(context.Background())
		if got.Status != StatusUnavailable || strings.Contains(got.Message, "dns-loader-secret") {
			t.Fatalf("got = %+v, want sanitized unavailable", got)
		}
	})

	t.Run("not configured", func(t *testing.T) {
		got := NewDNSProvidersProbe(nil).Check(context.Background())
		if got.Status != StatusUnavailable {
			t.Fatalf("status = %q, want unavailable", got.Status)
		}
	})
}

func TestRuntimeAndOAuthJWKSProbes(t *testing.T) {
	constructors := []struct {
		name      string
		probeName string
		build     func(func(context.Context) error) Probe
	}{
		{name: "runtime", probeName: "runtime", build: func(fn func(context.Context) error) Probe { return NewRuntimeProbe(fn) }},
		{name: "oauth-jwks", probeName: "oauth-jwks", build: func(fn func(context.Context) error) Probe { return NewOAuthJWKSProbe(fn) }},
	}
	for _, tc := range constructors {
		t.Run(tc.name, func(t *testing.T) {
			okProbe := tc.build(func(context.Context) error { return nil })
			if got := okProbe.Check(context.Background()); got.Status != StatusOK {
				t.Fatalf("ok status = %q, want ok", got.Status)
			}
			if okProbe.Name() != tc.probeName {
				t.Fatalf("name = %q, want %q", okProbe.Name(), tc.probeName)
			}

			downProbe := tc.build(func(context.Context) error {
				return errors.New("unavailable: token" + "=" + "probe-secret")
			})
			got := downProbe.Check(context.Background())
			if got.Status != StatusUnavailable {
				t.Fatalf("down status = %q, want unavailable", got.Status)
			}
			if strings.Contains(got.Message, "probe-secret") {
				t.Fatalf("secret leaked in message %q", got.Message)
			}

			unconfigured := tc.build(nil)
			if got := unconfigured.Check(context.Background()); got.Status != StatusUnavailable {
				t.Fatalf("nil check status = %q, want unavailable", got.Status)
			}
		})
	}
}

func TestBackupsProbeFreshness(t *testing.T) {
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	newProbe := func(last time.Time, err error) *BackupsProbe {
		probe := NewBackupsProbe(func(context.Context) (time.Time, error) {
			return last, err
		}, 24*time.Hour)
		probe.Now = func() time.Time { return now }
		return probe
	}

	t.Run("recent ok", func(t *testing.T) {
		probe := newProbe(now.Add(-2*time.Hour), nil)
		got := probe.Check(context.Background())
		if got.Status != StatusOK {
			t.Fatalf("status = %q, want ok", got.Status)
		}
		if probe.Name() != "backups" {
			t.Fatalf("name = %q, want backups", probe.Name())
		}
	})

	t.Run("overdue degraded", func(t *testing.T) {
		probe := newProbe(now.Add(-48*time.Hour), nil)
		got := probe.Check(context.Background())
		if got.Status != StatusDegraded {
			t.Fatalf("status = %q, want degraded", got.Status)
		}
		if !strings.Contains(got.Message, "retard") {
			t.Fatalf("message = %q, want overdue message", got.Message)
		}
	})

	t.Run("missing degraded", func(t *testing.T) {
		probe := newProbe(time.Time{}, nil)
		got := probe.Check(context.Background())
		if got.Status != StatusDegraded || !strings.Contains(got.Message, "aucune") {
			t.Fatalf("got = %+v, want degraded missing backup", got)
		}
	})

	t.Run("error unavailable redacted", func(t *testing.T) {
		probe := newProbe(time.Time{}, errors.New("repository failed: password"+"="+"backup-secret"))
		got := probe.Check(context.Background())
		if got.Status != StatusUnavailable {
			t.Fatalf("status = %q, want unavailable", got.Status)
		}
		if strings.Contains(got.Message, "backup-secret") {
			t.Fatalf("secret leaked in message %q", got.Message)
		}
	})

	t.Run("not configured", func(t *testing.T) {
		got := NewBackupsProbe(nil, time.Hour).Check(context.Background())
		if got.Status != StatusUnavailable {
			t.Fatalf("status = %q, want unavailable", got.Status)
		}
	})
}

func TestSecretsNeverLeakInReport(t *testing.T) {
	const (
		uriSecret      = "uri-S3cret-Value"
		querySecret    = "query-S3cret-Value"
		kvSecret       = "kv-S3cret-Value"
		explicitSecret = "explicit-S3cret-Value"
		pemBody        = "MIIEvQIBADANBgkqhkiG9w0BAQEFAASC"
	)
	// Build the fake bearer token dynamically so secret scanners do not flag
	// this redaction fixture as a real credential.
	jwtFixture := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256"}`)) + "." +
		base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"admin"}`)) + "." +
		base64.RawURLEncoding.EncodeToString([]byte("signature-secret"))
	message := "connexion postgres://admin:" + uriSecret + "@db.internal:5432/minicloud?token=" + querySecret +
		"&sslmode=require password=\"" + kvSecret + "\" contexte " + explicitSecret +
		" Authorization: Bearer " + jwtFixture +
		" jeton " + jwtFixture +
		" -----BEGIN " + "PRIVATE KEY-----\n" + pemBody + "\n-----END " + "PRIVATE KEY-----"

	agg := NewAggregator(Options{Secrets: []string{explicitSecret}},
		&fakeProbe{name: "fake", result: ComponentStatus{Status: StatusUnavailable, Message: message}},
	)
	report := agg.Check(context.Background())
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("marshal report: %v", err)
	}
	serialized := string(raw)
	for name, secret := range map[string]string{
		"uri":      uriSecret,
		"query":    querySecret,
		"keyvalue": kvSecret,
		"explicit": explicitSecret,
		"jwt":      jwtFixture,
		"pem":      pemBody,
	} {
		if strings.Contains(serialized, secret) {
			t.Fatalf("%s secret leaked in report: %s", name, serialized)
		}
	}
	if !strings.Contains(serialized, "[REDACTED]") {
		t.Fatalf("report has no redaction marker: %s", serialized)
	}
	if strings.Contains(serialized, "PRIVATE KEY-----") {
		t.Fatalf("PEM private key leaked in report: %s", serialized)
	}
}

func TestRedactSecrets(t *testing.T) {
	got := RedactSecrets(
		"dsn mongodb://u:p@ss@host/db?api_key"+"="+"abc123&x=1 secret"+"="+"topsecret value=custom-token",
		"custom-token",
	)
	for _, leaked := range []string{"p@ss", "abc123", "topsecret", "custom-token"} {
		if strings.Contains(got, leaked) {
			t.Fatalf("leaked %q in %q", leaked, got)
		}
	}
	if !strings.Contains(got, "x=1") {
		t.Fatalf("non-secret content was removed: %q", got)
	}
}
