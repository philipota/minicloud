// Package observability provides a small, dependency-free health aggregation
// layer for MiniCloud components. Probes report non-secret status metadata and
// the aggregator computes per-component latency, applies timeouts and redacts
// credentials from messages.
package observability

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Status is the normalized health state of a component or of the whole report.
type Status string

const (
	StatusOK          Status = "ok"
	StatusDegraded    Status = "degraded"
	StatusUnavailable Status = "unavailable"
)

const (
	defaultProbeTimeout  = 2 * time.Second
	defaultPKIWarnBefore = 30 * 24 * time.Hour
	defaultBackupMaxAge  = 24 * time.Hour
	redactedPlaceholder  = "[REDACTED]"
	redactedPrivateKey   = "[REDACTED PRIVATE KEY]"
	redactedJWT          = "[REDACTED JWT]"
)

// ComponentStatus is the result returned by a Probe. Latency is measured by the
// Aggregator, not by the probe itself.
type ComponentStatus struct {
	Status  Status `json:"status"`
	Message string `json:"message,omitempty"`
}

// Probe checks one component. Implementations must return quickly, honor ctx
// cancellation, and never expose secrets in Message.
type Probe interface {
	Name() string
	Check(ctx context.Context) ComponentStatus
}

// ComponentHealth is one component entry in a HealthReport.
type ComponentHealth struct {
	Name      string `json:"name"`
	Status    Status `json:"status"`
	LatencyMS int64  `json:"latencyMs"`
	Message   string `json:"message,omitempty"`
}

// HealthReport is the aggregated health snapshot.
type HealthReport struct {
	Status     Status            `json:"status"`
	Components []ComponentHealth `json:"components"`
	Timestamp  time.Time         `json:"timestamp"`
}

// Options tunes an Aggregator. Zero values use safe defaults.
type Options struct {
	// Timeout bounds each individual probe. Defaults to 2 seconds.
	Timeout time.Duration
	// Now supplies the report timestamp. Defaults to time.Now.
	Now func() time.Time
	// Secrets are exact values redacted from component names and messages in
	// addition to the built-in credential patterns.
	Secrets []string
}

// Aggregator runs registered probes concurrently and computes a global report.
type Aggregator struct {
	probes  []Probe
	timeout time.Duration
	now     func() time.Time
	secrets []string
}

// NewAggregator creates an Aggregator with the provided options and probes.
func NewAggregator(opts Options, probes ...Probe) *Aggregator {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultProbeTimeout
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	secrets := append([]string(nil), opts.Secrets...)
	return &Aggregator{
		probes:  append([]Probe(nil), probes...),
		timeout: timeout,
		now:     now,
		secrets: secrets,
	}
}

// Check runs every probe concurrently and returns a deterministic, ordered
// report. A probe that times out, panics or returns an unknown status is marked
// unavailable.
func (a *Aggregator) Check(ctx context.Context) HealthReport {
	if ctx == nil {
		ctx = context.Background()
	}
	probes := a.probes
	components := make([]ComponentHealth, len(probes))
	var wg sync.WaitGroup
	for i, p := range probes {
		wg.Add(1)
		go func(index int, probe Probe) {
			defer wg.Done()
			components[index] = a.checkProbe(ctx, index, probe)
		}(i, p)
	}
	wg.Wait()

	report := HealthReport{
		Status:     aggregateStatus(components),
		Components: components,
		Timestamp:  a.now().UTC(),
	}
	return report
}

func (a *Aggregator) checkProbe(ctx context.Context, index int, p Probe) ComponentHealth {
	name := probeName(p, index, a.secrets)
	if p == nil {
		return ComponentHealth{
			Name:    name,
			Status:  StatusUnavailable,
			Message: "sonde non configurée",
		}
	}

	start := time.Now()
	probeCtx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()

	resultCh := make(chan ComponentStatus, 1)
	go func() {
		defer func() {
			if recover() != nil {
				resultCh <- ComponentStatus{Status: StatusUnavailable, Message: "sonde en panne"}
			}
		}()
		resultCh <- p.Check(probeCtx)
	}()

	select {
	case raw := <-resultCh:
		elapsed := time.Since(start)
		status, message := normalizeResult(raw)
		return ComponentHealth{
			Name:      name,
			Status:    status,
			LatencyMS: elapsed.Milliseconds(),
			Message:   RedactSecrets(message, a.secrets...),
		}
	case <-probeCtx.Done():
		elapsed := time.Since(start)
		message := "délai de vérification dépassé"
		if ctx.Err() != nil {
			message = "vérification annulée"
		}
		return ComponentHealth{
			Name:      name,
			Status:    StatusUnavailable,
			LatencyMS: elapsed.Milliseconds(),
			Message:   message,
		}
	}
}

