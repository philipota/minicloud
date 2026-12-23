package ddns

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func doJSONRequest(ctx context.Context, client *http.Client, method, rawURL string, headers map[string]string, body any, out any, limit int64) ([]byte, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, reader)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "minicloud-ddns/1")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if limit <= 0 {
		limit = 4 << 20
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, limit))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return raw, fmt.Errorf("API DNS HTTP %d", resp.StatusCode)
	}
	if out != nil && len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return raw, fmt.Errorf("réponse API DNS invalide: %w", err)
		}
	}
	return raw, nil
}

func normalizeRecordName(zone, name string) string {
	name = fqdn(name)
	zone = fqdn(zone)
	if name == "" || name == "@" {
		return zone
	}
	if name == zone || strings.HasSuffix(name, "."+zone) {
		return name
	}
	return name + "." + zone
}

// ---- Cloudflare ----

type cloudflareProvider struct {
	endpoint string
	token    string
	email    string
	apiKey   string
	zoneID   string
	client   *http.Client
}

func newCloudflareProvider(cfg ProviderConfig, client *http.Client) (*cloudflareProvider, error) {
	endpoint := strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/")
	if endpoint == "" {
		endpoint = "https://api.cloudflare.com/client/v4"
	}
	if err := validateHTTPURL(endpoint); err != nil {
		return nil, err
	}
	token := cfg.Option("apiToken")
	email, apiKey := cfg.Option("email"), cfg.Option("apiKey")
	if token == "" && (email == "" || apiKey == "") {
		return nil, errors.New("Cloudflare: apiToken ou email+apiKey requis")
	}
	return &cloudflareProvider{endpoint: endpoint, token: token, email: email, apiKey: apiKey, zoneID: cfg.Option("zoneId"), client: client}, nil
}

func (p *cloudflareProvider) headers() map[string]string {
	if p.token != "" {
		return map[string]string{"Authorization": "Bearer " + p.token}
	}
	return map[string]string{"X-Auth-Email": p.email, "X-Auth-Key": p.apiKey}
}

func (p *cloudflareProvider) zone(ctx context.Context, zone string) (string, error) {
	if p.zoneID != "" {
		return p.zoneID, nil
	}
	var resp struct {
		Success bool `json:"success"`
		Result  []struct {
			ID string `json:"id"`
		} `json:"result"`
	}
	u := p.endpoint + "/zones?name=" + url.QueryEscape(fqdn(zone)) + "&status=active"
	if _, err := doJSONRequest(ctx, p.client, http.MethodGet, u, p.headers(), nil, &resp, 0); err != nil {
		return "", err
	}
	if !resp.Success || len(resp.Result) == 0 {
		return "", fmt.Errorf("Cloudflare: zone %q introuvable", zone)
	}
	p.zoneID = resp.Result[0].ID
	return p.zoneID, nil
}

func (p *cloudflareProvider) ListRecords(ctx context.Context, zone, rtype, name string) ([]Record, error) {
	zid, err := p.zone(ctx, zone)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	q.Set("per_page", "100")
	if rtype != "" {
		q.Set("type", strings.ToUpper(rtype))
	}
	if name != "" {
		q.Set("name", normalizeRecordName(zone, name))
	}
	var out []Record
	for page := 1; ; page++ {
		q.Set("page", strconv.Itoa(page))
		var resp struct {
			Success bool `json:"success"`
			Result  []struct {
				ID      string `json:"id"`
				Type    string `json:"type"`
				Name    string `json:"name"`
				Content string `json:"content"`
				TTL     int    `json:"ttl"`
			} `json:"result"`
			ResultInfo struct {
				Page       int `json:"page"`
				TotalPages int `json:"total_pages"`
			} `json:"result_info"`
		}
		u := p.endpoint + "/zones/" + url.PathEscape(zid) + "/dns_records?" + q.Encode()
		if _, err := doJSONRequest(ctx, p.client, http.MethodGet, u, p.headers(), nil, &resp, 0); err != nil {
			return nil, err
		}
		if !resp.Success {
			return nil, errors.New("Cloudflare: requête refusée")
		}
		for _, r := range resp.Result {
			out = append(out, Record{ID: r.ID, Type: r.Type, Name: fqdn(r.Name), Content: r.Content, TTL: r.TTL})
		}
		if resp.ResultInfo.TotalPages == 0 || page >= resp.ResultInfo.TotalPages {
			break
		}
	}
	return out, nil
}

