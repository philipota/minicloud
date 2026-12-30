<script lang="ts">
  import { onMount } from "svelte";
  import ScreenHeader from "../components/ScreenHeader.svelte";
  import { normalizeWireGuardConfig, validateWireGuardConfig, wireGuardQrSvg } from "../wireguard";
  import { formatBitrate, formatBytes, formatHandshakeAge, formatPing, vpnPeerStatus } from "../vpnStatus";

  let { ctrl }: { ctrl: any } = $props();
  const app = $derived(ctrl.app);
  const actions = $derived(ctrl.actions);

  const isUser = $derived(app.me?.kind === "user");
  const vpnAccess = $derived((app.sharedAccess || []).find((a: any) => a.serviceId === "vpn"));
  const vpnService = $derived((app.platformServices || []).find((s: any) => s.id === "vpn"));
  const vpnAccounts = $derived((app.sharedAccounts && app.sharedAccounts.vpn) || []);
  const vpnPeers = $derived(app.vpnPeers || []);
  const activePeerCount = $derived(vpnPeers.filter((peer: any) => peer?.active === true || peer?.status === "active").length);
  const vpnConfigText = $derived(app.vpnPeerConfig?.config ? normalizeWireGuardConfig(app.vpnPeerConfig.config) : "");
  const vpnConfigError = $derived(vpnConfigText ? validateWireGuardConfig(vpnConfigText) : "configuration absente");
  const vpnQrSvg = $derived(!vpnConfigError ? wireGuardQrSvg(vpnConfigText) : "");
  const loading = $derived(!!app.sectionLoading?.vpn);
  let vpnPeerName = $state("");

  onMount(() => {
    void actions.loadVpn();
    const timer = setInterval(() => {
      if (app.me?.kind === "user" && (app.sharedAccess || []).some((a: any) => a.serviceId === "vpn" && a.canConnect)) {
        void actions.refreshVPNPeers();
      }
    }, 5000);
    return () => clearInterval(timer);
  });

  function accessLabel(access: any) {
    return access && (access.canUse || access.canCreate || access.canConnect || access.canManageOwn) ? "Accès autorisé" : "Permission requise";
  }
  function accountStatusClass(status: string) {
    const s = String(status || "").toLowerCase();
    if (s === "active") return "ok";
    if (s === "failed") return "danger";
    if (s === "pending" || s === "disabled") return "warn";
    return "";
  }
  function formatDate(value: string) {
    if (!value) return "—";
    const date = new Date(value);
    return Number.isNaN(date.getTime()) ? value : date.toLocaleString("fr-FR");
  }
  async function createVPNPeer() {
    const out = await actions.createVPNPeer(vpnPeerName.trim());
    if (out) vpnPeerName = "";
  }
</script>

<ScreenHeader eyebrow="Services MiniCloud" title="VPN" description="Accès WireGuard self-service et gestion de vos pairs personnels." />

