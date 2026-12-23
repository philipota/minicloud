package main

import (
	"fmt"
	"sync"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/philipota/minicloud/internal/host"
)

// providerMeta is the object returned by configureProvider and threaded
// through every resource and data source callback via `meta`.
type providerMeta struct {
	client *Client
	tenant string

	// host is the eagerly created host transport (nil when an explicit API
	// endpoint is configured). Host resources delegate lifecycle operations
	// to it.
	host           host.Transport
	hostConfig     *hostConfig
	hostPrefix     string
	hostStateDir   string
	hostSystemdDir string

	// lazyHost caches the host transport constructed on first use in a mixed
	// endpoint+host configuration, so repeated callbacks share one connection
	// instead of leaking a fresh connection per callback.
	hostOnce    sync.Once
	lazyHost    host.Transport
	lazyHostErr error
}

// requireAPIClient returns a diagnostic error when the provider has no API
// client (a host-only configuration). API resources and data sources require
// platform credentials; failing with a clear diagnostic beats a nil-pointer
// panic on the first client call.
func (m *providerMeta) requireAPIClient() diag.Diagnostics {
	if m.client == nil {
		return diag.Errorf("API resources require platform credentials: configure `endpoint` (with token or client_id/client_secret) or run `minicloud_host_setup` first so the provider can discover them")
	}
	return nil
}

// hostTransport returns the host transport, constructing it lazily on demand
// when the provider was configured with an explicit `endpoint` plus a `host`
// block (the endpoint path never dials the host during Configure). The lazy
// transport is cached so repeated callbacks share one connection rather than
// leaking a fresh connection per callback.
func (m *providerMeta) hostTransport() (host.Transport, error) {
	if m.host != nil {
		return m.host, nil
	}
	if m.hostConfig == nil {
		return nil, fmt.Errorf("host transport not configured: set the provider `host` block")
	}
	m.hostOnce.Do(func() {
		m.lazyHost, m.lazyHostErr = newHostTransport(m.hostConfig)
	})
	return m.lazyHost, m.lazyHostErr
}
