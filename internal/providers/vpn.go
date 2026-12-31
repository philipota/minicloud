package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"

	"github.com/philipota/minicloud/internal/domain"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
)

const vpnWGQuickShim = `#!/bin/sh
# wg-quick refuses to run as non-root even when the process already has
# CAP_NET_ADMIN in the rootless pod user namespace. Strip its sudo re-exec and
# execute the original script unchanged otherwise.
sed 's/^[[:space:]]*auto_su$//' /usr/bin/wg-quick > /tmp/wg-quick.sh
exec /bin/bash /tmp/wg-quick.sh "$@"
`

const vpnIPTablesShim = `#!/bin/sh
# Rootless pod network namespaces lack the legacy iptables NAT table; Podman
# pasta already provides host networking/NAT for the isolated pod.
exit 0
`

func configureVPNRuntime(sp *simpleProvider) {
	if sp == nil {
		return
	}
	sp.capabilities = []string{"CAP_NET_ADMIN"}
	sp.prepare = func(ctx context.Context, r domain.Resource, env, secretEnv map[string]string, files *[]cloudruntime.FileMount, bindings *[]cloudruntime.SecretBinding, refs map[string]string) (map[string]any, error) {
		env["PATH"] = "/tmp:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
		env["XTABLES_LOCKFILE"] = "/tmp/xtables.lock"
		*files = append(*files,
			cloudruntime.FileMount{Path: "/tmp/wg-quick", Content: vpnWGQuickShim, Mode: 0o755},
			cloudruntime.FileMount{Path: "/tmp/iptables", Content: vpnIPTablesShim, Mode: 0o755},
			cloudruntime.FileMount{Path: "/tmp/ip6tables", Content: vpnIPTablesShim, Mode: 0o755},
		)
		return nil, nil
	}
}

type vpnServerDecl struct {
	Port    int      `json:"port,omitempty"`
	Network string   `json:"network,omitempty"`
	DNS     []string `json:"dns,omitempty"`
}

func (s *vpnServerDecl) UnmarshalJSON(data []byte) error {
	var aux struct {
		Port    int             `json:"port"`
		Network string          `json:"network"`
		DNS     json.RawMessage `json:"dns"`
	}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	s.Port, s.Network = aux.Port, aux.Network
	if len(aux.DNS) > 0 && string(aux.DNS) != "null" {
		var single string
		if err := json.Unmarshal(aux.DNS, &single); err == nil {
			if single != "" {
				s.DNS = []string{single}
			}
		} else {
			var list []string
			if err := json.Unmarshal(aux.DNS, &list); err != nil {
				return fmt.Errorf("dns VPN invalide: %w", err)
			}
			s.DNS = list
		}
	}
	return nil
}

type vpnPeerDecl struct {
	Name        string   `json:"name"`
	Addresses   []string `json:"addresses,omitempty"`
	Address     string   `json:"address,omitempty"`
	AllowedIPs  []string `json:"allowedIPs,omitempty"`
	Enabled     bool     `json:"enabled,omitempty"`
	Description string   `json:"description,omitempty"`
}

type vpnPeerKeys struct {
	PublicKey  string `json:"publicKey"`
	PrivateKey string `json:"privateKey"`
}

type vpnSpec struct {
	Vault   string          `json:"vault"`
	Server  *vpnServerDecl  `json:"server"`
	Port    int             `json:"port"`
	Network string          `json:"network"`
	DNS     json.RawMessage `json:"dns"`
	Peers   []vpnPeerDecl   `json:"peers"`
}

type vpnAdmin interface {
	EnsureServer(ctx context.Context, server vpnServerDecl) error
	EnsurePeer(ctx context.Context, peer vpnPeerDecl) (vpnPeerKeys, error)
	DeletePeer(ctx context.Context, name string) error
}

type vpnAdminFactory func(ctx context.Context, p *simpleProvider, r domain.Resource, outputs map[string]any) (vpnAdmin, error)

