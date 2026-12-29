// Package ddns resolves the host's current public IP and publishes it to
// dynamic DNS providers such as OVH DynHost or the OVH DNS API.
package ddns

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Resolver discovers the public IP through a static override or HTTP
// endpoints. No secret is ever sent to these endpoints.
type Resolver struct {
	Static net.IP
	URLs   []string
	Client *http.Client
}

// PublicIP returns the current public IP.
func (r *Resolver) PublicIP(ctx context.Context) (net.IP, error) {
	if r != nil && r.Static != nil {
		if !validPublicIP(r.Static) {
			return nil, fmt.Errorf("IP publique invalide: %s", r.Static)
		}
		return r.Static, nil
	}
	if r == nil || len(r.URLs) == 0 {
		return nil, errors.New("aucune source d'IP publique configurée")
	}
	client := r.Client
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	var errs []string
	for _, rawURL := range r.URLs {
		rawURL = strings.TrimSpace(rawURL)
		if rawURL == "" {
			continue
		}
		if err := validateHTTPURL(rawURL); err != nil {
			errs = append(errs, err.Error())
			continue
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		req.Header.Set("Accept", "text/plain")
		req.Header.Set("User-Agent", "minicloud-ddns/1")
		resp, err := client.Do(req)
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			errs = append(errs, fmt.Sprintf("HTTP %d", resp.StatusCode))
			continue
		}
		ip := net.ParseIP(strings.TrimSpace(string(body)))
		if ip == nil || !validPublicIP(ip) {
			errs = append(errs, "réponse non-IP")
			continue
		}
		return ip, nil
	}
	return nil, fmt.Errorf("résolution IP publique impossible: %s", strings.Join(errs, "; "))
}

func validPublicIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsUnspecified() || ip.IsLoopback() || ip.IsMulticast() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		return false
	}
	if ip.IsPrivate() {
		return false
	}
	return true
}

func validateHTTPURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil {
		return fmt.Errorf("URL invalide: %q", raw)
	}
	if u.Scheme == "https" {
		return nil
	}
	if u.Scheme == "http" && isLoopbackHost(u.Hostname()) {
		return nil
	}
	return fmt.Errorf("HTTPS requis pour %q", raw)
}

func isLoopbackHost(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Updater publishes one IP change to a provider.
type Updater interface {
	Update(ctx context.Context, hostname string, ip net.IP) error
}

// Target binds an updater to a hostname.
type Target struct {
	Updater  Updater
	Hostname string
}

// OVHDynHost is the OVH DynHost-compatible DDNS client. Credentials are sent
// only through HTTPS Basic authentication and never appear in the URL.
type OVHDynHost struct {
	Endpoint string
	Login    string
	Password string
	Client   *http.Client
}

const DefaultOVHDynHostEndpoint = "https://www.ovh.com/nic/update"

func (o *OVHDynHost) Update(ctx context.Context, hostname string, ip net.IP) error {
	hostname = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(hostname)), ".")
	if hostname == "" || strings.ContainsAny(hostname, " \t\r\n/") {
		return errors.New("hostname DynHost invalide")
	}
	if strings.TrimSpace(o.Login) == "" || o.Password == "" {
		return errors.New("identifiants DynHost manquants")
	}
	if ip == nil || !validPublicIP(ip) {
		return errors.New("IP publique invalide")
	}
	endpoint := strings.TrimSpace(o.Endpoint)
	if endpoint == "" {
		endpoint = DefaultOVHDynHostEndpoint
	}
	if err := validateHTTPURL(endpoint); err != nil {
		return err
	}
	u, err := url.Parse(endpoint)
	if err != nil {
		return err
	}
	q := u.Query()
	q.Set("system", "dyndns")
	q.Set("hostname", hostname)
	q.Set("myip", ip.String())
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	req.SetBasicAuth(o.Login, o.Password)
	req.Header.Set("User-Agent", "minicloud-ddns/1")
	client := o.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("DynHost HTTP %d", resp.StatusCode)
	}
	fields := strings.Fields(strings.TrimSpace(string(body)))
	if len(fields) == 0 {
		return errors.New("réponse DynHost vide")
	}
	switch strings.ToLower(fields[0]) {
	case "good", "nochg":
		return nil
	default:
		// Provider error tokens are short ascii codes (badauth, nohost...).
		code := fields[0]
		if len(code) > 64 {
			code = code[:64]
		}
		return fmt.Errorf("DynHost refusé: %s", code)
	}
}

