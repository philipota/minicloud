package main

import (
	"fmt"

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
}

// hostTransport returns the host transport, constructing it lazily on demand
// when the provider was configured with an explicit `endpoint` plus a `host`
// block (the endpoint path never dials the host during Configure). This keeps
// host resources usable in mixed endpoint+host configurations without an eager
// SSH dial.
func (m *providerMeta) hostTransport() (host.Transport, error) {
	if m.host != nil {
		return m.host, nil
	}
	if m.hostConfig == nil {
		return nil, fmt.Errorf("host transport not configured: set the provider `host` block")
	}
	return newHostTransport(m.hostConfig)
}