func (p *cloudflareProvider) CreateRecord(ctx context.Context, zone string, rec Record) error {
	zid, err := p.zone(ctx, zone)
	if err != nil {
		return err
	}
	ttl := rec.TTL
	if ttl <= 0 {
		ttl = 60
	}
	body := map[string]any{"type": strings.ToUpper(rec.Type), "name": normalizeRecordName(zone, rec.Name), "content": rec.Content, "ttl": ttl}
	u := p.endpoint + "/zones/" + url.PathEscape(zid) + "/dns_records"
	var resp struct {
		Success bool `json:"success"`
	}
	if _, err := doJSONRequest(ctx, p.client, http.MethodPost, u, p.headers(), body, &resp, 0); err != nil {
		return err
	}
	if !resp.Success {
		return errors.New("Cloudflare: création refusée")
	}
	return nil
}

func (p *cloudflareProvider) UpdateRecord(ctx context.Context, zone, id string, rec Record) error {
	zid, err := p.zone(ctx, zone)
	if err != nil {
		return err
	}
	ttl := rec.TTL
	if ttl <= 0 {
		ttl = 60
	}
	body := map[string]any{"type": strings.ToUpper(rec.Type), "name": normalizeRecordName(zone, rec.Name), "content": rec.Content, "ttl": ttl}
	u := p.endpoint + "/zones/" + url.PathEscape(zid) + "/dns_records/" + url.PathEscape(id)
	var resp struct {
		Success bool `json:"success"`
	}
	if _, err := doJSONRequest(ctx, p.client, http.MethodPut, u, p.headers(), body, &resp, 0); err != nil {
		return err
	}
	if !resp.Success {
		return errors.New("Cloudflare: mise à jour refusée")
	}
	return nil
}

func (p *cloudflareProvider) DeleteRecord(ctx context.Context, zone, id string) error {
	zid, err := p.zone(ctx, zone)
	if err != nil {
		return err
	}
	u := p.endpoint + "/zones/" + url.PathEscape(zid) + "/dns_records/" + url.PathEscape(id)
	_, err = doJSONRequest(ctx, p.client, http.MethodDelete, u, p.headers(), nil, nil, 0)
	return err
}

// ---- Hetzner DNS ----

type hetznerProvider struct {
	endpoint string
	token    string
	zoneID   string
	client   *http.Client
}

func newHetznerProvider(cfg ProviderConfig, client *http.Client) (*hetznerProvider, error) {
	endpoint := strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/")
	if endpoint == "" {
		endpoint = "https://dns.hetzner.com/api/v1"
	}
	if err := validateHTTPURL(endpoint); err != nil {
		return nil, err
	}
	token := cfg.Option("apiToken")
	if token == "" {
		return nil, errors.New("Hetzner: apiToken requis")
	}
	return &hetznerProvider{endpoint: endpoint, token: token, zoneID: cfg.Option("zoneId"), client: client}, nil
}

func (p *hetznerProvider) headers() map[string]string {
	return map[string]string{"Auth-API-Token": p.token}
}

func (p *hetznerProvider) zone(ctx context.Context, zone string) (string, error) {
	if p.zoneID != "" {
		return p.zoneID, nil
	}
	var resp struct {
		Zones []struct {
			ID string `json:"id"`
		} `json:"zones"`
	}
	u := p.endpoint + "/zones?name=" + url.QueryEscape(fqdn(zone))
	if _, err := doJSONRequest(ctx, p.client, http.MethodGet, u, p.headers(), nil, &resp, 0); err != nil {
		return "", err
	}
	if len(resp.Zones) == 0 {
		return "", fmt.Errorf("Hetzner: zone %q introuvable", zone)
	}
	p.zoneID = resp.Zones[0].ID
	return p.zoneID, nil
}

