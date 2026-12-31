<script lang="ts">
  import { untrack } from "svelte";
  import CopyValue from "../CopyValue.svelte";
  import QrButton from "../QrButton.svelte";
  import SecretReveal from "../SecretReveal.svelte";
  import ServiceGuide from "../ServiceGuide.svelte";
  import { formatChatCredentialCopy, formatSnikketAndroidInstructions, normalizeChatCredential } from "../../platformSurfaces";
  import { CHAT_SERVICE_SECTION_ID, isResolvedEndpoint, serviceAdminTarget } from "../../serviceAccess";
  import { resolvePublicUrl } from "../../urlSafety";
  let { ctrl, service }: { ctrl: any; service: any } = $props();
  const app = $derived(ctrl.app);
  const actions = $derived(ctrl.actions);
  const selectedAccess = $derived((app.sharedAccess || []).find((a: any) => a.serviceId === service?.id));
  const selectedAccounts = $derived((app.sharedAccounts && app.sharedAccounts.chat) || []);
  const chatAccount = $derived(
    selectedAccounts.find((a: any) => a?.principalUid === (app.me?.uid || app.sharedPrincipalUid)) ||
    selectedAccounts.find((a: any) => a?.principalUid === app.me?.uid) ||
    null
  );
  const serviceEndpoint = $derived(resolvePublicUrl((service?.endpoints || []).find((endpoint: any) => isResolvedEndpoint(endpoint)) || "", app.publicOrigin));
  const chatMe = $derived(app.chatMe || null);
  const chatMeta = $derived(chatMe ? normalizeChatCredential(chatMe) : null);
  const chatCredential = $derived(app.chatCredential || null);
  const chatDisplay = $derived(chatCredential ? normalizeChatCredential(chatCredential) : null);
  const chatIdentity = $derived(chatDisplay || chatMeta);
  const chatAccountStatus = $derived(chatMe?.status || chatAccount?.status || "");
  const chatInstructions = $derived(chatCredential ? formatSnikketAndroidInstructions(chatCredential) : "");
  const chatSsoHref = $derived(app.tenant?.name ? `/api/v1/tenants/${encodeURIComponent(app.tenant.name)}/shared-services/chat/sso` : "");
  const adminTarget = $derived(serviceAdminTarget(app, "chat"));
  const chatUrls = $derived({
    portalUrl: resolvePublicUrl(chatIdentity?.portalUrl || "", app.publicOrigin),
    webUrl: resolvePublicUrl(chatIdentity?.webUrl || "", app.publicOrigin),
    websocketUrl: resolvePublicUrl(chatIdentity?.websocketUrl || "", app.publicOrigin),
    boshUrl: resolvePublicUrl(chatIdentity?.boshUrl || "", app.publicOrigin),
  });
  const chatGuideContext = $derived({
    jid: chatIdentity?.jid || "",
    server: chatIdentity?.server || "",
    domain: chatIdentity?.domain || "",
    clientPort: chatIdentity?.clientPort,
    directTls: chatIdentity?.directTls,
    portalUrl: chatUrls.portalUrl || "",
    webUrl: chatUrls.webUrl || "",
    websocketUrl: chatUrls.websocketUrl || "",
    boshUrl: chatUrls.boshUrl || "",
    serviceEndpoint,
    publicOrigin: app.publicOrigin || "",
  });

  $effect(() => {
    const sid = service?.id;
    const isUser = app.me?.kind === "user";
    const allowed = !!selectedAccess?.canUse;
    if (sid === "chat" && isUser && allowed) untrack(() => { void actions.loadChatMe(); });
  });

  async function requestChatCredential() {
    await actions.requestChatCredential();
  }
  function formatDate(value: string) {
    if (!value) return "—";
    const date = new Date(value);
    return Number.isNaN(date.getTime()) ? value : date.toLocaleString("fr-FR");
  }
  function accountStatusClass(status: string) {
    const s = String(status || "").toLowerCase();
    if (s === "active") return "ok";
    if (s === "failed") return "danger";
    if (s === "pending" || s === "disabled") return "warn";
    return "";
  }
</script>

