package dnsserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"sync"

	"github.com/miekg/dns"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

type Options struct {
	PublicIP string
}

type Handler struct {
	store    *store.Store
	mu       sync.RWMutex
	publicIP net.IP
}

func New(st *store.Store) *Handler { return NewWithOptions(st, Options{}) }

func NewWithOptions(st *store.Store, opts Options) *Handler {
	h := &Handler{store: st}
	if ip := net.ParseIP(strings.TrimSpace(opts.PublicIP)); ip != nil {
		h.publicIP = ip
	}
	return h
}

// SetPublicIP updates the dynamic public IP atomically. It is called by the
// DDNS service when the host's public address changes.
func (h *Handler) SetPublicIP(ip net.IP) {
	if ip == nil {
		return
	}
	h.mu.Lock()
	h.publicIP = append(net.IP(nil), ip...)
	h.mu.Unlock()
}

// PublicIP returns a copy of the current dynamic public IP.
func (h *Handler) PublicIP() net.IP {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.publicIP == nil {
		return nil
	}
	return append(net.IP(nil), h.publicIP...)
}

func (h *Handler) zones(ctx context.Context) []domain.Resource {
	if h.store == nil {
		return nil
	}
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
	} else if publicIP := h.PublicIP(); publicIP != nil && (qtype == "A" || qtype == "AAAA") && h.dynamicHost(context.Background(), qname, qtype, publicIP) {
		fqdn := qname + "."
		if rr, err := dns.NewRR(fmt.Sprintf("%s 300 IN %s %s", fqdn, qtype, publicIP.String())); err == nil {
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

func (h *Handler) dynamicHost(ctx context.Context, qname, qtype string, publicIP net.IP) bool {
	if h.store == nil || publicIP == nil {
		return false
	}
	if qtype == "A" && publicIP.To4() == nil {
		return false
	}
	if qtype == "AAAA" && publicIP.To4() != nil {
		return false
	}
	resources, err := h.store.ListResources(ctx, "", "", "")
	if err != nil {
		return false
	}
	for _, r := range resources {
		var spec struct {
			Exposure string `json:"exposure"`
			Host     string `json:"host"`
		}
		_ = json.Unmarshal(r.Spec, &spec)
		if !strings.EqualFold(strings.TrimSpace(spec.Exposure), "public") {
			continue
		}
		if normalizeName(spec.Host) == qname {
			return true
		}
	}
	return false
}

func (h *Handler) Run(ctx context.Context, addr string) error {
	if addr == "" {
		addr = ":53"
	}
	pc, err := net.ListenPacket("udp", addr)
	if err != nil {
		return err
	}
	udpSrv := &dns.Server{PacketConn: pc, Handler: h}
	ln, tcpErr := net.Listen("tcp", addr)
	var tcpSrv *dns.Server
	if tcpErr == nil {
		tcpSrv = &dns.Server{Listener: ln, Handler: h}
	} else {
		// UDP remains usable when TCP cannot bind the same address.
		tcpSrv = nil
	}
	go func() {
		<-ctx.Done()
		_ = udpSrv.Shutdown()
		if tcpSrv != nil {
			_ = tcpSrv.Shutdown()
		}
	}()
	errCh := make(chan error, 2)
	go func() { errCh <- udpSrv.ActivateAndServe() }()
	if tcpSrv != nil {
		go func() { errCh <- tcpSrv.ActivateAndServe() }()
	}
	err = <-errCh
	if err != nil && !strings.Contains(err.Error(), "server closed") {
		return err
	}
	return nil
}

// jsonUnmarshal is a tiny local wrapper to keep imports explicit.
func jsonUnmarshal(data []byte, out any) error { return json.Unmarshal(data, out) }