// OVHAPI updates an A/AAAA record through the OVH REST API with signed
// requests (X-Ovh-Application / Consumer / Timestamp / Signature).
type OVHAPI struct {
	Endpoint          string
	ApplicationKey    string
	ApplicationSecret string
	ConsumerKey       string
	Zone              string
	SubDomain         string
	FieldType         string
	TTL               int
	Client            *http.Client
	Now               func() time.Time
}

const DefaultOVHAPIEndpoint = "https://eu.api.ovh.com/1.0"

func (o *OVHAPI) sign(method, fullURL, body string, timestamp int64) string {
	payload := o.ApplicationSecret + "+" + o.ConsumerKey + "+" + method + "+" + fullURL + "+" + body + "+" + fmt.Sprintf("%d", timestamp)
	// The OVH API request signature is defined by the provider as SHA-1.
	// nosemgrep: go.lang.security.audit.crypto.use_of_weak_crypto.use-of-sha1
	sum := sha1.Sum([]byte(payload))
	return "$1$" + hex.EncodeToString(sum[:])
}

func (o *OVHAPI) do(ctx context.Context, method, path string, body any, out any) error {
	endpoint := strings.TrimRight(strings.TrimSpace(o.Endpoint), "/")
	if endpoint == "" {
		endpoint = DefaultOVHAPIEndpoint
	}
	if err := validateHTTPURL(endpoint); err != nil {
		return err
	}
	rawBody := []byte(nil)
	if body != nil {
		var err error
		rawBody, err = json.Marshal(body)
		if err != nil {
			return err
		}
	}
	fullURL := endpoint + path
	now := time.Now
	if o.Now != nil {
		now = o.Now
	}
	ts := now().UTC().Unix()
	req, err := http.NewRequestWithContext(ctx, method, fullURL, bytes.NewReader(rawBody))
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("X-Ovh-Application", o.ApplicationKey)
	req.Header.Set("X-Ovh-Consumer", o.ConsumerKey)
	req.Header.Set("X-Ovh-Timestamp", fmt.Sprintf("%d", ts))
	req.Header.Set("X-Ovh-Signature", o.sign(method, fullURL, string(rawBody), ts))
	req.Header.Set("User-Agent", "minicloud-ddns/1")
	client := o.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("API OVH HTTP %d", resp.StatusCode)
	}
	if out != nil && len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("réponse API OVH invalide: %w", err)
		}
	}
	return nil
}

type ovhRecord struct {
	ID        int64  `json:"id"`
	Target    string `json:"target"`
	TTL       int    `json:"ttl"`
	SubDomain string `json:"subDomain"`
	FieldType string `json:"fieldType"`
}

func (o *OVHAPI) zoneName(hostname string) (string, string, error) {
	zone := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(o.Zone)), ".")
	if zone == "" || strings.ContainsAny(zone, " \t\r\n/") {
		return "", "", errors.New("zone OVH invalide")
	}
	hostname = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(hostname)), ".")
	sub := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(o.SubDomain)), ".")
	if hostname != "" {
		if hostname == zone {
			if sub == "" {
				sub = ""
			}
		} else if strings.HasSuffix(hostname, "."+zone) {
			sub = strings.TrimSuffix(hostname, "."+zone)
		}
	}
	return zone, sub, nil
}

func (o *OVHAPI) listRecords(ctx context.Context, zone, fieldType, subDomain string) ([]ovhRecord, error) {
	query := url.Values{}
	query.Set("fieldType", fieldType)
	query.Set("subDomain", subDomain)
	var raw json.RawMessage
	if err := o.do(ctx, http.MethodGet, "/domain/zone/"+url.PathEscape(zone)+"/record?"+query.Encode(), nil, &raw); err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return []ovhRecord{}, nil
	}
	// The OVH API returns a list of record identifiers for the collection
	// endpoint; each record must then be fetched individually. Some test
	// doubles and compatible proxies return full objects directly.
	var ids []int64
	if err := json.Unmarshal(raw, &ids); err == nil {
		records := make([]ovhRecord, 0, len(ids))
		for _, id := range ids {
			var rec ovhRecord
			path := "/domain/zone/" + url.PathEscape(zone) + "/record/" + strconv.FormatInt(id, 10)
			if err := o.do(ctx, http.MethodGet, path, nil, &rec); err != nil {
				return nil, err
			}
			if rec.ID == 0 {
				rec.ID = id
			}
			records = append(records, rec)
		}
		return records, nil
	}
	var records []ovhRecord
	if err := json.Unmarshal(raw, &records); err != nil {
		return nil, fmt.Errorf("réponse API OVH invalide: %w", err)
	}
	return records, nil
}