type vpnProvider struct {
	*simpleProvider
	adminFactory vpnAdminFactory
}

func parseVPNSpec(raw json.RawMessage) (vpnSpec, error) {
	var spec vpnSpec
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &spec); err != nil {
			return spec, fmt.Errorf("spec VPN invalide: %w", err)
		}
	}
	if spec.Server == nil && (spec.Port != 0 || spec.Network != "" || len(spec.DNS) > 0) {
		var dns []string
		if len(spec.DNS) > 0 && string(spec.DNS) != "null" {
			var single string
			if err := json.Unmarshal(spec.DNS, &single); err == nil {
				if single != "" {
					dns = []string{single}
				}
			} else {
				var list []string
				if err := json.Unmarshal(spec.DNS, &list); err != nil {
					return spec, fmt.Errorf("dns VPN invalide: %w", err)
				}
				dns = list
			}
		}
		spec.Server = &vpnServerDecl{Port: spec.Port, Network: spec.Network, DNS: dns}
	}
	if spec.Server != nil {
		if spec.Server.Port != 0 && (spec.Server.Port < 1 || spec.Server.Port > 65535) {
			return spec, fmt.Errorf("port VPN invalide: %d", spec.Server.Port)
		}
		if spec.Server.Network != "" {
			if _, _, err := net.ParseCIDR(spec.Server.Network); err != nil {
				return spec, fmt.Errorf("réseau VPN invalide: %q", spec.Server.Network)
			}
		}
		for _, dns := range spec.Server.DNS {
			if net.ParseIP(dns) == nil {
				return spec, fmt.Errorf("DNS VPN invalide: %q", dns)
			}
		}
	}
	seen := map[string]bool{}
	for _, peer := range spec.Peers {
		if err := validateMessagingName("peer", peer.Name); err != nil {
			return spec, err
		}
		if seen[peer.Name] {
			return spec, fmt.Errorf("peer VPN dupliqué: %q", peer.Name)
		}
		seen[peer.Name] = true
	}
	return spec, nil
}

func vpnServerHash(server *vpnServerDecl) string {
	if server == nil {
		return ""
	}
	raw, _ := json.Marshal(server)
	return sha256Hex(string(raw))
}

func vpnPeerHashes(peers []vpnPeerDecl) map[string]string {
	out := map[string]string{}
	for _, peer := range peers {
		raw, _ := json.Marshal(peer)
		out[peer.Name] = sha256Hex(string(raw))
	}
	return out
}

func vpnConfigHash(serverHash string, peerHashes map[string]string) string {
	raw, _ := json.Marshal(map[string]any{"server": serverHash, "peers": peerHashes})
	return sha256Hex(string(raw))
}

func stringMapFromAny(v any) map[string]string {
	out := map[string]string{}
	switch m := v.(type) {
	case map[string]string:
		for k, val := range m {
			out[k] = val
		}
	case map[string]any:
		for k, val := range m {
			if s, ok := val.(string); ok {
				out[k] = s
			}
		}
	}
	return out
}

func preserveVPNMetadata(r domain.Resource, out map[string]any) map[string]any {
	merged := copyOutputs(out)
	for _, key := range []string{"vpnManagedPeers", "vpnPeerConfigHashes", "vpnServerHash", "vpnConfigHash"} {
		if _, ok := merged[key]; !ok {
			if v, ok := r.Outputs[key]; ok {
				merged[key] = v
			}
		}
	}
	return merged
}

func vpnPeerKeyRefName(peer, kind string) string {
	return "vpn-peer-" + peer + "-" + kind + "-key"
}

