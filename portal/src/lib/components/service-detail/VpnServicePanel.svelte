<script lang="ts">
  import { untrack } from "svelte";
  import VpnPeerList from "../VpnPeerList.svelte";
  import WireGuardConfigPanel from "./WireGuardConfigPanel.svelte";
  let { ctrl, service }: { ctrl: any; service: any } = $props();
  const app = $derived(ctrl.app);
  const actions = $derived(ctrl.actions);
  const vpnAccess = $derived((app.sharedAccess || []).find((a: any) => a.serviceId === "vpn"));
  const vpnAccounts = $derived((app.sharedAccounts && app.sharedAccounts.vpn) || []);
  const vpnPeers = $derived(app.vpnPeers || []);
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
  <div class="panel panel-pad" style="margin-top:1rem">
    <div class="section-head">
      <div><p class="eyebrow">Accès VPN self-service</p><h3>État VPN</h3></div>
      <button class="btn btn-sm" onclick={() => actions.navigate("/vpn")}>Ouvrir l'écran VPN dédié</button>
    </div>
    <dl class="kv">
      <dt>Permission</dt><dd><span class={`tag ${accessAllowed(vpnAccess) ? "ok" : "warn"}`}>{accessAllowed(vpnAccess) ? "Autorisée" : "Requise"}</span></dd>
      <dt>Connexion</dt><dd><span class={`tag ${vpnAccess?.canConnect ? "ok" : "warn"}`}>{vpnAccess?.canConnect ? "Autorisée" : "Refusée"}</span></dd>
      <dt>Gestion de mes accès</dt><dd><span class={`tag ${vpnAccess?.canManageOwn ? "ok" : "warn"}`}>{vpnAccess?.canManageOwn ? "Autorisée" : "Refusée"}</span></dd>
      <dt>Compte VPN</dt><dd>{#if vpnAccounts.length}{#each vpnAccounts as account}<span class={`tag ${accountStatusClass(account.status)}`}>{account.status || "Inconnu"}</span> {/each}{:else}<span class="tag warn">Aucun compte</span>{/if}</dd>
    </dl>
    {#if vpnAccounts.length}
      <p class="small muted mono" style="margin-top:.5rem">{vpnAccounts[0].externalId || "—"}</p>
    {/if}
    {#if app.me?.kind !== "user"}
      <div class="alert" role="status" style="margin-top:.75rem">
        <strong>Compte de service</strong> — la gestion des pairs VPN personnels est réservée aux comptes utilisateur. Ouvrez l'écran VPN pour plus de détails.
      </div>
    {:else if vpnAccess?.canConnect}
      <div class="panel panel-pad" style="margin-top:1rem">
        <div class="section-head">
          <div><p class="eyebrow">WireGuard</p><h4>Mes pairs personnels</h4></div>
          <span class="tag">{vpnPeers.length}</span>
        </div>
        <div class="row vpn-create-row" style="margin-bottom:.75rem">
          <input class="input" bind:value={vpnPeerName} placeholder="Nom du pair (ex. laptop)" aria-label="Nom du pair VPN" />
          <button class="btn btn-primary" disabled={app.busy || !vpnPeerName.trim()} onclick={createVPNPeer}>Créer un pair</button>
        </div>
        {#if !vpnPeers.length}
          <div class="empty">Aucun pair VPN personnel.</div>
        {:else}
          <VpnPeerList peers={vpnPeers} onconfig={(peerId) => actions.loadVPNPeerConfig(peerId)} onrevoke={(peer) => actions.confirmRevokeVPNPeer(peer)} />
          <p class="small muted" style="margin-top:.5rem">Montant = trafic client → serveur, descendant = serveur → client ; cliquez sur « Voir l'écran VPN dédié » pour les débits actualisés automatiquement.</p>
        {/if}
        <WireGuardConfigPanel {ctrl} />
        <p class="small muted" style="margin-top:.75rem">Les clés privées et configurations de pairs ne sont jamais listées ; elles ne sont renvoyées qu'à la création ou via la récupération de configuration autorisée.</p>
      </div>
    {:else}
      <p class="small muted" style="margin-top:.75rem">La gestion de vos pairs VPN requiert la permission <code>shared/vpn/connect</code>.</p>
    {/if}
  </div>
{/if}
