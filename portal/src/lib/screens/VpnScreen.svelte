<script lang="ts">
  import { onMount } from "svelte";
  import PageHeader from "../components/PageHeader.svelte";
  import SectionTabs from "../components/SectionTabs.svelte";
  import StatusTag from "../components/StatusTag.svelte";
  import LoadingState from "../components/LoadingState.svelte";
  import { normalizeWireGuardConfig, validateWireGuardConfig, wireGuardConfigFilename as wireGuardFilename, wireGuardQrSvg } from "../wireguard";
  import VpnPeerList from "../components/VpnPeerList.svelte";
  import SecretReveal from "../components/SecretReveal.svelte";
  import CopyValue from "../components/CopyValue.svelte";
  import QrButton from "../components/QrButton.svelte";
  import ServiceGuide from "../components/ServiceGuide.svelte";
  import { resolvePublicUrl } from "../urlSafety";

  let { ctrl }: { ctrl: any } = $props();
  const app = $derived(ctrl.app);
  const actions = $derived(ctrl.actions);

  const isUser = $derived(app.me?.kind === "user");
  const vpnAccess = $derived((app.sharedAccess || []).find((a: any) => a.serviceId === "vpn"));
  const vpnService = $derived((app.platformServices || []).find((s: any) => s.id === "vpn"));
  const vpnEndpoint = $derived(resolvePublicUrl(vpnService?.endpoints?.[0] || "", app.publicOrigin));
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

<PageHeader eyebrow="Services MiniCloud" title="VPN" description="Accès WireGuard self-service et gestion de vos pairs personnels." />

<SectionTabs items={[{"id": "platformServices", "label": "Services MiniCloud", "path": "/platform/services"}, {"id": "vpn", "label": "VPN", "path": "/vpn"}, {"id": "vault", "label": "Coffres & clés", "path": "/vault"}, {"id": "platformMessagingDNS", "label": "Messagerie & DNS", "path": "/platform/messaging-dns"}, {"id": "platformActivity", "label": "Activité", "path": "/platform/activity"}, {"id": "platformSettings", "label": "Réglages", "path": "/platform/settings"}]} active="vpn" onselect={(path) => actions.navigate(path)} />

