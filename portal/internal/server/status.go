package server

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/philipota/arp-homelab/portal/internal/catalog"
)

type StatusResult struct {
	ID         string    `json:"id"`
	Status     string    `json:"status"`
	HTTPStatus int       `json:"http_status,omitempty"`
	LatencyMS  int64     `json:"latency_ms"`
	CheckedAt  time.Time `json:"checked_at"`
	Error      string    `json:"error,omitempty"`
}

type statusSnapshot struct {
	CheckedAt time.Time               `json:"checked_at"`
	Items     []StatusResult          `json:"items"`
	ByID      map[string]StatusResult `json:"-"`
}

type statusProvider struct {
	store    *catalog.Store
	client   *http.Client
	cacheTTL time.Duration
	timeout  time.Duration
	mu       sync.Mutex
	cached   *statusSnapshot
}

func newStatusProvider(store *catalog.Store, caFile string, timeout, cacheTTL time.Duration) (*statusProvider, error) {
	client, err := newHTTPClient(caFile, timeout)
	if err != nil {
		return nil, err
	}
	client.Timeout = timeout
	client.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return &statusProvider{store: store, client: client, cacheTTL: cacheTTL, timeout: timeout}, nil
}

func (p *statusProvider) snapshot(ctx context.Context, refresh bool) statusSnapshot {
	p.mu.Lock()
	if !refresh && p.cached != nil && time.Since(p.cached.CheckedAt) < p.cacheTTL {
		cp := *p.cached
		p.mu.Unlock()
		return cp
	}
	p.mu.Unlock()

	services, _ := p.store.List(catalog.ListFilter{})
	results := make([]StatusResult, len(services))
	now := time.Now().UTC()
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i, svc := range services {
		if strings.TrimSpace(svc.HealthURL) == "" {
			results[i] = StatusResult{ID: svc.ID, Status: "unknown", CheckedAt: now}
			continue
		}
		wg.Add(1)
		go func(i int, svc catalog.Service) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			results[i] = p.probeOne(ctx, svc.ID, svc.HealthURL)
		}(i, svc)
	}
	wg.Wait()
	snap := statusSnapshot{CheckedAt: now, Items: results, ByID: make(map[string]StatusResult, len(results))}
	for _, item := range results {
		snap.ByID[item.ID] = item
	}
	p.mu.Lock()
	p.cached = &snap
	p.mu.Unlock()
	return snap
}

func (p *statusProvider) probeOne(parent context.Context, id, rawURL string) StatusResult {
	start := time.Now()
	res := StatusResult{ID: id, Status: "down", CheckedAt: start.UTC()}
	ctx, cancel := context.WithTimeout(parent, p.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		res.Error = "URL invalide"
		return res
	}
	req.Header.Set("User-Agent", "arp-homelab-portal/1")
	resp, err := p.client.Do(req)
	if err != nil {
		res.Error = "injoignable"
		res.LatencyMS = time.Since(start).Milliseconds()
		return res
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 2048))
	res.HTTPStatus = resp.StatusCode
	res.LatencyMS = time.Since(start).Milliseconds()
	if resp.StatusCode >= 200 && resp.StatusCode < 400 {
		res.Status = "up"
	}
	return res
}