<div class="grid cols-2">
  <section class="panel panel-pad">
    <div class="section-head">
      <div><p class="eyebrow">Accès VPN self-service</p><h2>État VPN</h2></div>
      <span class={`tag ${vpnAccess?.canConnect ? "ok" : "warn"}`}>{accessLabel(vpnAccess)}</span>
    </div>
    {#if loading}
      <p class="muted">Chargement de l'état VPN…</p>
    {/if}
    <dl class="kv">
      <dt>Permission</dt><dd><span class={`tag ${accessLabel(vpnAccess) === "Accès autorisé" ? "ok" : "warn"}`}>{accessLabel(vpnAccess)}</span></dd>
      <dt>Connexion</dt><dd><span class={`tag ${vpnAccess?.canConnect ? "ok" : "warn"}`}>{vpnAccess?.canConnect ? "Autorisée" : "Refusée"}</span></dd>
      <dt>Gestion de mes accès</dt><dd><span class={`tag ${vpnAccess?.canManageOwn ? "ok" : "warn"}`}>{vpnAccess?.canManageOwn ? "Autorisée" : "Refusée"}</span></dd>
      <dt>Compte VPN</dt><dd>{#if vpnAccounts.length}{#each vpnAccounts as account}<span class={`tag ${accountStatusClass(account.status)}`}>{account.status || "Inconnu"}</span> {/each}{:else}<span class="tag warn">Aucun compte</span>{/if}</dd>
      {#if vpnService?.endpoints?.length}<dt>Endpoint</dt><dd class="mono small break">{vpnService.endpoints[0]}</dd>{/if}
    </dl>
    {#if vpnAccounts.length}
      <p class="small muted mono" style="margin-top:.5rem">{vpnAccounts[0].externalId || "—"}</p>
    {/if}
  </section>

  <section class="panel panel-pad">
    <p class="eyebrow">Informations</p>
    <h2>WireGuard</h2>
    <p class="small muted">Les clés privées et configurations de pairs ne sont jamais listées ; elles ne sont renvoyées qu'à la création ou via la récupération de configuration autorisée.</p>
    {#if !isUser}
      <div class="alert" role="status" style="margin-top:.75rem">
        <strong>Compte de service</strong> — la gestion des pairs VPN personnels est réservée aux comptes utilisateur. Utilisez un compte utilisateur pour créer, récupérer ou révoquer un pair.
      </div>
    {:else if !vpnAccess?.canConnect}
      <p class="small muted" style="margin-top:.75rem">La gestion de vos pairs VPN requiert la permission <code>shared/vpn/connect</code>.</p>
    {:else}
      <p class="small muted" style="margin-top:.75rem">Vous pouvez créer jusqu'au quota de pairs autorisé pour votre compte et révoquer un pair à tout moment.</p>
    {/if}
    <div class="row" style="margin-top:.75rem">
      <button class="btn btn-sm" onclick={() => actions.navigate("/platform/services?service=vpn")}>Voir le service dans la plateforme</button>
    </div>
  </section>
</div>

{#if isUser && vpnAccess?.canConnect}
  <section class="panel panel-pad" style="margin-top:1rem">
    <div class="section-head">
      <div><p class="eyebrow">WireGuard</p><h2>Mes pairs personnels</h2></div>
      <span class={`tag ${activePeerCount ? "ok" : ""}`}>{activePeerCount}/{vpnPeers.length} actif(s)</span>
    </div>
    <div class="row" style="margin-bottom:.75rem">
      <input class="input" bind:value={vpnPeerName} placeholder="Nom du pair (ex. laptop)" aria-label="Nom du pair VPN" />
      <button class="btn btn-primary" disabled={app.busy || !vpnPeerName.trim()} onclick={createVPNPeer}>Créer un pair</button>
      <button class="btn" disabled={loading} onclick={() => actions.refreshVPNPeers()}>Rafraîchir</button>
    </div>
    {#if !vpnPeers.length}
      <div class="empty">Aucun pair VPN personnel.</div>
    {:else}
      <div class="table-wrap"><table class="table">
        <thead><tr><th>Pair</th><th>État</th><th>Connexion</th><th>Montant ↑</th><th>Descendant ↓</th><th>Latence</th><th>Expire</th><th></th></tr></thead>
        <tbody>
          {#each vpnPeers as peer}
            <tr>
              <td><strong>{peer.name || peer.id}</strong><div class="mono small muted">{peer.id} · {peer.address || "—"}</div></td>
              <td><span class={`tag ${vpnPeerStatus(peer).cls}`}>{vpnPeerStatus(peer).label}</span><div class="small muted">{formatHandshakeAge(peer)}</div></td>
              <td class="mono small break">{peer.remoteEndpoint || "—"}<div class="mono small muted break">{peer.publicKey || "—"}</div></td>
              <td class="small">{formatBytes(peer.uploadBytes)}<div class="muted">{formatBitrate(peer.uploadRateBps)}</div></td>
              <td class="small">{formatBytes(peer.downloadBytes)}<div class="muted">{formatBitrate(peer.downloadRateBps)}</div></td>
              <td class="small">{formatPing(peer.pingMs)}</td>
              <td class="small muted">{peer.expiresAt ? formatDate(peer.expiresAt) : "—"}</td>
              <td>
                <div class="actions-row">
                  <button class="btn btn-sm" onclick={() => actions.loadVPNPeerConfig(peer.id)}>Config</button>
                  <button class="btn btn-danger btn-sm" onclick={() => actions.confirmRevokeVPNPeer(peer)}>Révoquer</button>
                </div>
              </td>
            </tr>
          {/each}
        </tbody>
      </table></div>
      <p class="small muted" style="margin-top:.5rem">Montant = trafic client → serveur, descendant = serveur → client. Débits calculés entre deux rafraîchissements automatiques (5 s) ; la latence ICMP n'est affichée que si le pair répond au ping.</p>
    {/if}
    {#if app.vpnPeerConfig}
      <div class="panel panel-pad" style="margin-top:.75rem">
        <div class="section-head">
          <div><strong>Configuration {app.vpnPeerConfig.name || app.vpnPeerConfig.id}</strong><div class="small muted">Contient la clé privée : affichée uniquement ici, jamais dans les listes. Ne partagez ni le QR code ni le fichier .conf.</div></div>
          <div class="actions-row">
            <button class="btn btn-sm" disabled={!!vpnConfigError} onclick={() => actions.downloadVPNPeerConfig()}>Télécharger .conf</button>
            <button class="btn btn-sm" disabled={!!vpnConfigError} onclick={() => actions.copy(vpnConfigText, "Configuration WireGuard")}>Copier</button>
            <button class="btn btn-sm" onclick={() => actions.clearVPNPeerConfig()}>Masquer</button>
          </div>
        </div>
        {#if vpnConfigError}
          <p class="small" style="color:var(--danger);margin-top:.75rem">Configuration WireGuard invalide : {vpnConfigError}. Le QR code et le téléchargement sont désactivés pour éviter une connexion incorrecte.</p>
        {:else}
          <div class="vpn-config-grid" style="margin-top:.75rem">
            <div>
              <div class="vpn-qr-image" role="img" aria-label="QR code de configuration WireGuard">{@html vpnQrSvg}</div>
              <p class="small muted" style="text-align:center;margin-top:.5rem">Scannez ce QR code avec l'application WireGuard sur mobile.</p>
            </div>
            <pre class="log" style="margin:0">{vpnConfigText}</pre>
          </div>
        {/if}
      </div>
    {/if}
  </section>
{/if}
