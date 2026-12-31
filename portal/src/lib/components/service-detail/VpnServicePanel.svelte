<script lang="ts">
  import { untrack } from "svelte";
  import StatusTag from "../StatusTag.svelte";
  import VpnPeerList from "../VpnPeerList.svelte";
  import CopyValue from "../CopyValue.svelte";
  import QrButton from "../QrButton.svelte";
  import ServiceGuide from "../ServiceGuide.svelte";
  import { resolvePublicUrl } from "../../urlSafety";
  import WireGuardConfigPanel from "./WireGuardConfigPanel.svelte";
  let { ctrl, service }: { ctrl: any; service: any } = $props();
  const app = $derived(ctrl.app);
  const actions = $derived(ctrl.actions);
  const vpnAccess = $derived((app.sharedAccess || []).find((a: any) => a.serviceId === "vpn"));
  const vpnAccounts = $derived((app.sharedAccounts && app.sharedAccounts.vpn) || []);
  const vpnPeers = $derived(app.vpnPeers || []);
  const vpnEndpoint = $derived(resolvePublicUrl(service?.endpoints?.[0] || "", app.publicOrigin));
  let vpnPeerName = $state("");

  $effect(() => {
    if (service?.id === "vpn") untrack(() => { void actions.loadVpn(); });
  });

  async function createVPNPeer() {
    const out = await actions.createVPNPeer(vpnPeerName.trim());
    if (out) vpnPeerName = "";
  }
  function accessAllowed(a: any) {
    return !!(a && (a.canUse || a.canCreate || a.canConnect || a.canManageOwn));
  }
  function accountStatusClass(status: string) {
    const s = String(status || "").toLowerCase();
    if (s === "active") return "ok";
    if (s === "failed") return "danger";
    if (s === "pending" || s === "disabled") return "warn";
    return "";
  }
</script>

{#if service?.id === "vpn"}
  <div class="panel panel-pad mt-2">
    <div class="section-head">
      <div><p class="eyebrow">Accès VPN self-service</p><h3>État VPN</h3></div>
      <button class="btn btn-sm" onclick={() => actions.navigate("/vpn")}>Ouvrir l'écran VPN dédié</button>
    </div>
    <dl class="kv">
      <dt>Permission</dt><dd><StatusTag status={accessAllowed(vpnAccess) ? "active" : "required"} label={accessAllowed(vpnAccess) ? "Autorisée" : "Requise"} /></dd>
      <dt>Connexion</dt><dd><StatusTag status={vpnAccess?.canConnect ? "active" : "denied"} label={vpnAccess?.canConnect ? "Autorisée" : "Refusée"} /></dd>
      <dt>Gestion de mes accès</dt><dd><StatusTag status={vpnAccess?.canManageOwn ? "active" : "denied"} label={vpnAccess?.canManageOwn ? "Autorisée" : "Refusée"} /></dd>
      <dt>Compte VPN</dt><dd>{#if vpnAccounts.length}{#each vpnAccounts as account}<StatusTag status={account.status || ""} label={account.status || "Inconnu"} /> {/each}{:else}<StatusTag status="required" label="Aucun compte" />{/if}</dd>
    </dl>
    {#if vpnAccounts.length}
      <div class="mt-1"><CopyValue value={vpnAccounts[0].externalId || ""} label="Identifiant externe VPN" /></div>
    {/if}
    {#if vpnEndpoint}
      <div class="mt-1">
        <div class="small muted">Endpoint</div>
        <div class="guide-connection">
          <CopyValue value={vpnEndpoint} label="Endpoint VPN" />
          <QrButton value={vpnEndpoint} label="Endpoint VPN" />
        </div>
      </div>
    {/if}
    {#if app.me?.kind !== "user"}
      <div class="alert mt-1" role="status">
        <strong>Compte de service</strong> — la gestion des pairs VPN personnels est réservée aux comptes utilisateur. Ouvrez l'écran VPN pour plus de détails.
      </div>
    {:else if vpnAccess?.canConnect}
      <div class="panel panel-pad mt-2">
        <div class="section-head">
          <div><p class="eyebrow">WireGuard</p><h4>Mes pairs personnels</h4></div>
          <StatusTag status={vpnPeers.length ? "active" : "pending"} label={String(vpnPeers.length)} />
        </div>
        <div class="row vpn-create-row mb-1">
          <input class="input" bind:value={vpnPeerName} placeholder="Nom du pair (ex. laptop)" aria-label="Nom du pair VPN" />
          <button class="btn btn-primary" disabled={app.busy || !vpnPeerName.trim()} onclick={createVPNPeer}>Créer un pair</button>
        </div>
        {#if !vpnPeers.length}
          <div class="empty">Aucun pair VPN personnel.</div>
        {:else}
          <VpnPeerList peers={vpnPeers} onconfig={(peerId) => actions.loadVPNPeerConfig(peerId)} onrevoke={(peer) => actions.confirmRevokeVPNPeer(peer)} />
          <p class="small muted mt-1">Montant = trafic client → serveur, descendant = serveur → client ; cliquez sur « Voir l'écran VPN dédié » pour les débits actualisés automatiquement.</p>
        {/if}
        <WireGuardConfigPanel {ctrl} />
        <p class="small muted mt-1">Les clés privées et configurations de pairs ne sont jamais listées ; elles ne sont renvoyées qu'à la création ou via la récupération de configuration autorisée.</p>
      </div>
    {:else}
      <p class="small muted mt-1">La gestion de vos pairs VPN requiert la permission <code>shared/vpn/connect</code>.</p>
    {/if}
    <ServiceGuide serviceId="vpn" context={{ endpoint: vpnEndpoint, publicOrigin: app.publicOrigin || "" }} />
  </div>
{/if}