func (p *hetznerProvider) ListRecords(ctx context.Context, zone, rtype, name string) ([]Record, error) {
	zid, err := p.zone(ctx, zone)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Records []struct {
			ID    string `json:"id"`
			Type  string `json:"type"`
			Name  string `json:"name"`
			Value string `json:"value"`
			TTL   int    `json:"ttl"`
		} `json:"records"`
	}
	u := p.endpoint + "/records?zone_id=" + url.QueryEscape(zid)
	if _, err := doJSONRequest(ctx, p.client, http.MethodGet, u, p.headers(), nil, &resp, 0); err != nil {
		return nil, err
	}
	wantName := ""
	if name != "" {
		wantName = normalizeRecordName(zone, name)
	}
	out := []Record{}
	for _, r := range resp.Records {
		if rtype != "" && !strings.EqualFold(r.Type, rtype) {
			continue
		}
		full := normalizeRecordName(zone, r.Name)
		if wantName != "" && full != wantName {
			continue
		}
		out = append(out, Record{ID: r.ID, Type: strings.ToUpper(r.Type), Name: full, Content: r.Value, TTL: r.TTL})
	}
	return out, nil
}

func (p *hetznerProvider) CreateRecord(ctx context.Context, zone string, rec Record) error {
	zid, err := p.zone(ctx, zone)
	if err != nil {
		return err
	}
	sub, err := subdomainForZone(zone, rec.Name)
	if err != nil {
		return err
	}
	ttl := rec.TTL
	if ttl <= 0 {
		ttl = 60
	}
	body := map[string]any{"value": rec.Content, "ttl": ttl, "type": strings.ToUpper(rec.Type), "name": sub, "zone_id": zid}
	_, err = doJSONRequest(ctx, p.client, http.MethodPost, p.endpoint+"/records", p.headers(), body, nil, 0)
	return err
}

func (p *hetznerProvider) UpdateRecord(ctx context.Context, zone, id string, rec Record) error {
	zid, err := p.zone(ctx, zone)
	if err != nil {
		return err
	}
	sub, err := subdomainForZone(zone, rec.Name)
	if err != nil {
		return err
	}
	ttl := rec.TTL
	if ttl <= 0 {
		ttl = 60
	}
	body := map[string]any{"value": rec.Content, "ttl": ttl, "type": strings.ToUpper(rec.Type), "name": sub, "zone_id": zid}
	_, err = doJSONRequest(ctx, p.client, http.MethodPut, p.endpoint+"/records/"+url.PathEscape(id), p.headers(), body, nil, 0)
	return err
}

func (p *hetznerProvider) DeleteRecord(ctx context.Context, zone, id string) error {
	_, err := doJSONRequest(ctx, p.client, http.MethodDelete, p.endpoint+"/records/"+url.PathEscape(id), p.headers(), nil, nil, 0)
	return err
}

// ---- DigitalOcean ----

type digitalOceanProvider struct {
	endpoint string
	token    string
	client   *http.Client
}

func newDigitalOceanProvider(cfg ProviderConfig, client *http.Client) (*digitalOceanProvider, error) {
	endpoint := strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/")
	if endpoint == "" {
		endpoint = "https://api.digitalocean.com/v2"
	}
	if err := validateHTTPURL(endpoint); err != nil {
		return nil, err
	}
	token := cfg.Option("token")
	if token == "" {
		return nil, errors.New("DigitalOcean: token requis")
	}
	return &digitalOceanProvider{endpoint: endpoint, token: token, client: client}, nil
}

func (p *digitalOceanProvider) headers() map[string]string {
	return map[string]string{"Authorization": "Bearer " + p.token}
}

func digitalOceanRelative(zone, name string) string {
	zone = fqdn(zone)
	name = fqdn(name)
	if name == zone || name == "" {
		return "@"
	}
	return strings.TrimSuffix(name, "."+zone)
}