<div class="grid cols-2">
  <section class="panel panel-pad">
    <div class="section-head">
      <div><p class="eyebrow">Accès VPN self-service</p><h2>État VPN</h2></div>
      <StatusTag status={vpnAccess?.canConnect ? "active" : "required"} label={accessLabel(vpnAccess)} />
    </div>
    {#if loading}
      <LoadingState label="Chargement de l'état VPN…" compact />
    {/if}
    <dl class="kv">
      <dt>Permission</dt><dd><StatusTag status={accessLabel(vpnAccess) === "Accès autorisé" ? "active" : "required"} label={accessLabel(vpnAccess)} /></dd>
      <dt>Connexion</dt><dd><StatusTag status={vpnAccess?.canConnect ? "active" : "denied"} label={vpnAccess?.canConnect ? "Autorisée" : "Refusée"} /></dd>
      <dt>Gestion de mes accès</dt><dd><StatusTag status={vpnAccess?.canManageOwn ? "active" : "denied"} label={vpnAccess?.canManageOwn ? "Autorisée" : "Refusée"} /></dd>
      <dt>Compte VPN</dt><dd>{#if vpnAccounts.length}{#each vpnAccounts as account}<StatusTag status={account.status || ""} label={account.status || "Inconnu"} /> {/each}{:else}<StatusTag status="required" label="Aucun compte" />{/if}</dd>
      {#if vpnEndpoint}
        <dt>Endpoint</dt>
        <dd>
          <div class="guide-connection">
            <CopyValue value={vpnEndpoint} label="Endpoint VPN" />
            <QrButton value={vpnEndpoint} label="Endpoint VPN" />
          </div>
        </dd>
      {/if}
    </dl>
    {#if vpnAccounts.length}
      <div class="mt-1"><CopyValue value={vpnAccounts[0].externalId || ""} label="Identifiant externe VPN" /></div>
    {/if}
  </section>

  <section class="panel panel-pad">
    <p class="eyebrow">Informations</p>
    <h2>WireGuard</h2>
    <p class="small muted">Les clés privées et configurations de pairs ne sont jamais listées ; elles ne sont renvoyées qu'à la création ou via la récupération de configuration autorisée.</p>
    {#if !isUser}
      <div class="alert mt-2" role="status">
        <strong>Compte de service</strong> — la gestion des pairs VPN personnels est réservée aux comptes utilisateur. Utilisez un compte utilisateur pour créer, récupérer ou révoquer un pair.
      </div>
    {:else if !vpnAccess?.canConnect}
      <p class="small muted mt-2">La gestion de vos pairs VPN requiert la permission <code>shared/vpn/connect</code>.</p>
    {:else}
      <p class="small muted mt-2">Vous pouvez créer jusqu'au quota de pairs autorisé pour votre compte et révoquer un pair à tout moment.</p>
    {/if}
    <div class="row mt-2">
      <button class="btn btn-sm" onclick={() => actions.navigate("/platform/services?service=vpn")}>Voir le service dans la plateforme</button>
    </div>
  </section>
</div>

<ServiceGuide serviceId="vpn" context={{ endpoint: vpnEndpoint, publicOrigin: app.publicOrigin || "" }} />

{#if isUser && vpnAccess?.canConnect}
  <section class="panel panel-pad mt-2">
    <div class="section-head">
      <div><p class="eyebrow">WireGuard</p><h2>Mes pairs personnels</h2></div>
      <StatusTag status={activePeerCount ? "active" : "pending"} label={`${activePeerCount}/${vpnPeers.length} actif(s)`} />
    </div>
    <div class="row vpn-create-row mb-1">
      <input class="input" bind:value={vpnPeerName} placeholder="Nom du pair (ex. laptop)" aria-label="Nom du pair VPN" />
      <button class="btn btn-primary" disabled={app.busy || !vpnPeerName.trim()} onclick={createVPNPeer}>Créer un pair</button>
      <button class="btn" disabled={loading} onclick={() => actions.refreshVPNPeers()}>Rafraîchir</button>
    </div>
    {#if !vpnPeers.length}
      <div class="empty">Aucun pair VPN personnel.</div>
    {:else}
      <VpnPeerList peers={vpnPeers} onconfig={(peerId) => actions.loadVPNPeerConfig(peerId)} onrevoke={(peer) => actions.confirmRevokeVPNPeer(peer)} />
      <p class="small muted mt-1">Montant = trafic client → serveur, descendant = serveur → client. Les compteurs, débits et la latence ne sont affichés qu'après un handshake WireGuard réussi ; les débits sont calculés entre deux rafraîchissements automatiques (5 s).</p>
    {/if}
    {#if app.vpnPeerConfig}
      <div class="panel panel-pad mt-1">
        <div class="section-head">
          <div><strong>Configuration {app.vpnPeerConfig.name || app.vpnPeerConfig.id}</strong><div class="small muted">Contient la clé privée : affichée uniquement ici, jamais dans les listes. Ne partagez ni le QR code ni le fichier .conf. Le profil inclut une clé pré-partagée WireGuard (chiffrement symétrique supplémentaire du tunnel).</div></div>
          <div class="actions-row">
            <button class="btn btn-sm" disabled={!!vpnConfigError} onclick={() => actions.downloadVPNPeerConfig()}>Télécharger .conf</button>
          </div>
        </div>
        {#if vpnConfigError}
          <p class="small danger-text mt-1">Configuration WireGuard invalide : {vpnConfigError}. Le QR code et le téléchargement sont désactivés pour éviter une connexion incorrecte.</p>
        {:else}
          <div class="alert small mt-1" role="note">
            <strong>Fedora / GNOME :</strong> Paramètres → Réseau → VPN → Importer depuis un fichier, ou
            <code class="mono">sudo nmcli connection import type wireguard file ~/Downloads/${wireGuardFilename(app.vpnPeerConfig, app.tenant?.name || "")}</code>.
            Le fichier téléchargé suit le format court <code>mc-xxxxxxxx.conf</code> ; le nom doit rester court avant <code>.conf</code> ; si le navigateur ajoute <code>(1)</code>, renommez le fichier.
          </div>
          <div class="vpn-config-grid mt-1">
            <div>
              <div class="vpn-qr-image" role="img" aria-label="QR code de configuration WireGuard">{@html vpnQrSvg}</div>
              <p class="small muted text-center mt-1">Scannez ce QR code avec l'application WireGuard sur mobile.</p>
            </div>
            <SecretReveal value={vpnConfigText} label="Configuration WireGuard" onhide={() => actions.clearVPNPeerConfig()} />
          </div>
        {/if}
      </div>
    {/if}
  </section>
{/if}