func (p *vpnProvider) Apply(ctx context.Context, op domain.Operation, r domain.Resource) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	spec, err := parseVPNSpec(r.Spec)
	if err != nil {
		return domain.ResourceStatus{}, nil, nil, err
	}
	status, out, refs, err := p.simpleProvider.Apply(ctx, op, r)
	if err != nil {
		return status, out, refs, err
	}
	outputs := preserveVPNMetadata(r, out)
	mergedRefs := mergeRefs(r.SecretRefs, refs)
	serverHash := vpnServerHash(spec.Server)
	peerHashes := vpnPeerHashes(spec.Peers)
	hash := vpnConfigHash(serverHash, peerHashes)
	prevHash, _ := r.Outputs["vpnConfigHash"].(string)
	prevPeers := stringSliceFromAny(r.Outputs["vpnManagedPeers"])
	prevPeerHashes := stringMapFromAny(r.Outputs["vpnPeerConfigHashes"])
	prevServerHash, _ := r.Outputs["vpnServerHash"].(string)
	if prevHash == hash {
		outputs["vpnConfigHash"] = hash
		return status, outputs, mergedRefs, nil
	}
	if spec.Server == nil && len(spec.Peers) == 0 && len(prevPeers) == 0 {
		outputs["vpnConfigHash"] = hash
		return status, outputs, mergedRefs, nil
	}
	factory := p.adminFactory
	if factory == nil {
		factory = openVPNAdmin
	}
	var admin vpnAdmin
	if err := retryTransient(ctx, func() error {
		var openErr error
		admin, openErr = factory(ctx, p.simpleProvider, r, outputs)
		return openErr
	}); err != nil {
		return domain.ResourceStatus{}, nil, nil, err
	}
	if spec.Server != nil && serverHash != prevServerHash {
		if err := admin.EnsureServer(ctx, *spec.Server); err != nil {
			return domain.ResourceStatus{}, nil, nil, fmt.Errorf("serveur VPN: %w", err)
		}
	}
	if spec.Server != nil {
		outputs["vpnServerHash"] = serverHash
	}
	desiredPeers := map[string]bool{}
	desiredNames := make([]string, 0, len(spec.Peers))
	for _, peer := range spec.Peers {
		desiredPeers[peer.Name] = true
		desiredNames = append(desiredNames, peer.Name)
		if prevPeerHashes[peer.Name] != peerHashes[peer.Name] || mergedRefs[vpnPeerKeyRefName(peer.Name, "private")] == "" || mergedRefs[vpnPeerKeyRefName(peer.Name, "public")] == "" {
			keys, err := admin.EnsurePeer(ctx, peer)
			if err != nil {
				return domain.ResourceStatus{}, nil, nil, fmt.Errorf("peer VPN %q: %w", peer.Name, err)
			}
			if keys.PublicKey != "" {
				if _, err := storeGeneratedSecret(ctx, p.sec, r, mergedRefs, vpnPeerKeyRefName(peer.Name, "public"), []byte(keys.PublicKey)); err != nil {
					return domain.ResourceStatus{}, nil, nil, err
				}
			}
			if keys.PrivateKey != "" {
				if _, err := storeGeneratedSecret(ctx, p.sec, r, mergedRefs, vpnPeerKeyRefName(peer.Name, "private"), []byte(keys.PrivateKey)); err != nil {
					return domain.ResourceStatus{}, nil, nil, err
				}
			}
		}
	}
	for _, old := range prevPeers {
		if !desiredPeers[old] {
			if err := admin.DeletePeer(ctx, old); err != nil {
				return domain.ResourceStatus{}, nil, nil, fmt.Errorf("suppression peer VPN %q: %w", old, err)
			}
			for _, kind := range []string{"public", "private"} {
				key := vpnPeerKeyRefName(old, kind)
				if ref := mergedRefs[key]; ref != "" {
					_ = p.sec.Delete(ctx, r.TenantUID, ref)
					delete(mergedRefs, key)
				}
			}
		}
	}
	outputs["vpnManagedPeers"] = desiredNames
	outputs["vpnPeerConfigHashes"] = peerHashes
	outputs["vpnConfigHash"] = hash
	return status, outputs, mergedRefs, nil
}

type vpnLister interface {
	ListPeers(ctx context.Context) ([]string, error)
}