func normalizeTXT(value string) string { return strings.Trim(strings.TrimSpace(value), "\"") }

func (o *OVHAPI) ensureRecord(ctx context.Context, zone, fieldType, subDomain, target string, ttl int) error {
	if ttl <= 0 {
		ttl = 60
	}
	records, err := o.listRecords(ctx, zone, fieldType, subDomain)
	if err != nil {
		return err
	}
	found := false
	for _, rec := range records {
		same := rec.Target == target
		if fieldType == "TXT" {
			same = normalizeTXT(rec.Target) == normalizeTXT(target)
		}
		if !same {
			continue
		}
		found = true
		if rec.TTL != ttl {
			body := map[string]any{"target": target, "ttl": ttl}
			if err := o.do(ctx, http.MethodPut, "/domain/zone/"+url.PathEscape(zone)+"/record/"+fmt.Sprintf("%d", rec.ID), body, nil); err != nil {
				return err
			}
		}
	}
	if !found {
		body := map[string]any{"fieldType": fieldType, "subDomain": subDomain, "target": target, "ttl": ttl}
		if err := o.do(ctx, http.MethodPost, "/domain/zone/"+url.PathEscape(zone)+"/record", body, nil); err != nil {
			return err
		}
	}
	return o.do(ctx, http.MethodPost, "/domain/zone/"+url.PathEscape(zone)+"/refresh", map[string]any{}, nil)
}

func (o *OVHAPI) deleteRecords(ctx context.Context, zone, fieldType, subDomain, target string) error {
	records, err := o.listRecords(ctx, zone, fieldType, subDomain)
	if err != nil {
		return err
	}
	deleted := false
	for _, rec := range records {
		same := rec.Target == target
		if fieldType == "TXT" {
			same = normalizeTXT(rec.Target) == normalizeTXT(target)
		}
		if !same {
			continue
		}
		if err := o.do(ctx, http.MethodDelete, "/domain/zone/"+url.PathEscape(zone)+"/record/"+fmt.Sprintf("%d", rec.ID), nil, nil); err != nil {
			return err
		}
		deleted = true
	}
	if deleted {
		return o.do(ctx, http.MethodPost, "/domain/zone/"+url.PathEscape(zone)+"/refresh", map[string]any{}, nil)
	}
	return nil
}

func (o *OVHAPI) validateCredentials() error {
	if strings.TrimSpace(o.ApplicationKey) == "" || strings.TrimSpace(o.ApplicationSecret) == "" || strings.TrimSpace(o.ConsumerKey) == "" {
		return errors.New("identifiants API OVH manquants")
	}
	return nil
}

func (o *OVHAPI) Update(ctx context.Context, hostname string, ip net.IP) error {
	if err := o.validateCredentials(); err != nil {
		return err
	}
	zone, sub, err := o.zoneName(hostname)
	if err != nil {
		return err
	}
	fieldType := strings.ToUpper(strings.TrimSpace(o.FieldType))
	if fieldType == "" {
		if ip.To4() != nil {
			fieldType = "A"
		} else {
			fieldType = "AAAA"
		}
	}
	if fieldType != "A" && fieldType != "AAAA" {
		return errors.New("type d'enregistrement OVH non supporté")
	}
	if ip == nil || !validPublicIP(ip) {
		return errors.New("IP publique invalide")
	}
	if (fieldType == "A" && ip.To4() == nil) || (fieldType == "AAAA" && ip.To4() != nil) {
		return errors.New("IP incompatible avec le type d'enregistrement")
	}
	ttl := o.TTL
	if ttl <= 0 {
		ttl = 60
	}
	target := ip.String()
	records, err := o.listRecords(ctx, zone, fieldType, sub)
	if err != nil {
		return err
	}
	if len(records) == 0 {
		body := map[string]any{"fieldType": fieldType, "subDomain": sub, "target": target, "ttl": ttl}
		if err := o.do(ctx, http.MethodPost, "/domain/zone/"+url.PathEscape(zone)+"/record", body, nil); err != nil {
			return err
		}
	} else {
		for _, rec := range records {
			if rec.Target == target && rec.TTL == ttl {
				continue
			}
			body := map[string]any{"target": target, "ttl": ttl}
			if err := o.do(ctx, http.MethodPut, "/domain/zone/"+url.PathEscape(zone)+"/record/"+fmt.Sprintf("%d", rec.ID), body, nil); err != nil {
				return err
			}
		}
	}
	return o.do(ctx, http.MethodPost, "/domain/zone/"+url.PathEscape(zone)+"/refresh", map[string]any{}, nil)
}

