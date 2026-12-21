package proxyguard

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Allowlist restricts an internal SSO proxy to requests originating from the
// configured source hosts/IPs (typically the internal TLS gateway). Empty
// source disables the check (used by unit tests and local development).
type Allowlist struct {
	hosts []string

	mu    sync.Mutex
	cache map[string]cacheEntry
}

type cacheEntry struct {
	ips     []net.IP
	expires time.Time
}

func New(source string) *Allowlist {
	hosts := make([]string, 0)
	for _, raw := range strings.Split(source, ",") {
		if host := strings.TrimSpace(raw); host != "" {
			hosts = append(hosts, host)
		}
	}
	return &Allowlist{hosts: hosts, cache: make(map[string]cacheEntry)}
}

func remoteIP(r *http.Request) net.IP {
	raw := strings.TrimSpace(r.RemoteAddr)
	if host, _, err := net.SplitHostPort(raw); err == nil {
		raw = host
	}
	raw = strings.Trim(raw, "[]")
	return net.ParseIP(raw)
}

func (a *Allowlist) resolved(host string, now time.Time) []net.IP {
	if ip := net.ParseIP(host); ip != nil {
		return []net.IP{ip}
	}
	a.mu.Lock()
	if entry, ok := a.cache[host]; ok && now.Before(entry.expires) {
		a.mu.Unlock()
		return entry.ips
	}
	a.mu.Unlock()
	addresses, err := net.LookupHost(host)
	var ips []net.IP
	if err == nil {
		for _, address := range addresses {
			if ip := net.ParseIP(address); ip != nil {
				ips = append(ips, ip)
			}
		}
	}
	a.mu.Lock()
	a.cache[host] = cacheEntry{ips: ips, expires: now.Add(30 * time.Second)}
	a.mu.Unlock()
	return ips
}

func (a *Allowlist) Allow(r *http.Request) bool {
	if a == nil || len(a.hosts) == 0 {
		return true
	}
	ip := remoteIP(r)
	if ip == nil {
		return false
	}
	now := time.Now()
	for _, host := range a.hosts {
		for _, allowed := range a.resolved(host, now) {
			if allowed.Equal(ip) {
				return true
			}
		}
	}
	return false
}
