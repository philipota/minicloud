package dnsserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strings"

	"github.com/miekg/dns"
	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/internal/store"
)

type Handler struct {
	store *store.Store
}

func New(st *store.Store) *Handler { return &Handler{store: st} }

func (h *Handler) zones(ctx context.Context) []domain.Resource {
	zones, err := h.store.ListResourcesByProviderType(ctx, "network", "dns-zone")
	if err != nil {
		return nil
	}
	return zones
}

func normalizeName(n string) string {
	return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(n), "."))
}

func (h *Handler) ServeDNS(w dns.ResponseWriter, r *dns.Msg) {
	msg := new(dns.Msg)
	msg.SetReply(r)
	msg.Authoritative = true
	if len(r.Question) == 0 {
		_ = w.WriteMsg(msg)
		return
	}
	q := r.Question[0]
	qname := normalizeName(q.Name)
	qtype := dns.TypeToString[q.Qtype]
	var match *domain.Resource
	var zoneName string
	for _, z := range h.zones(context.Background()) {
		var spec struct {
			Domain string `json:"domain"`
		}
		_ = jsonUnmarshal(z.Spec, &spec)
		name := normalizeName(spec.Domain)
		if name == "" {
			continue
		}
		if qname == name || strings.HasSuffix(qname, "."+name) {
			if match == nil || len(name) > len(zoneName) {
				zz := z
				match = &zz
				zoneName = name
			}
		}
	}
	if match == nil {
		msg.SetRcode(r, dns.RcodeNameError)
		_ = w.WriteMsg(msg)
		return
	}
	rel := "@"
	if qname != zoneName {
		rel = strings.TrimSuffix(qname, "."+zoneName)
	}
	records, _ := match.Outputs["records"].(map[string]any)
	key := rel + "/" + qtype
	if entry, ok := records[key].(map[string]any); ok {
		name, _ := entry["name"].(string)
		rtype, _ := entry["type"].(string)
		value, _ := entry["value"].(string)
		ttl := uint32(300)
		if v, ok := entry["ttl"].(float64); ok && v > 0 {
			ttl = uint32(v)
		}
		fqdn := zoneName + "."
		if rel != "@" {
			fqdn = rel + "." + zoneName + "."
		}
		_ = name
		if rr, err := dns.NewRR(fmt.Sprintf("%s %d IN %s %s", fqdn, ttl, strings.ToUpper(rtype), value)); err == nil {
			msg.Answer = append(msg.Answer, rr)
		}
	} else if qtype == "NS" && rel == "@" {
		nsRaw, _ := match.Outputs["nameServers"].([]any)
		for _, v := range nsRaw {
			if host, ok := v.(string); ok {
				if rr, err := dns.NewRR(fmt.Sprintf("%s. 300 IN NS %s.", zoneName, strings.TrimSuffix(host, "."))); err == nil {
					msg.Answer = append(msg.Answer, rr)
				}
			}
		}
	}
	_ = w.WriteMsg(msg)
}

func (h *Handler) Run(ctx context.Context, addr string) error {
	if addr == "" {
		addr = ":53"
	}
	pc, err := net.ListenPacket("udp", addr)
	if err != nil {
		return err
	}
	srv := &dns.Server{PacketConn: pc, Handler: h}
	go func() { <-ctx.Done(); _ = srv.Shutdown() }()
	return srv.ActivateAndServe()
}

// jsonUnmarshal is a tiny local wrapper to keep imports explicit.
func jsonUnmarshal(data []byte, out any) error { return json.Unmarshal(data, out) }