// PresentDNS01 creates the _acme-challenge TXT record for an ACME DNS-01
// challenge and refreshes the OVH zone.
func (o *OVHAPI) PresentDNS01(ctx context.Context, fqdn, value string) error {
	if err := o.validateCredentials(); err != nil {
		return err
	}
	zone, sub, err := o.zoneName(fqdn)
	if err != nil {
		return err
	}
	if sub == "" {
		return errors.New("nom DNS-01 invalide")
	}
	return o.ensureRecord(ctx, zone, "TXT", sub, value, 60)
}

// CleanUpDNS01 deletes the matching _acme-challenge TXT record.
func (o *OVHAPI) CleanUpDNS01(ctx context.Context, fqdn, value string) error {
	if err := o.validateCredentials(); err != nil {
		return err
	}
	zone, sub, err := o.zoneName(fqdn)
	if err != nil {
		return err
	}
	return o.deleteRecords(ctx, zone, "TXT", sub, value)
}

// Service periodically resolves the public IP, updates the local DNS view and
// publishes changes to configured DDNS providers.
type Service struct {
	Resolver *Resolver
	Targets  []Target
	OnIP     func(net.IP)
	Interval time.Duration
	StateDir string
	Logf     func(string, ...any)
	Now      func() time.Time

	mu     sync.Mutex
	lastIP net.IP
}

type persistedState struct {
	IP        string    `json:"ip"`
	UpdatedAt time.Time `json:"updatedAt,omitempty"`
}

func (s *Service) statePath() string {
	if strings.TrimSpace(s.StateDir) == "" {
		return ""
	}
	return filepath.Join(s.StateDir, "ddns.json")
}

func (s *Service) loadState() {
	if path := s.statePath(); path != "" {
		if raw, err := os.ReadFile(path); err == nil {
			var st persistedState
			if json.Unmarshal(raw, &st) == nil {
				if ip := net.ParseIP(strings.TrimSpace(st.IP)); ip != nil {
					s.lastIP = ip
				}
			}
		}
	}
}

func (s *Service) saveState(ip net.IP, at time.Time) error {
	path := s.statePath()
	if path == "" {
		return nil
	}
	raw, _ := json.MarshalIndent(persistedState{IP: ip.String(), UpdatedAt: at}, "", "  ")
	raw = append(raw, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

// CheckOnce resolves the public IP once and applies it if it changed (or if
// force is true).
func (s *Service) CheckOnce(ctx context.Context, force bool) (net.IP, bool, error) {
	if s.Resolver == nil {
		return nil, false, errors.New("résolveur IP publique absent")
	}
	ip, err := s.Resolver.PublicIP(ctx)
	if err != nil {
		return nil, false, err
	}
	s.mu.Lock()
	if s.lastIP == nil {
		s.loadState()
	}
	changed := s.lastIP == nil || !s.lastIP.Equal(ip)
	s.mu.Unlock()
	if s.OnIP != nil {
		s.OnIP(ip)
	}
	if !changed && !force {
		return ip, false, nil
	}
	var errs []string
	for _, target := range s.Targets {
		if target.Updater == nil {
			continue
		}
		if err := target.Updater.Update(ctx, target.Hostname, ip); err != nil {
			errs = append(errs, err.Error())
		}
	}
	if len(errs) > 0 {
		return ip, false, fmt.Errorf("mise à jour DDNS: %s", strings.Join(errs, "; "))
	}
	s.mu.Lock()
	s.lastIP = append(net.IP(nil), ip...)
	s.mu.Unlock()
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	if err := s.saveState(ip, now().UTC()); err != nil {
		return ip, true, err
	}
	return ip, true, nil
}

// Run checks immediately then periodically until ctx is cancelled.
func (s *Service) Run(ctx context.Context) {
	interval := s.Interval
	if interval <= 0 {
		interval = 2 * time.Minute
	}
	logf := s.Logf
	if logf == nil {
		logf = func(format string, args ...any) {}
	}
	check := func() {
		if _, _, err := s.CheckOnce(ctx, false); err != nil {
			logf("ddns: %v", err)
		}
	}
	check()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			check()
		}
	}
}