func probeName(p Probe, index int, secrets []string) (name string) {
	name = fmt.Sprintf("component-%d", index+1)
	if p == nil {
		return name
	}
	defer func() {
		if recover() != nil {
			name = fmt.Sprintf("component-%d", index+1)
		}
	}()
	if candidate := strings.TrimSpace(p.Name()); candidate != "" {
		name = candidate
	}
	return RedactSecrets(name, secrets...)
}

func normalizeResult(raw ComponentStatus) (Status, string) {
	switch raw.Status {
	case StatusOK, StatusDegraded, StatusUnavailable:
		return raw.Status, strings.TrimSpace(raw.Message)
	default:
		if strings.TrimSpace(raw.Message) == "" {
			return StatusUnavailable, "statut de composant invalide"
		}
		return StatusUnavailable, "statut de composant invalide: " + raw.Message
	}
}

func aggregateStatus(components []ComponentHealth) Status {
	if len(components) == 0 {
		return StatusUnavailable
	}
	status := StatusOK
	for _, component := range components {
		switch component.Status {
		case StatusUnavailable:
			return StatusUnavailable
		case StatusDegraded:
			status = StatusDegraded
		case StatusOK:
		default:
			return StatusUnavailable
		}
	}
	return status
}

// CertificateMetadata is the non-secret subset of a certificate needed for
// expiry health checks. Private keys and PEM material must never be supplied.
type CertificateMetadata struct {
	Name      string    `json:"name,omitempty"`
	NotBefore time.Time `json:"notBefore,omitempty"`
	NotAfter  time.Time `json:"notAfter"`
}

// PKIMetadataFunc loads safe certificate metadata.
type PKIMetadataFunc func(ctx context.Context) ([]CertificateMetadata, error)

// PKIProbe reports unavailable when a certificate is expired and degraded when
// one expires within WarnBefore.
type PKIProbe struct {
	Load       PKIMetadataFunc
	WarnBefore time.Duration
	Now        func() time.Time
}

// NewPKIProbe creates a PKI metadata probe. A non-positive warnBefore defaults
// to 30 days.
func NewPKIProbe(load PKIMetadataFunc, warnBefore time.Duration) *PKIProbe {
	if warnBefore <= 0 {
		warnBefore = defaultPKIWarnBefore
	}
	return &PKIProbe{Load: load, WarnBefore: warnBefore, Now: time.Now}
}

func (p *PKIProbe) Name() string { return "pki" }

func (p *PKIProbe) Check(ctx context.Context) ComponentStatus {
	if p == nil || p.Load == nil {
		return ComponentStatus{Status: StatusUnavailable, Message: "source de métadonnées PKI non configurée"}
	}
	certs, err := p.Load(ctx)
	if err != nil {
		return ComponentStatus{
			Status:  StatusUnavailable,
			Message: "métadonnées PKI indisponibles: " + RedactSecrets(err.Error()),
		}
	}
	now := time.Now().UTC()
	if p.Now != nil {
		now = p.Now().UTC()
	}
	warnBefore := p.WarnBefore
	if warnBefore <= 0 {
		warnBefore = defaultPKIWarnBefore
	}

	var expired, expiring, invalid []string
	for _, cert := range certs {
		name := strings.TrimSpace(cert.Name)
		if name == "" {
			name = "certificat"
		}
		if cert.NotAfter.IsZero() {
			invalid = append(invalid, name)
			continue
		}
		notAfter := cert.NotAfter.UTC()
		if !now.Before(notAfter) {
			expired = append(expired, name)
			continue
		}
		if notAfter.Sub(now) <= warnBefore {
			expiring = append(expiring, name)
		}
	}

	if len(invalid) > 0 {
		return ComponentStatus{
			Status:  StatusUnavailable,
			Message: "métadonnées PKI invalides (expiration absente): " + strings.Join(invalid, ", "),
		}
	}
	if len(expired) > 0 {
		message := "certificat(s) expiré(s): " + strings.Join(expired, ", ")
		if len(expiring) > 0 {
			message += "; certificat(s) expirant bientôt: " + strings.Join(expiring, ", ")
		}
		return ComponentStatus{Status: StatusUnavailable, Message: message}
	}
	if len(expiring) > 0 {
		return ComponentStatus{
			Status:  StatusDegraded,
			Message: "certificat(s) expirant bientôt: " + strings.Join(expiring, ", "),
		}
	}
	return ComponentStatus{
		Status:  StatusOK,
		Message: fmt.Sprintf("%d certificat(s) valide(s)", len(certs)),
	}
}

// StoreProbe checks the state store with injectable ping and optional query
// checks, allowing callers to pass *store.Store.Ping or a custom query.
type StoreProbe struct {
	Ping  func(ctx context.Context) error
	Query func(ctx context.Context) error
}

