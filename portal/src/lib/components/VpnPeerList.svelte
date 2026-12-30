<script lang="ts">
  import StatusTag from "./StatusTag.svelte";
  import { formatBitrate, formatBytes, formatHandshakeAge, formatPing, vpnPeerStatus } from "../vpnStatus";
  let { peers = [], onconfig = null, onrevoke = null }: {
    peers?: any[];
    onconfig?: ((id: string) => void) | null;
    onrevoke?: ((peer: any) => void) | null;
  } = $props();

  function hasUsage(peer: any): boolean {
    return peer?.status === "active" || peer?.status === "idle";
  }
  function bytes(peer: any, direction: "up" | "down"): string {
    if (!hasUsage(peer)) return "—";
    return formatBytes(direction === "up" ? peer.uploadBytes : peer.downloadBytes);
  }
  function rate(peer: any, direction: "up" | "down"): string {
    if (!hasUsage(peer)) return "—";
    return formatBitrate(direction === "up" ? peer.uploadRateBps : peer.downloadRateBps);
  }
  function endpoint(peer: any): string {
    return hasUsage(peer) ? (peer.remoteEndpoint || "—") : "—";
  }
  function handshake(peer: any): string {
    return hasUsage(peer) ? formatHandshakeAge(peer) : "—";
  }
  function formatDate(value: string): string {
    if (!value) return "—";
    const date = new Date(value);
    return Number.isNaN(date.getTime()) ? value : date.toLocaleString("fr-FR");
  }
</script>

<div class="vpn-peer-list">
  {#each peers as peer}
    <article class="vpn-peer-card">
      <div class="vpn-peer-head">
        <div class="vpn-peer-title">
          <strong>{peer.name || peer.id}</strong>
          <div class="mono small muted">{peer.id}</div>
          <div class="mono small muted">{peer.address || "—"}</div>
        </div>
        <StatusTag status={vpnPeerStatus(peer).cls || "pending"} label={vpnPeerStatus(peer).label} />
      </div>
      <div class="vpn-metrics">
        <div>
          <div class="vpn-metric-label">Dernier handshake</div>
          <div>{handshake(peer)}</div>
        </div>
        <div>
          <div class="vpn-metric-label">Endpoint distant</div>
          <div class="mono small break">{endpoint(peer)}</div>
        </div>
        <div>
          <div class="vpn-metric-label">Montant ↑ client → serveur</div>
          <div>{bytes(peer, "up")}</div>
          <div class="small muted">{rate(peer, "up")}</div>
        </div>
        <div>
          <div class="vpn-metric-label">Descendant ↓ serveur → client</div>
          <div>{bytes(peer, "down")}</div>
          <div class="small muted">{rate(peer, "down")}</div>
        </div>
        <div>
          <div class="vpn-metric-label">Latence ICMP</div>
          <div>{hasUsage(peer) ? formatPing(peer.pingMs) : "—"}</div>
        </div>
        <div>
          <div class="vpn-metric-label">Expire</div>
          <div>{peer.expiresAt ? formatDate(peer.expiresAt) : "—"}</div>
        </div>
      </div>
      <div class="mono small muted break">{peer.publicKey || "—"}</div>
      <div class="vpn-peer-actions">
        <button class="btn btn-sm" onclick={() => onconfig?.(peer.id)} aria-label={`Configurer le pair ${peer.name || peer.id}`}>Config</button>
        <button class="btn btn-danger btn-sm" onclick={() => onrevoke?.(peer)} aria-label={`Révoquer le pair ${peer.name || peer.id}`}>Révoquer</button>
      </div>
    </article>
  {/each}
</div>