func (p *digitalOceanProvider) ListRecords(ctx context.Context, zone, rtype, name string) ([]Record, error) {
	var out []Record
	page := 1
	for {
		q := url.Values{}
		q.Set("per_page", "200")
		q.Set("page", strconv.Itoa(page))
		if rtype != "" {
			q.Set("type", strings.ToUpper(rtype))
		}
		if name != "" {
			q.Set("name", digitalOceanRelative(zone, name))
		}
		var resp struct {
			Records []struct {
				ID   int64  `json:"id"`
				Type string `json:"type"`
				Name string `json:"name"`
				Data string `json:"data"`
				TTL  int    `json:"ttl"`
			} `json:"domain_records"`
			Links struct {
				Pages struct {
					Next string `json:"next"`
				} `json:"pages"`
			} `json:"links"`
		}
		u := p.endpoint + "/domains/" + url.PathEscape(fqdn(zone)) + "/records?" + q.Encode()
		if _, err := doJSONRequest(ctx, p.client, http.MethodGet, u, p.headers(), nil, &resp, 0); err != nil {
			return nil, err
		}
		for _, r := range resp.Records {
			full := normalizeRecordName(zone, r.Name)
			if name != "" && full != normalizeRecordName(zone, name) {
				continue
			}
			out = append(out, Record{ID: strconv.FormatInt(r.ID, 10), Type: strings.ToUpper(r.Type), Name: full, Content: r.Data, TTL: r.TTL})
		}
		if resp.Links.Pages.Next == "" {
			break
		}
		page++
	}
	return out, nil
}

func (p *digitalOceanProvider) CreateRecord(ctx context.Context, zone string, rec Record) error {
	ttl := rec.TTL
	if ttl <= 0 {
		ttl = 60
	}
	body := map[string]any{"type": strings.ToUpper(rec.Type), "name": digitalOceanRelative(zone, rec.Name), "data": rec.Content, "ttl": ttl}
	_, err := doJSONRequest(ctx, p.client, http.MethodPost, p.endpoint+"/domains/"+url.PathEscape(fqdn(zone))+"/records", p.headers(), body, nil, 0)
	return err
}

func (p *digitalOceanProvider) UpdateRecord(ctx context.Context, zone, id string, rec Record) error {
	ttl := rec.TTL
	if ttl <= 0 {
		ttl = 60
	}
	body := map[string]any{"type": strings.ToUpper(rec.Type), "name": digitalOceanRelative(zone, rec.Name), "data": rec.Content, "ttl": ttl}
	_, err := doJSONRequest(ctx, p.client, http.MethodPut, p.endpoint+"/domains/"+url.PathEscape(fqdn(zone))+"/records/"+url.PathEscape(id), p.headers(), body, nil, 0)
	return err
}

func (p *digitalOceanProvider) DeleteRecord(ctx context.Context, zone, id string) error {
	_, err := doJSONRequest(ctx, p.client, http.MethodDelete, p.endpoint+"/domains/"+url.PathEscape(fqdn(zone))+"/records/"+url.PathEscape(id), p.headers(), nil, nil, 0)
	return err
}

// ---- deSEC ----

type deSECProvider struct {
	endpoint string
	token    string
	client   *http.Client
}

func newDeSECProvider(cfg ProviderConfig, client *http.Client) (*deSECProvider, error) {
	endpoint := strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/")
	if endpoint == "" {
		endpoint = "https://desec.io/api/v1"
	}
	if err := validateHTTPURL(endpoint); err != nil {
		return nil, err
	}
	token := cfg.Option("token")
	if token == "" {
		return nil, errors.New("deSEC: token requis")
	}
	return &deSECProvider{endpoint: endpoint, token: token, client: client}, nil
}

func (p *deSECProvider) headers() map[string]string {
	return map[string]string{"Authorization": "Token " + p.token}
}

type deSECRRset struct {
	SubName string   `json:"subname"`
	Type    string   `json:"type"`
	TTL     int      `json:"ttl"`
	Records []string `json:"records"`
}

