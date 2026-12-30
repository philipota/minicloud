package vpnbackend

import (
	"context"
	"math"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const vpnActiveHandshakeWindow = 3 * time.Minute

var pingTimeRE = regexp.MustCompile(`time[=<]([0-9]+(?:\.[0-9]+)?)\s*ms`)

type peerRuntimeStatus struct {
	Active                  bool
	Status                  string
	LatestHandshakeAt       *time.Time
	LastHandshakeAgeSeconds *int64
	Endpoint                string
	UploadBytes             uint64
	DownloadBytes           uint64
	UploadRateBps           uint64
	DownloadRateBps         uint64
	PingMs                  *float64
}

type peerRateSample struct {
	at      time.Time
	rxBytes uint64
	txBytes uint64
}

type wireGuardPeerDump struct {
	endpoint        string
	latestHandshake int64
	rxBytes         uint64
	txBytes         uint64
}

func parseWireGuardDump(raw []byte) map[string]wireGuardPeerDump {
	out := map[string]wireGuardPeerDump{}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	for i, line := range lines {
		if i == 0 || strings.TrimSpace(line) == "" {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) < 8 {
			fields = strings.Fields(line)
		}
		if len(fields) < 8 {
			continue
		}
		key := strings.TrimSpace(fields[0])
		if key == "" {
			continue
		}
		endpoint := strings.TrimSpace(fields[2])
		if endpoint == "(none)" || endpoint == "(off)" {
			endpoint = ""
		}
		handshake, _ := strconv.ParseInt(strings.TrimSpace(fields[4]), 10, 64)
		rx, _ := strconv.ParseUint(strings.TrimSpace(fields[5]), 10, 64)
		tx, _ := strconv.ParseUint(strings.TrimSpace(fields[6]), 10, 64)
		out[key] = wireGuardPeerDump{endpoint: endpoint, latestHandshake: handshake, rxBytes: rx, txBytes: tx}
	}
	return out
}

func (b *Backend) peerRuntimeStatuses(ctx context.Context, peers []Peer) map[string]peerRuntimeStatus {
	out := map[string]peerRuntimeStatus{}
	if len(peers) == 0 {
		return out
	}
	raw, err := b.run(ctx, "wg", "show", b.cfg.Interface, "dump")
	if err != nil {
		return out
	}
	dump := parseWireGuardDump(raw)
	now := b.now()
	b.mu.Lock()
	if b.rateSamples == nil {
		b.rateSamples = map[string]peerRateSample{}
	}
	for _, peer := range peers {
		runtime, ok := dump[peer.PublicKey]
		if !ok {
			continue
		}
		status := peerRuntimeStatus{Status: "never"}
		// WireGuard may record endpoint/counters from failed handshake attempts
		// while latest-handshake stays at zero. Only report traffic, endpoint and
		// rates once a real handshake succeeded, otherwise the UI would show
		// usage for a peer that never connected.
		if runtime.latestHandshake <= 0 {
			delete(b.rateSamples, peer.PublicKey)
			out[peer.PublicKey] = status
			continue
		}
		status.Endpoint = runtime.endpoint
		status.UploadBytes = runtime.rxBytes
		status.DownloadBytes = runtime.txBytes
		handshake := time.Unix(runtime.latestHandshake, 0).UTC()
		status.LatestHandshakeAt = &handshake
		age := int64(now.Sub(handshake) / time.Second)
		if age < 0 {
			age = 0
		}
		status.LastHandshakeAgeSeconds = &age
		if now.Sub(handshake) <= vpnActiveHandshakeWindow {
			status.Active = true
			status.Status = "active"
		} else {
			status.Status = "idle"
		}
		if previous, ok := b.rateSamples[peer.PublicKey]; ok && now.After(previous.at) {
			seconds := now.Sub(previous.at).Seconds()
			if runtime.rxBytes >= previous.rxBytes {
				status.UploadRateBps = uint64(math.Round(float64(runtime.rxBytes-previous.rxBytes) * 8 / seconds))
			}
			if runtime.txBytes >= previous.txBytes {
				status.DownloadRateBps = uint64(math.Round(float64(runtime.txBytes-previous.txBytes) * 8 / seconds))
			}
		}
		b.rateSamples[peer.PublicKey] = peerRateSample{at: now, rxBytes: runtime.rxBytes, txBytes: runtime.txBytes}
		out[peer.PublicKey] = status
	}
	b.mu.Unlock()
	for _, peer := range peers {
		status, ok := out[peer.PublicKey]
		if !ok || !status.Active {
			continue
		}
		if latency, ok := b.pingPeer(ctx, peer.Address); ok {
			status.PingMs = &latency
			out[peer.PublicKey] = status
		}
	}
	return out
}

func (b *Backend) pingPeer(ctx context.Context, address string) (float64, bool) {
	ip := strings.TrimSpace(strings.Split(strings.TrimSpace(address), "/")[0])
	if net.ParseIP(ip) == nil {
		return 0, false
	}
	pingCtx, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
	defer cancel()
	raw, err := b.run(pingCtx, "ping", "-c", "1", "-W", "1", ip)
	if err != nil {
		return 0, false
	}
	match := pingTimeRE.FindSubmatch(raw)
	if len(match) != 2 {
		return 0, false
	}
	ms, err := strconv.ParseFloat(string(match[1]), 64)
	if err != nil || ms < 0 {
		return 0, false
	}
	return ms, true
}
