package main

import "github.com/philipota/minicloud/internal/host"

// providerMeta is the object returned by configureProvider and threaded
// through every resource and data source callback via `meta`.
type providerMeta struct {
	client *Client
	tenant string

	// host is the configured host transport (nil when only an API endpoint is
	// configured). Host resources delegate lifecycle operations to it.
	host           host.Transport
	hostPrefix     string
	hostStateDir   string
	hostSystemdDir string
}