func (p *vpnProvider) Observe(ctx context.Context, r domain.Resource) (domain.ResourceStatus, error) {
	status, err := p.simpleProvider.Observe(ctx, r)
	if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded || status.Health != "Healthy" {
		return status, err
	}
	spec, err := parseVPNSpec(r.Spec)
	if err != nil {
		return status, err
	}
	factory := p.adminFactory
	if factory == nil {
		factory = openVPNAdmin
	}
	admin, err := factory(ctx, p.simpleProvider, r, r.Outputs)
	if err != nil {
		return status, err
	}
	lister, ok := admin.(vpnLister)
	if !ok {
		return status, nil
	}
	peers, err := lister.ListPeers(ctx)
	if err != nil {
		return status, err
	}
	existing := stringSet(peers)
	for _, peer := range spec.Peers {
		if !existing[peer.Name] {
			status.Health = "Degraded"
		}
	}
	return status, nil
}

func (p *execVPNAdmin) ListPeers(ctx context.Context) ([]string, error) {
	return execListLines(ctx, p.p, p.r, []string{"vpn-admin", "list-peers"})
}

func (p *vpnProvider) ActionWithParams(ctx context.Context, op domain.Operation, r domain.Resource, action string, params map[string]any) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	if strings.EqualFold(action, "rotate-secret") {
		status, out, refs, err := p.simpleProvider.ActionWithParams(ctx, op, r, action, params)
		if err != nil {
			return status, out, refs, err
		}
		rCopy := r
		rCopy.Outputs = preserveVPNMetadata(r, out)
		rCopy.SecretRefs = mergeRefs(r.SecretRefs, refs)
		return p.Apply(ctx, op, rCopy)
	}
	return p.simpleProvider.ActionWithParams(ctx, op, r, action, params)
}

func openVPNAdmin(ctx context.Context, p *simpleProvider, r domain.Resource, outputs map[string]any) (vpnAdmin, error) {
	return &execVPNAdmin{p: p, r: r}, nil
}

type execVPNAdmin struct {
	p *simpleProvider
	r domain.Resource
}

func (a *execVPNAdmin) EnsureServer(ctx context.Context, server vpnServerDecl) error {
	cmd := []string{"vpn-admin", "ensure-server", "--port", strconv.Itoa(server.Port), "--network", server.Network, "--dns", strings.Join(server.DNS, ",")}
	_, err := a.p.execInResource(ctx, a.r, cmd, nil, nil)
	return err
}

func (a *execVPNAdmin) EnsurePeer(ctx context.Context, peer vpnPeerDecl) (vpnPeerKeys, error) {
	addresses := append([]string(nil), peer.Addresses...)
	if len(addresses) == 0 && peer.Address != "" {
		addresses = []string{peer.Address}
	}
	cmd := []string{"vpn-admin", "ensure-peer", "--name", peer.Name, "--addresses", strings.Join(addresses, ","), "--enabled", strconv.FormatBool(peer.Enabled)}
	if len(peer.AllowedIPs) > 0 {
		cmd = append(cmd, "--allowed-ips", strings.Join(peer.AllowedIPs, ","))
	}
	if peer.Description != "" {
		cmd = append(cmd, "--description", peer.Description)
	}
	out, err := a.p.execInResource(ctx, a.r, cmd, nil, nil)
	if err != nil {
		return vpnPeerKeys{}, err
	}
	var keys vpnPeerKeys
	if len(strings.TrimSpace(string(out))) > 0 {
		if err := json.Unmarshal(out, &keys); err != nil {
			return vpnPeerKeys{}, fmt.Errorf("réponse vpn-admin invalide: %w", err)
		}
	}
	return keys, nil
}

func (a *execVPNAdmin) DeletePeer(ctx context.Context, name string) error {
	_, err := a.p.execInResource(ctx, a.r, []string{"vpn-admin", "delete-peer", "--name", name}, nil, nil)
	return err
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