// NewStoreProbe creates a store probe. Query may be nil.
func NewStoreProbe(ping, query func(ctx context.Context) error) *StoreProbe {
	return &StoreProbe{Ping: ping, Query: query}
}

func (p *StoreProbe) Name() string { return "store" }

func (p *StoreProbe) Check(ctx context.Context) ComponentStatus {
	if p == nil || (p.Ping == nil && p.Query == nil) {
		return ComponentStatus{Status: StatusUnavailable, Message: "sonde store non configurée"}
	}
	if p.Ping != nil {
		if err := p.Ping(ctx); err != nil {
			return ComponentStatus{
				Status:  StatusUnavailable,
				Message: "store inaccessible: " + RedactSecrets(err.Error()),
			}
		}
	}
	if p.Query != nil {
		if err := p.Query(ctx); err != nil {
			return ComponentStatus{
				Status:  StatusUnavailable,
				Message: "requête store en échec: " + RedactSecrets(err.Error()),
			}
		}
	}
	return ComponentStatus{Status: StatusOK, Message: "store opérationnel"}
}

// DNSProviderStatus describes one configured DNS provider. Err is used only to
// build a sanitized message and is never serialized directly.
type DNSProviderStatus struct {
	Name       string
	Configured bool
	Err        error
}

// DNSProvidersFunc returns the status of known DNS providers.
type DNSProvidersFunc func(ctx context.Context) ([]DNSProviderStatus, error)

// DNSProvidersProbe reports the aggregated status of configured DNS providers.
// Unconfigured providers are ignored.
type DNSProvidersProbe struct {
	CheckFunc DNSProvidersFunc
}

func NewDNSProvidersProbe(check DNSProvidersFunc) *DNSProvidersProbe {
	return &DNSProvidersProbe{CheckFunc: check}
}

func (p *DNSProvidersProbe) Name() string { return "dns-providers" }

func (p *DNSProvidersProbe) Check(ctx context.Context) ComponentStatus {
	if p == nil || p.CheckFunc == nil {
		return ComponentStatus{Status: StatusUnavailable, Message: "sonde DNS non configurée"}
	}
	providers, err := p.CheckFunc(ctx)
	if err != nil {
		return ComponentStatus{
			Status:  StatusUnavailable,
			Message: "vérification DNS indisponible: " + RedactSecrets(err.Error()),
		}
	}

	configured := 0
	healthy := 0
	var failures []string
	for _, provider := range providers {
		if !provider.Configured {
			continue
		}
		configured++
		name := strings.TrimSpace(provider.Name)
		if name == "" {
			name = "provider"
		}
		if provider.Err != nil {
			failures = append(failures, name+": "+RedactSecrets(provider.Err.Error()))
			continue
		}
		healthy++
	}

	if configured == 0 {
		return ComponentStatus{Status: StatusOK, Message: "aucun provider DNS configuré"}
	}
	if len(failures) > 0 {
		detail := strings.Join(failures, "; ")
		if healthy > 0 {
			return ComponentStatus{
				Status:  StatusDegraded,
				Message: fmt.Sprintf("%d/%d provider(s) DNS en échec: %s", len(failures), configured, detail),
			}
		}
		return ComponentStatus{
			Status:  StatusUnavailable,
			Message: "tous les providers DNS configurés sont en échec: " + detail,
		}
	}
	return ComponentStatus{
		Status:  StatusOK,
		Message: fmt.Sprintf("%d provider(s) DNS configuré(s) opérationnel(s)", configured),
	}
}

// RuntimeProbe delegates runtime health to an injected check.
type RuntimeProbe struct {
	CheckFunc func(ctx context.Context) error
}

func NewRuntimeProbe(check func(ctx context.Context) error) *RuntimeProbe {
	return &RuntimeProbe{CheckFunc: check}
}

func (p *RuntimeProbe) Name() string { return "runtime" }

func (p *RuntimeProbe) Check(ctx context.Context) ComponentStatus {
	if p == nil || p.CheckFunc == nil {
		return ComponentStatus{Status: StatusUnavailable, Message: "sonde runtime non configurée"}
	}
	if err := p.CheckFunc(ctx); err != nil {
		return ComponentStatus{
			Status:  StatusUnavailable,
			Message: "runtime indisponible: " + RedactSecrets(err.Error()),
		}
	}
	return ComponentStatus{Status: StatusOK, Message: "runtime opérationnel"}
}

// BackupsProbe verifies that the most recent backup is recent enough.
type BackupsProbe struct {
	LastBackup func(ctx context.Context) (time.Time, error)
	MaxAge     time.Duration
	Now        func() time.Time
}