{#if service?.id === "chat"}
  <div id={CHAT_SERVICE_SECTION_ID} class="panel panel-pad chat-service-section" role="region" aria-labelledby="chat-service-title" tabindex="-1" style="margin-top:1rem">
    <div class="section-head">
      <div><p class="eyebrow">Chat XMPP</p><h3 id="chat-service-title">Connexion et applications</h3></div>
      <div class="row" style="align-items:center">
        {#if app.me?.kind === "user" && adminTarget.kind === "link"}
          <a class="btn btn-sm" href={adminTarget.href} target="_blank" rel="noopener noreferrer" aria-label="Administration Snikket">{adminTarget.label || "Administration Snikket"}</a>
        {/if}
        <span class={`tag ${selectedAccess?.canUse ? "ok" : "warn"}`}>{selectedAccess?.canUse ? "Accès autorisé" : "Permission requise"}</span>
      </div>
    </div>
    {#if app.me?.kind !== "user"}
      <div class="alert" role="status"><strong>Compte de service</strong> — l'émission de credentials Chat est réservée aux comptes utilisateur actifs.</div>
    {:else if !selectedAccess?.canUse}
      <p class="small muted">L'obtention d'un accès Chat requiert la permission <code>shared/chat/use</code>.{adminTarget.kind === "link" ? " Le lien Administration Snikket reste disponible pour votre rôle administrateur." : ""}</p>
    {:else}
      {#if app.chatMeLoading && !chatMe}
        <div class="empty" style="margin-bottom:.75rem">Chargement de vos informations Chat…</div>
      {/if}
      {#if app.chatMeError}
        <div class="alert alert-error" role="alert" style="margin-bottom:.75rem">{app.chatMeError}</div>
      {/if}
      <dl class="kv" style="margin-bottom:.75rem">
        <dt>État du compte</dt>
        <dd>
          {#if chatAccountStatus}
            <span class={`tag ${accountStatusClass(chatAccountStatus)}`}>{chatAccountStatus}</span>
          {:else}
            <span class="tag ok">Accès autorisé</span>
          {/if}
        </dd>
        <dt>JID</dt>
        <dd>
          {#if chatIdentity?.jid}
            <CopyValue value={chatIdentity.jid} label="JID" />
          {:else}
            <span class="small muted">Chargé avec vos informations Chat</span>
          {/if}
        </dd>
        {#if chatIdentity?.username}
          <dt>Nom d'utilisateur</dt><dd><CopyValue value={chatIdentity.username} label="Nom d'utilisateur" /></dd>
        {/if}
        {#if chatIdentity?.domain}
          <dt>Domaine</dt><dd><CopyValue value={chatIdentity.domain} label="Domaine" /></dd>
        {/if}
        {#if chatIdentity?.server}
          <dt>Serveur</dt><dd><CopyValue value={chatIdentity.server} label="Serveur" /></dd>
        {/if}
        {#if chatIdentity}
          <dt>Port client</dt><dd><CopyValue value={String(chatIdentity.clientPort)} label="Port client" /></dd>
          <dt>TLS direct</dt><dd><span class={`tag ${chatIdentity.directTls ? "ok" : "warn"}`}>{chatIdentity.directTls ? "Activé" : "Désactivé"}</span></dd>
        {/if}
        {#if chatUrls.portalUrl}
          <dt>Portail MiniCloud Chat</dt>
          <dd>
            <div class="guide-connection">
              <CopyValue value={chatUrls.portalUrl} label="Portail MiniCloud Chat" />
              <QrButton value={chatUrls.portalUrl} label="Portail MiniCloud Chat" />
            </div>
          </dd>
        {/if}
        {#if chatUrls.webUrl}
          <dt>URL web</dt>
          <dd>
            <div class="guide-connection">
              <CopyValue value={chatUrls.webUrl} label="URL web Chat" />
              <QrButton value={chatUrls.webUrl} label="URL web Chat" />
            </div>
          </dd>
        {/if}
        {#if chatUrls.websocketUrl}
          <dt>WebSocket</dt>
          <dd>
            <div class="guide-connection">
              <CopyValue value={chatUrls.websocketUrl} label="WebSocket XMPP" />
              <QrButton value={chatUrls.websocketUrl} label="WebSocket XMPP" />
            </div>
          </dd>
        {/if}
        {#if chatUrls.boshUrl}
          <dt>BOSH</dt>
          <dd>
            <div class="guide-connection">
              <CopyValue value={chatUrls.boshUrl} label="BOSH XMPP" />
              <QrButton value={chatUrls.boshUrl} label="BOSH XMPP" />
            </div>
          </dd>
        {/if}
        {#if serviceEndpoint}
          <dt>Endpoint du service</dt>
          <dd>
            <div class="guide-connection">
              <CopyValue value={serviceEndpoint} label="Endpoint Chat" />
              <QrButton value={serviceEndpoint} label="Endpoint Chat" />
            </div>
          </dd>
        {/if}
      </dl>
      {#if chatSsoHref}
        <div class="row" style="margin:.5rem 0">
          <a class="btn" href={chatSsoHref} target="_blank" rel="noopener noreferrer">Ouvrir le portail Snikket</a>
          <button class="btn btn-sm" disabled={app.chatMeLoading} onclick={() => actions.loadChatMe(true)}>Rafraîchir</button>
        </div>
      {/if}
      <p class="small muted">Connexion MiniCloud Identity (SSO) ou mot de passe applicatif pour les clients XMPP. Générez un mot de passe applicatif à usage unique pour vous connecter au portail MiniCloud Chat ou à l'application Snikket Android (TLS direct port 5223).</p>
      <div class="alert" role="status" style="margin:.75rem 0">
        <strong>Mot de passe applicatif affiché une seule fois</strong> — demander un nouveau mot de passe applicatif révoque et remplace le précédent.
      </div>
      <div class="row">
        <button class="btn btn-primary" disabled={app.busy || app.chatCredentialLoading} onclick={requestChatCredential}>
          {app.chatCredentialLoading ? "Génération…" : "Générer un mot de passe applicatif"}
        </button>
      </div>
      {#if app.chatCredentialError}
        <div class="alert alert-error" role="alert" style="margin-top:.75rem">{app.chatCredentialError}</div>
      {/if}
      {#if chatCredential && chatDisplay}
        <div class="panel panel-pad" style="margin-top:.75rem;border-color:var(--warn)">
          <div class="section-head">
            <div><strong>Mot de passe applicatif Chat émis</strong><div class="small muted">Émis le {formatDate(chatDisplay.issuedAt)}</div></div>
            <button class="btn btn-sm" onclick={() => actions.clearChatCredential()}>Masquer</button>
          </div>
          <div class="alert" role="alert" style="margin-bottom:.75rem">Le mot de passe ci-dessous n'est affiché qu'une seule fois. Notez-le avant de masquer ce panneau ; demander un nouvel accès le remplacera.</div>
          <dl class="kv">
            <dt>JID</dt><dd><CopyValue value={chatDisplay.jid || chatIdentity?.jid || ""} label="JID" /></dd>
            <dt>Mot de passe</dt><dd><SecretReveal value={chatDisplay.password || ""} label="Mot de passe applicatif" onhide={() => actions.clearChatCredential()} /></dd>
          </dl>
          <div class="actions-row" style="margin-top:.75rem">
            <button class="btn btn-sm btn-primary" onclick={() => actions.copy(formatChatCredentialCopy(chatCredential), "Identifiants XMPP", true)}>Copier les identifiants XMPP</button>
            {#if chatUrls.portalUrl}
              <a class="btn btn-sm" href={chatUrls.portalUrl} target="_blank" rel="noopener noreferrer">Ouvrir le portail MiniCloud Chat</a>
            {/if}
          </div>
          <div class="section-head" style="margin-top:1rem">
            <div><p class="eyebrow">Snikket Android</p><h4>Configuration manuelle</h4></div>
          </div>
          <pre class="log" style="margin:0;white-space:pre-wrap">{chatInstructions}</pre>
        </div>
      {/if}
    {/if}
    <ServiceGuide serviceId="chat" context={chatGuideContext} />
  </div>
{/if}

<style>
  .chat-service-section { scroll-margin-top: 1rem; }
  .chat-service-section:focus { outline: var(--focus-ring); outline-offset: var(--focus-offset); }
</style>