func (p *deSECProvider) rrsetURL(zone, sub, rtype string) string {
	base := p.endpoint + "/domains/" + url.PathEscape(fqdn(zone)) + "/rrsets/"
	if sub == "" {
		return base + url.PathEscape(strings.ToUpper(rtype)) + "/"
	}
	return base + url.PathEscape(sub) + "/" + url.PathEscape(strings.ToUpper(rtype)) + "/"
}

func deSECID(zone, name, rtype, content string) string {
	zone = fqdn(zone)
	name = fqdn(name)
	sub, _ := subdomainForZone(zone, name)
	return sub + "|" + strings.ToUpper(rtype) + "|" + content
}

func parseDeSECID(zone, id string) (sub, rtype, content string) {
	parts := strings.SplitN(id, "|", 3)
	if len(parts) != 3 {
		return "", "", ""
	}
	return parts[0], parts[1], parts[2]
}

func (p *deSECProvider) listRRsets(ctx context.Context, zone string) ([]deSECRRset, error) {
	var out []deSECRRset
	u := p.endpoint + "/domains/" + url.PathEscape(fqdn(zone)) + "/rrsets/"
	if _, err := doJSONRequest(ctx, p.client, http.MethodGet, u, p.headers(), nil, &out, 0); err != nil {
		return nil, err
	}
	return out, nil
}

func (p *deSECProvider) ListRecords(ctx context.Context, zone, rtype, name string) ([]Record, error) {
	sets, err := p.listRRsets(ctx, zone)
	if err != nil {
		return nil, err
	}
	wantName := ""
	if name != "" {
		wantName = normalizeRecordName(zone, name)
	}
	out := []Record{}
	for _, set := range sets {
		if rtype != "" && !strings.EqualFold(set.Type, rtype) {
			continue
		}
		full := normalizeRecordName(zone, set.SubName)
		if wantName != "" && full != wantName {
			continue
		}
		for _, content := range set.Records {
			out = append(out, Record{ID: deSECID(zone, full, set.Type, content), Type: strings.ToUpper(set.Type), Name: full, Content: content, TTL: set.TTL})
		}
	}
	return out, nil
}

func (p *deSECProvider) putRRset(ctx context.Context, zone, sub, rtype string, ttl int, contents []string) error {
	if ttl <= 0 {
		ttl = 60
	}
	body := map[string]any{"ttl": ttl, "records": contents}
	_, err := doJSONRequest(ctx, p.client, http.MethodPut, p.rrsetURL(zone, sub, rtype), p.headers(), body, nil, 0)
	return err
}

func (p *deSECProvider) CreateRecord(ctx context.Context, zone string, rec Record) error {
	sub, err := subdomainForZone(zone, rec.Name)
	if err != nil {
		return err
	}
	existing, err := p.ListRecords(ctx, zone, rec.Type, rec.Name)
	if err != nil {
		return err
	}
	contents := []string{rec.Content}
	for _, r := range existing {
		if normalizeTXT(r.Content) != normalizeTXT(rec.Content) {
			contents = append(contents, r.Content)
		}
	}
	return p.putRRset(ctx, zone, sub, rec.Type, rec.TTL, contents)
}

func (p *deSECProvider) UpdateRecord(ctx context.Context, zone, id string, rec Record) error {
	oldSub, oldType, oldContent := parseDeSECID(zone, id)
	if oldSub == "" || oldType == "" {
		return errors.New("identifiant deSEC invalide")
	}
	existing, err := p.ListRecords(ctx, zone, oldType, oldSub)
	if err != nil {
		return err
	}
	var contents []string
	newSub, _ := subdomainForZone(zone, rec.Name)
	contents = append(contents, rec.Content)
	for _, r := range existing {
		if normalizeTXT(r.Content) == normalizeTXT(oldContent) {
			continue
		}
		if normalizeTXT(r.Content) != normalizeTXT(rec.Content) {
			contents = append(contents, r.Content)
		}
	}
	if oldSub != newSub || !strings.EqualFold(oldType, rec.Type) {
		if err := p.deleteRRsetValue(ctx, zone, oldSub, oldType, oldContent); err != nil {
			return err
		}
	}
	return p.putRRset(ctx, zone, newSub, rec.Type, rec.TTL, contents)
}

