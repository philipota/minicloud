<script lang="ts">
  import { normalizeWireGuardConfig, validateWireGuardConfig, wireGuardConfigFilename as wireGuardFilename, wireGuardQrSvg } from "../../wireguard";
  let { ctrl }: { ctrl: any } = $props();
  const app = $derived(ctrl.app);
  const actions = $derived(ctrl.actions);
  const vpnConfigText = $derived(app.vpnPeerConfig?.config ? normalizeWireGuardConfig(app.vpnPeerConfig.config) : "");
  const vpnConfigError = $derived(vpnConfigText ? validateWireGuardConfig(vpnConfigText) : "configuration absente");
  const vpnQrSvg = $derived(!vpnConfigError ? wireGuardQrSvg(vpnConfigText) : "");
</script>

{#if app.vpnPeerConfig}
  <div class="panel panel-pad mt-1">
    <div class="section-head">
      <div><strong>Configuration {app.vpnPeerConfig.name || app.vpnPeerConfig.id}</strong><div class="small muted">Contient la clé privée : affichée uniquement ici, jamais dans les listes. Le profil inclut une clé pré-partagée. Ne partagez ni le QR code ni le fichier .conf.</div></div>
      <div class="actions-row">
        <button class="btn btn-sm" disabled={!!vpnConfigError} onclick={() => actions.downloadVPNPeerConfig()}>Télécharger .conf</button>
        <button class="btn btn-sm" disabled={!!vpnConfigError} onclick={() => actions.copy(vpnConfigText, "Configuration WireGuard")}>Copier</button>
        <button class="btn btn-sm" onclick={() => actions.clearVPNPeerConfig()}>Masquer</button>
      </div>
    </div>
    {#if vpnConfigError}
      <p class="small danger-text mt-1">Configuration WireGuard invalide : {vpnConfigError}. Le QR code et le téléchargement sont désactivés pour éviter une connexion incorrecte.</p>
    {:else}
      <div class="alert small mt-1" role="note">
        <strong>Fedora / GNOME :</strong> Paramètres → Réseau → VPN → Importer depuis un fichier, ou
        <code class="mono">sudo nmcli connection import type wireguard file ~/Downloads/${wireGuardFilename(app.vpnPeerConfig, app.tenant?.name || "")}</code>.
        Le nom doit rester court avant <code>.conf</code> ; si le navigateur ajoute <code>(1)</code>, renommez le fichier.
      </div>
      <div class="vpn-config-grid mt-1">
        <div>
          <div class="vpn-qr-image" role="img" aria-label="QR code de configuration WireGuard">{@html vpnQrSvg}</div>
          <p class="small muted text-center mt-1">Scannez ce QR code avec l'application WireGuard sur mobile.</p>
        </div>
        <pre class="log">{vpnConfigText}</pre>
      </div>
    {/if}
  </div>
{/if}
