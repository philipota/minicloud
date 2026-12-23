package ddns

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/miekg/dns"
)

type rfc2136Provider struct {
	server    string
	keyName   string
	algorithm string
	secret    string
}

type rfc2136RecordID struct {
	Name    string `json:"n"`
	Type    string `json:"t"`
	Content string `json:"c"`
}

func newRFC2136Provider(cfg ProviderConfig) (*rfc2136Provider, error) {
	server := cfg.Option("server")
	if server == "" {
		return nil, errors.New("RFC2136: server requis")
	}
	if _, _, err := net.SplitHostPort(server); err != nil {
		server = net.JoinHostPort(server, "53")
	}
	keyName := strings.TrimSpace(cfg.Option("keyName"))
	secret := strings.TrimSpace(cfg.Option("secret"))
	if keyName == "" || secret == "" {
		return nil, errors.New("RFC2136: keyName et secret TSIG requis")
	}
	if _, err := base64.StdEncoding.DecodeString(secret); err != nil {
		return nil, errors.New("RFC2136: secret TSIG base64 invalide")
	}
	alg := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(cfg.Option("algorithm")), "."))
	if alg == "" {
		alg = "hmac-sha256"
	}
	alg = alg + "."
	switch alg {
	case dns.HmacSHA1, dns.HmacSHA224, dns.HmacSHA256, dns.HmacSHA384, dns.HmacSHA512:
	default:
		return nil, fmt.Errorf("RFC2136: algorithme TSIG non supporté: %s", alg)
	}
	return &rfc2136Provider{
		server: server, keyName: dns.Fqdn(strings.ToLower(keyName)), algorithm: alg, secret: secret,
	}, nil
}