func (p *deSECProvider) deleteRRsetValue(ctx context.Context, zone, sub, rtype, content string) error {
	existing, err := p.ListRecords(ctx, zone, rtype, sub)
	if err != nil {
		return err
	}
	remaining := []string{}
	for _, r := range existing {
		if normalizeTXT(r.Content) != normalizeTXT(content) {
			remaining = append(remaining, r.Content)
		}
	}
	if len(remaining) == 0 {
		_, err = doJSONRequest(ctx, p.client, http.MethodDelete, p.rrsetURL(zone, sub, rtype), p.headers(), nil, nil, 0)
		return err
	}
	return p.putRRset(ctx, zone, sub, rtype, 60, remaining)
}

func (p *deSECProvider) DeleteRecord(ctx context.Context, zone, id string) error {
	sub, rtype, content := parseDeSECID(zone, id)
	if sub == "" || rtype == "" {
		return errors.New("identifiant deSEC invalide")
	}
	return p.deleteRRsetValue(ctx, zone, sub, rtype, content)
}

// ---- DynDNS2 / generic HTTP dynamic DNS ----

type dynDNS2Provider struct {
	endpoint      string
	hostname      string
	username      string
	pass          string
	tok           string
	template      string
	successPrefix []string
	ipv6Param     string
	client        *http.Client
	preset        string
}

func isDynDNSPreset(name string) bool {
	switch strings.ToLower(name) {
	case "duckdns", "dynv6", "dynu", "noip", "no-ip", "freedns", "afraid":
		return true
	}
	return false
}

func buildDynDNS2Provider(cfg ProviderConfig) (Updater, error) {
	p := &dynDNS2Provider{
		endpoint: strings.TrimSpace(cfg.Endpoint), hostname: configHostname(cfg),
		username: cfg.Option("username"), pass: cfg.Option("password"), tok: cfg.Option("token"),
		template: cfg.Option("queryTemplate"), client: &http.Client{Timeout: 10 * time.Second},
		preset: strings.ToLower(strings.TrimSpace(cfg.Provider)),
	}
	if prefixes := cfg.Option("successPrefixes"); prefixes != "" {
		for _, s := range strings.Split(prefixes, ",") {
			if s = strings.TrimSpace(s); s != "" {
				p.successPrefix = append(p.successPrefix, strings.ToLower(s))
			}
		}
	}
	if p.endpoint == "" {
		switch p.preset {
		case "duckdns":
			p.endpoint = "https://www.duckdns.org/update"
		case "dynv6":
			p.endpoint = "https://dynv6.com/api/update"
		case "dynu":
			p.endpoint = "https://api.dynu.com/nic/update"
		case "noip", "no-ip":
			p.endpoint = "https://dynupdate.no-ip.com/nic/update"
		case "freedns", "afraid":
			p.endpoint = "https://freedns.afraid.org/dynamic/update.php"
		case "ovh-dynhost":
			p.endpoint = DefaultOVHDynHostEndpoint
		default:
			return nil, errors.New("DynDNS2: endpoint requis")
		}
	}
	if err := validateHTTPURL(p.endpoint); err != nil {
		return nil, err
	}
	if p.hostname == "" && p.preset != "duckdns" {
		return nil, errors.New("DynDNS2: hostname requis")
	}
	if p.preset == "duckdns" && p.tok == "" {
		return nil, errors.New("DuckDNS: token requis")
	}
	if (p.preset == "dynv6" || p.preset == "dynu" || p.preset == "noip" || p.preset == "no-ip") && p.tok == "" && (p.username == "" || p.pass == "") {
		// Dynu accepts user/password query; noip requires Basic auth.
		return nil, errors.New("DynDNS2: token ou username/password requis")
	}
	if p.preset == "ovh-dynhost" && (p.username == "" || p.pass == "") {
		return nil, errors.New("OVH DynHost: username et password requis")
	}
	if len(p.successPrefix) == 0 {
		switch p.preset {
		case "duckdns":
			p.successPrefix = []string{"ok"}
		case "dynv6":
			p.successPrefix = []string{"addresses updated", "unchanged", "updated"}
		case "freedns", "afraid":
			p.successPrefix = []string{"updated", "no change", "has not changed"}
		default:
			p.successPrefix = []string{"good", "nochg"}
		}
	}
	return p, nil
}