// NewBackupsProbe creates a backup freshness probe. A non-positive maxAge
// defaults to 24 hours.
func NewBackupsProbe(lastBackup func(ctx context.Context) (time.Time, error), maxAge time.Duration) *BackupsProbe {
	if maxAge <= 0 {
		maxAge = defaultBackupMaxAge
	}
	return &BackupsProbe{LastBackup: lastBackup, MaxAge: maxAge, Now: time.Now}
}

func (p *BackupsProbe) Name() string { return "backups" }

func (p *BackupsProbe) Check(ctx context.Context) ComponentStatus {
	if p == nil || p.LastBackup == nil {
		return ComponentStatus{Status: StatusUnavailable, Message: "source de sauvegarde non configurée"}
	}
	last, err := p.LastBackup(ctx)
	if err != nil {
		return ComponentStatus{
			Status:  StatusUnavailable,
			Message: "état des sauvegardes indisponible: " + RedactSecrets(err.Error()),
		}
	}
	if last.IsZero() {
		return ComponentStatus{Status: StatusDegraded, Message: "aucune sauvegarde trouvée"}
	}
	now := time.Now().UTC()
	if p.Now != nil {
		now = p.Now().UTC()
	}
	maxAge := p.MaxAge
	if maxAge <= 0 {
		maxAge = defaultBackupMaxAge
	}
	age := now.Sub(last.UTC())
	if age > maxAge {
		return ComponentStatus{
			Status:  StatusDegraded,
			Message: fmt.Sprintf("dernière sauvegarde en retard: %s (seuil %s)", age.Round(time.Minute), maxAge),
		}
	}
	return ComponentStatus{Status: StatusOK, Message: "dernière sauvegarde récente"}
}

// OAuthJWKSProbe delegates OAuth/JWKS readiness to an injected check.
type OAuthJWKSProbe struct {
	CheckFunc func(ctx context.Context) error
}

func NewOAuthJWKSProbe(check func(ctx context.Context) error) *OAuthJWKSProbe {
	return &OAuthJWKSProbe{CheckFunc: check}
}

func (p *OAuthJWKSProbe) Name() string { return "oauth-jwks" }

func (p *OAuthJWKSProbe) Check(ctx context.Context) ComponentStatus {
	if p == nil || p.CheckFunc == nil {
		return ComponentStatus{Status: StatusUnavailable, Message: "sonde OAuth/JWKS non configurée"}
	}
	if err := p.CheckFunc(ctx); err != nil {
		return ComponentStatus{
			Status:  StatusUnavailable,
			Message: "OAuth/JWKS indisponible: " + RedactSecrets(err.Error()),
		}
	}
	return ComponentStatus{Status: StatusOK, Message: "OAuth/JWKS opérationnel"}
}

var (
	privateKeyRE  = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----`)
	uriCredsRE    = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.-]*://)([^/\s]+)@`)
	bearerRE      = regexp.MustCompile(`(?i)\b(Bearer|Basic)\s+[A-Za-z0-9._~+/=-]+`)
	querySecretRE = regexp.MustCompile(`(?i)([?&](?:password|passwd|pwd|secret|token|access_token|refresh_token|api_key|apikey)=)[^&\s]+`)
	keyValueRE    = regexp.MustCompile(`(?i)\b(password|passwd|pwd|secret|token|access[_-]?token|refresh[_-]?token|api[_-]?key|apikey|authorization|credential|credentials|private[_-]?key|client[_-]?secret|consumer[_-]?key|application[_-]?secret)(\s*[:=]\s*)("[^"]*"|'[^']*'|[^\s,;&]+)`)
	jwtRE         = regexp.MustCompile(`eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+`)
)

// RedactSecrets masks explicit secret values and common credential patterns
// (URL userinfo, query parameters, key/value pairs, Authorization headers,
// JWTs and PEM private keys) before a message is exposed in a report.
func RedactSecrets(message string, secrets ...string) string {
	if message == "" {
		return ""
	}
	if len(secrets) > 0 {
		ordered := append([]string(nil), secrets...)
		sort.Slice(ordered, func(i, j int) bool { return len(ordered[i]) > len(ordered[j]) })
		for _, secret := range ordered {
			if secret != "" {
				message = strings.ReplaceAll(message, secret, redactedPlaceholder)
			}
		}
	}
	message = privateKeyRE.ReplaceAllString(message, redactedPrivateKey)
	message = uriCredsRE.ReplaceAllString(message, "${1}[REDACTED]@")
	message = querySecretRE.ReplaceAllString(message, "${1}[REDACTED]")
	message = bearerRE.ReplaceAllString(message, "${1} [REDACTED]")
	message = jwtRE.ReplaceAllString(message, redactedJWT)
	message = keyValueRE.ReplaceAllString(message, "${1}${2}[REDACTED]")
	return message
}
