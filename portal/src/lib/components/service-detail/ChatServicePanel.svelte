<script lang="ts">
  import { formatChatCredentialCopy, formatSnikketAndroidInstructions, normalizeChatCredential } from "../../platformSurfaces";
  let { ctrl, service }: { ctrl: any; service: any } = $props();
  const app = $derived(ctrl.app);
  const actions = $derived(ctrl.actions);
  const selectedAccess = $derived((app.sharedAccess || []).find((a: any) => a.serviceId === service?.id));
  const chatCredential = $derived(app.chatCredential || null);
  const chatDisplay = $derived(chatCredential ? normalizeChatCredential(chatCredential) : null);
  const chatInstructions = $derived(chatCredential ? formatSnikketAndroidInstructions(chatCredential) : "");

  async function requestChatCredential() {
    await actions.requestChatCredential();
  }
  function formatDate(value: string) {
    if (!value) return "—";
    const date = new Date(value);
    return Number.isNaN(date.getTime()) ? value : date.toLocaleString("fr-FR");
  }
</script>

{#if service?.id === "chat"}
  <div class="panel panel-pad" style="margin-top:1rem">
    <div class="section-head">
      <div><p class="eyebrow">Chat XMPP</p><h3>Accès Snikket et Android</h3></div>
      <span class={`tag ${selectedAccess?.canUse ? "ok" : "warn"}`}>{selectedAccess?.canUse ? "Accès autorisé" : "Permission requise"}</span>
    </div>
    {#if app.me?.kind !== "user"}
      <div class="alert" role="status"><strong>Compte de service</strong> — l'émission de credentials Chat est réservée aux comptes utilisateur actifs.</div>
    {:else if !selectedAccess?.canUse}
      <p class="small muted">L'obtention d'un accès Chat requiert la permission <code>shared/chat/use</code>.</p>
    {:else}
      <p class="small muted">Générez un mot de passe applicatif à usage unique pour vous connecter au portail Snikket ou à l'application Snikket Android (TLS direct port 5223).</p>
      <div class="alert" role="status" style="margin:.75rem 0">
        <strong>Mot de passe affiché une seule fois</strong> — demander un nouveau credential révoque et remplace le mot de passe précédent.
      </div>
      <div class="row">
        <button class="btn btn-primary" disabled={app.busy || app.chatCredentialLoading} onclick={requestChatCredential}>
          {app.chatCredentialLoading ? "Génération…" : "Obtenir un credential Chat"}
        </button>
      </div>
      {#if app.chatCredentialError}
        <div class="alert alert-error" role="alert" style="margin-top:.75rem">{app.chatCredentialError}</div>
      {/if}
      {#if chatCredential && chatDisplay}
        <div class="panel panel-pad" style="margin-top:.75rem;border-color:var(--warn)">
          <div class="section-head">
            <div><strong>Credential Chat émis</strong><div class="small muted">Émis le {formatDate(chatDisplay.issuedAt)}</div></div>
            <button class="btn btn-sm" onclick={() => actions.clearChatCredential()}>Masquer</button>
          </div>
          <div class="alert" role="alert" style="margin-bottom:.75rem">Le mot de passe ci-dessous n'est affiché qu'une seule fois. Notez-le avant de masquer ce panneau ; demander un nouvel accès le remplacera.</div>
          <dl class="kv">
            <dt>JID</dt><dd class="mono small break">{chatDisplay.jid || "—"}</dd>
            <dt>Nom d'utilisateur</dt><dd class="mono small">{chatDisplay.username || "—"}</dd>
            <dt>Domaine</dt><dd class="mono small">{chatDisplay.domain || "—"}</dd>
            <dt>Serveur</dt><dd class="mono small">{chatDisplay.server || "—"}</dd>
            <dt>Port client</dt><dd class="mono small">{chatDisplay.clientPort}</dd>
            <dt>TLS direct</dt><dd><span class={`tag ${chatDisplay.directTls ? "ok" : "warn"}`}>{chatDisplay.directTls ? "Activé" : "Désactivé"}</span></dd>
            <dt>Mot de passe</dt><dd><pre class="log" style="margin:0;user-select:all">{chatDisplay.password}</pre></dd>
            <dt>Portail Snikket</dt><dd class="mono small break">{chatDisplay.portalUrl || "—"}</dd>
            {#if chatDisplay.webUrl}<dt>URL web</dt><dd class="mono small break">{chatDisplay.webUrl}</dd>{/if}
            {#if chatDisplay.websocketUrl}<dt>WebSocket</dt><dd class="mono small break">{chatDisplay.websocketUrl}</dd>{/if}
            {#if chatDisplay.boshUrl}<dt>BOSH</dt><dd class="mono small break">{chatDisplay.boshUrl}</dd>{/if}
          </dl>
          <div class="actions-row" style="margin-top:.75rem">
            <button class="btn btn-sm" onclick={() => actions.copy(chatDisplay.jid, "JID")}>Copier le JID</button>
            <button class="btn btn-sm" onclick={() => actions.copy(chatDisplay.server, "Serveur")}>Copier le serveur</button>
            <button class="btn btn-sm btn-primary" onclick={() => actions.copy(formatChatCredentialCopy(chatCredential), "Credential Chat")}>Copier les identifiants</button>
            {#if chatDisplay.portalUrl}
              <a class="btn btn-sm" href={chatDisplay.portalUrl} target="_blank" rel="noopener noreferrer">Ouvrir le portail Snikket</a>
            {/if}
          </div>
          <div class="section-head" style="margin-top:1rem">
            <div><p class="eyebrow">Snikket Android</p><h4>Configuration manuelle</h4></div>
          </div>
          <pre class="log" style="margin:0;white-space:pre-wrap">{chatInstructions}</pre>
        </div>
      {/if}
    {/if}
  </div>
{/if}