func configHostname(cfg ProviderConfig) string {
	host := strings.TrimSpace(cfg.Hostname)
	if host == "" {
		host = cfg.Option("hostname")
	}
	return strings.TrimSuffix(strings.ToLower(host), ".")
}

func (p *dynDNS2Provider) Update(ctx context.Context, hostname string, ip net.IP) error {
	if hostname == "" {
		hostname = p.hostname
	}
	hostname = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(hostname)), ".")
	if hostname == "" {
		return errors.New("DynDNS2: hostname requis")
	}
	if ip == nil || !validPublicIP(ip) {
		return errors.New("IP publique invalide")
	}
	isV6 := ip.To4() == nil
	u, err := url.Parse(p.endpoint)
	if err != nil {
		return err
	}
	if p.preset == "duckdns" {
		sub := strings.TrimSuffix(hostname, ".duckdns.org")
		q := u.Query()
		q.Set("domains", sub)
		q.Set("token", p.tok)
		if isV6 {
			q.Set("ipv6", ip.String())
		} else {
			q.Set("ip", ip.String())
		}
		u.RawQuery = q.Encode()
	} else if p.template != "" {
		expanded := p.template
		replacements := map[string]string{
			"{hostname}": url.QueryEscape(hostname), "{host}": url.QueryEscape(hostname),
			"{ip}": url.QueryEscape(ip.String()), "{ipv4}": url.QueryEscape(ip.String()), "{ipv6}": url.QueryEscape(ip.String()),
			"{token}": url.QueryEscape(p.tok),
		}
		for k, v := range replacements {
			expanded = strings.ReplaceAll(expanded, k, v)
		}
		u.RawQuery = expanded
	} else if p.preset == "dynv6" {
		q := u.Query()
		q.Set("hostname", hostname)
		q.Set("token", p.tok)
		if isV6 {
			q.Set("ipv6", ip.String())
		} else {
			q.Set("ipv4", ip.String())
		}
		u.RawQuery = q.Encode()
	} else if p.preset == "ovh-dynhost" {
		q := u.Query()
		q.Set("system", "dyndns")
		q.Set("hostname", hostname)
		q.Set("myip", ip.String())
		u.RawQuery = q.Encode()
	} else if p.preset == "freedns" || p.preset == "afraid" {
		if p.tok != "" {
			u.RawQuery = p.tok
		} else {
			q := u.Query()
			q.Set("hostname", hostname)
			q.Set("myip", ip.String())
			u.RawQuery = q.Encode()
		}
	} else {
		q := u.Query()
		q.Set("system", "dyndns")
		q.Set("hostname", hostname)
		q.Set("myip", ip.String())
		if p.preset == "dynu" && p.tok == "" {
			q.Set("username", p.username)
			q.Set("password", p.pass)
		}
		if q.Get("system") == "" {
			q.Set("system", "dyndns")
		}
		u.RawQuery = q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "minicloud-ddns/1")
	if p.username != "" && p.pass != "" && p.preset != "dynu" && p.preset != "duckdns" && p.preset != "freedns" && p.preset != "afraid" {
		req.SetBasicAuth(p.username, p.pass)
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("DynDNS2 HTTP %d", resp.StatusCode)
	}
	body := strings.ToLower(strings.TrimSpace(string(raw)))
	if body == "" {
		return errors.New("réponse DynDNS2 vide")
	}
	for _, prefix := range p.successPrefix {
		if strings.HasPrefix(body, prefix) {
			return nil
		}
	}
	code := strings.Fields(body)[0]
	if len(code) > 64 {
		code = code[:64]
	}
	return fmt.Errorf("DynDNS2 refusé: %s", code)
}