func encodeRFC2136ID(name, rtype, content string) string {
	raw, _ := json.Marshal(rfc2136RecordID{Name: fqdn(name), Type: strings.ToUpper(rtype), Content: content})
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeRFC2136ID(id string) (rfc2136RecordID, error) {
	raw, err := base64.RawURLEncoding.DecodeString(id)
	if err != nil {
		return rfc2136RecordID{}, errors.New("identifiant RFC2136 invalide")
	}
	var out rfc2136RecordID
	if err := json.Unmarshal(raw, &out); err != nil {
		return rfc2136RecordID{}, errors.New("identifiant RFC2136 invalide")
	}
	return out, nil
}

func buildUpdateRR(name, rtype, content string, ttl uint32) (dns.RR, error) {
	name = dns.Fqdn(fqdn(name))
	rtype = strings.ToUpper(strings.TrimSpace(rtype))
	value := content
	if rtype == "TXT" {
		value = strconv.Quote(content)
	}
	rr, err := dns.NewRR(fmt.Sprintf("%s %d IN %s %s", name, ttl, rtype, value))
	if err != nil {
		return nil, fmt.Errorf("enregistrement DNS invalide: %w", err)
	}
	return rr, nil
}

func (p *rfc2136Provider) exchange(ctx context.Context, msg *dns.Msg, tsig bool) (*dns.Msg, error) {
	client := &dns.Client{Net: "tcp", Timeout: 10 * time.Second}
	if tsig {
		msg.SetTsig(p.keyName, p.algorithm, 300, time.Now().Unix())
		client.TsigSecret = map[string]string{p.keyName: p.secret}
	}
	resp, _, err := client.ExchangeContext(ctx, msg, p.server)
	if err != nil {
		return nil, err
	}
	if resp == nil {
		return nil, errors.New("réponse DNS vide")
	}
	if resp.Rcode != dns.RcodeSuccess {
		return nil, fmt.Errorf("DNS UPDATE refusé: %s", dns.RcodeToString[resp.Rcode])
	}
	return resp, nil
}

func (p *rfc2136Provider) ListRecords(ctx context.Context, zone, rtype, name string) ([]Record, error) {
	if strings.TrimSpace(name) == "" {
		return nil, errors.New("RFC2136: nom requis pour lister les enregistrements")
	}
	qtype, ok := dns.StringToType[strings.ToUpper(strings.TrimSpace(rtype))]
	if !ok || rtype == "" {
		return nil, errors.New("RFC2136: type requis pour lister les enregistrements")
	}
	full := dns.Fqdn(normalizeRecordName(zone, name))
	m := new(dns.Msg)
	m.SetQuestion(full, qtype)
	resp, err := p.exchange(ctx, m, false)
	if err != nil {
		return nil, err
	}
	out := []Record{}
	for _, rr := range resp.Answer {
		if fqdn(rr.Header().Name) != fqdn(full) || rr.Header().Rrtype != qtype {
			continue
		}
		switch v := rr.(type) {
		case *dns.A:
			out = append(out, Record{ID: encodeRFC2136ID(full, "A", v.A.String()), Type: "A", Name: fqdn(full), Content: v.A.String(), TTL: int(rr.Header().Ttl)})
		case *dns.AAAA:
			out = append(out, Record{ID: encodeRFC2136ID(full, "AAAA", v.AAAA.String()), Type: "AAAA", Name: fqdn(full), Content: v.AAAA.String(), TTL: int(rr.Header().Ttl)})
		case *dns.TXT:
			content := strings.Join(v.Txt, "")
			out = append(out, Record{ID: encodeRFC2136ID(full, "TXT", content), Type: "TXT", Name: fqdn(full), Content: content, TTL: int(rr.Header().Ttl)})
		case *dns.CNAME:
			out = append(out, Record{ID: encodeRFC2136ID(full, "CNAME", v.Target), Type: "CNAME", Name: fqdn(full), Content: v.Target, TTL: int(rr.Header().Ttl)})
		}
	}
	return out, nil
}

func (p *rfc2136Provider) CreateRecord(ctx context.Context, zone string, rec Record) error {
	ttl := uint32(rec.TTL)
	if ttl == 0 {
		ttl = 60
	}
	rr, err := buildUpdateRR(rec.Name, rec.Type, rec.Content, ttl)
	if err != nil {
		return err
	}
	m := new(dns.Msg)
	m.SetUpdate(dns.Fqdn(fqdn(zone)))
	m.Ns = append(m.Ns, rr)
	_, err = p.exchange(ctx, m, true)
	return err
}

func (p *rfc2136Provider) UpdateRecord(ctx context.Context, zone, id string, rec Record) error {
	old, err := decodeRFC2136ID(id)
	if err != nil {
		return err
	}
	ttl := uint32(rec.TTL)
	if ttl == 0 {
		ttl = 60
	}
	delRR, err := buildUpdateRR(old.Name, old.Type, old.Content, 0)
	if err != nil {
		return err
	}
	delRR.Header().Class = dns.ClassNONE
	delRR.Header().Ttl = 0
	addRR, err := buildUpdateRR(rec.Name, rec.Type, rec.Content, ttl)
	if err != nil {
		return err
	}
	m := new(dns.Msg)
	m.SetUpdate(dns.Fqdn(fqdn(zone)))
	m.Ns = append(m.Ns, delRR, addRR)
	_, err = p.exchange(ctx, m, true)
	return err
}

func (p *rfc2136Provider) DeleteRecord(ctx context.Context, zone, id string) error {
	old, err := decodeRFC2136ID(id)
	if err != nil {
		return err
	}
	delRR, err := buildUpdateRR(old.Name, old.Type, old.Content, 0)
	if err != nil {
		return err
	}
	delRR.Header().Class = dns.ClassNONE
	delRR.Header().Ttl = 0
	m := new(dns.Msg)
	m.SetUpdate(dns.Fqdn(fqdn(zone)))
	m.Ns = append(m.Ns, delRR)
	_, err = p.exchange(ctx, m, true)
	return err
}

var _ RecordProvider = (*rfc2136Provider)(nil)
