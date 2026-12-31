<script lang="ts">
  import { serviceAccessLabel } from "../../serviceAccess";
  import { untrack } from "svelte";
  import CopyValue from "../CopyValue.svelte";
  import QrButton from "../QrButton.svelte";
  import SecretReveal from "../SecretReveal.svelte";
  import ServiceGuide from "../ServiceGuide.svelte";
  import { resolvePublicUrl } from "../../urlSafety";
  let { ctrl, service }: { ctrl: any; service: any } = $props();
  const app = $derived(ctrl.app);
  const actions = $derived(ctrl.actions);
  const selectedId = $derived(service?.id || "");
  const isNotifyService = $derived(selectedId === "gotify" || selectedId === "ntfy");
  const selectedAccess = $derived((app.sharedAccess || []).find((a: any) => a.serviceId === selectedId));
  const notifyEntry = $derived((app.notifySelf && selectedId ? app.notifySelf[selectedId] : null) || null);
  const notifyMe = $derived(notifyEntry?.me || null);
  const notifyTokens = $derived(notifyEntry?.tokens || []);
  const notifySecret = $derived(app.notifyTokenSecret && app.notifyTokenSecret.serviceId === selectedId ? app.notifyTokenSecret : null);
  const notifyAppPassword = $derived(app.notifyAppPassword && app.notifyAppPassword.serviceId === selectedId ? app.notifyAppPassword : null);
  const notifyError = $derived(notifyEntry?.error || "");
  const notifyLoading = $derived(!!notifyEntry?.loading);
  const notifyInbox = $derived(app.notifyInbox || null);
  const notifyEndpoint = $derived(resolvePublicUrl(notifyMe?.endpoint || service?.endpoints?.[0] || "", app.publicOrigin));
  const notifySsoUrl = $derived(resolvePublicUrl(notifyMe?.ssoUrl || "", app.publicOrigin));
  const notifyAppPasswordInstance = $derived(resolvePublicUrl(notifyAppPassword?.instance || notifyMe?.endpoint || service?.endpoints?.[0] || "", app.publicOrigin));
  const notifyGuideContext = $derived({
    endpoint: notifyEndpoint,
    ssoUrl: notifySsoUrl,
    username: notifyMe?.username || "",
    topic: selectedId === "ntfy" ? (notifyMe?.personalTopic || notifyAppPassword?.personalTopic || "") : "",
    serviceEndpoint: notifyEndpoint,
    publicOrigin: app.publicOrigin || "",
  });
  let notifyTokenLabel = $state("");
  let lastServiceId = "";

  $effect(() => {
    const sid = selectedId;
    if (lastServiceId && lastServiceId !== sid) notifyTokenLabel = "";
    lastServiceId = sid;
  });
  $effect(() => {
    const sid = selectedId;
    const isUser = app.me?.kind === "user";
    const allowed = !!selectedAccess?.canUse;
    if (isNotifyService && isUser && allowed) untrack(() => { void actions.loadNotifySelf(sid); });
  });
  $effect(() => {
    const isUser = app.me?.kind === "user";
    if (selectedId === "notify-pool" && isUser) untrack(() => { void actions.loadNotifyInbox(); });
  });

  async function createNotifyToken() {
    const label = notifyTokenLabel.trim();
    const out = await actions.createNotifyToken(selectedId, label);
    if (out) notifyTokenLabel = "";
  }
  function accountStatusClass(status: string) {
    const s = String(status || "").toLowerCase();
    if (s === "active") return "ok";
    if (s === "failed") return "danger";
    if (s === "pending" || s === "disabled") return "warn";
    return "";
  }
  function formatNotifyAppPasswordCopy(pw: any) {
    const instance = pw?.instance || notifyMe?.endpoint || service?.endpoints?.[0] || "";
    const username = pw?.username || notifyMe?.username || "";
    const lines = [
      `Service: ${selectedId}`,
      `Instance: ${instance}`,
      `Nom d'utilisateur: ${username}`,
      `Mot de passe: ${pw?.password || ""}`,
    ];
    if (pw?.personalTopic) lines.push(`Topic personnel: ${pw.personalTopic}`);
    return lines.join("\n");
  }
  function formatDate(value: string) {
    if (!value) return "—";
    const date = new Date(value);
    return Number.isNaN(date.getTime()) ? value : date.toLocaleString("fr-FR");
  }
</script>

{#if isNotifyService}
  <div class="panel panel-pad" style="margin-top:1rem">
    <div class="section-head">
      <div><p class="eyebrow">Accès personnel {service.name}</p><h3>Notifications push &amp; jetons personnels</h3></div>
      <div class="row" style="align-items:center">
        {#if notifyMe?.status}<span class={`tag ${accountStatusClass(notifyMe.status)}`}>{notifyMe.status}</span>{/if}
        {#if app.me?.kind === "user" && selectedAccess?.canUse}
          <button class="btn btn-sm" disabled={notifyLoading || app.busy} onclick={() => actions.refreshNotifySelf(selectedId)}>Rafraîchir</button>
        {/if}
      </div>
    </div>
    {#if app.me?.kind !== "user"}
      <div class="alert" role="status">
        <strong>Compte de service</strong> — la gestion des jetons personnels Gotify/ntfy est réservée aux comptes utilisateur. Aucun jeton n'est accessible depuis ce compte.
      </div>
    {:else if !selectedAccess?.canUse}
      <p class="small muted">La gestion de vos accès de notification requiert la permission <code>shared/notify/use</code> et un compte de notification actif.</p>
    {:else}
      {#if notifyError}
        <div class="alert alert-error" role="alert" style="margin-bottom:.75rem">{notifyError}</div>
      {/if}
      {#if notifyLoading && !notifyMe}
        <div class="empty">Chargement de votre accès {service.name}…</div>
      {:else if notifyMe}
        <dl class="kv">
          <dt>Endpoint</dt>
          <dd>
            {#if notifyEndpoint}
              <div class="guide-connection">
                <CopyValue value={notifyEndpoint} label="Endpoint notifications" />
                <QrButton value={notifyEndpoint} label="Endpoint notifications" />
              </div>
            {:else}
              <span class="small muted">—</span>
            {/if}
          </dd>
          <dt>Nom d'utilisateur</dt><dd><CopyValue value={notifyMe.username || ""} label="Nom d'utilisateur" /></dd>
          <dt>État du compte</dt><dd><span class={`tag ${accountStatusClass(notifyMe.status)}`}>{notifyMe.status || "Inconnu"}</span></dd>
          <dt>SSO MiniCloud Identity</dt>
          <dd>
            {#if notifyMe.ssoSupported && notifyMe.ssoUrl}
              <a class="btn btn-sm btn-primary" href={notifyMe.ssoUrl} target="_blank" rel="noopener noreferrer">{serviceAccessLabel(selectedId)}</a>
              {#if notifySsoUrl}
                <div style="margin-top:.35rem"><CopyValue value={notifySsoUrl} label="Lien SSO" /></div>
              {/if}
              {#if selectedId === "ntfy"}
                <div class="small muted" style="margin-top:.35rem">L'accès direct à <code>{notifyEndpoint || "ntfy"}</code> ouvre le formulaire local ntfy, qui n'accepte pas les comptes MiniCloud. Utilisez ce bouton SSO : il dépose le jeton dans ce navigateur puis ouvre votre topic personnel.</div>
              {/if}
            {:else}
              <span class="small muted">SSO indisponible.</span>
            {/if}
          </dd>
          {#if selectedId === "ntfy"}
            <dt>Topic personnel</dt><dd><CopyValue value={notifyMe.personalTopic || ""} label="Topic personnel" /></dd>
            <dt>ACL ntfy</dt>
            <dd>
              {#if notifyMe.acl?.length}
                <div class="row">
                  {#each notifyMe.acl as rule, i (rule.topic || rule.permission || i)}
                    <span class="tag">{rule.topic || "—"} · {rule.permission || "—"}</span>
                  {/each}
                </div>
              {:else}
                <span class="small muted">Aucune ACL retournée.</span>
              {/if}
            </dd>
          {/if}
        </dl>
      {:else if !notifyError}
        <div class="empty">Accès de notification non chargé.</div>
      {/if}

      {#if selectedId === "ntfy"}
        <div class="panel panel-pad" style="margin-top:1rem">
          <div class="section-head">
            <div><p class="eyebrow">Applications mobiles</p><h4>Mot de passe applicatif (applications mobiles)</h4></div>
          </div>
          <p class="small muted">Pour les applications mobiles sans OIDC (ntfy Android, clients HTTP Basic). Le mot de passe est généré aléatoirement, configuré sur votre compte ntfy et affiché une seule fois ; une nouvelle génération invalide le précédent.</p>
          <div class="row" style="margin-top:.75rem">
            <button class="btn btn-primary" disabled={app.busy || notifyLoading} onclick={() => actions.createNotifyApplicationPassword(selectedId)}>
              {app.busy ? "Génération…" : "Générer un mot de passe applicatif"}
            </button>
          </div>
          {#if notifyAppPassword}
            <div class="panel panel-pad" style="margin-top:.75rem;border-color:var(--warn)" role="status">
              <div class="section-head">
                <div><strong>Mot de passe applicatif ntfy affiché une seule fois</strong></div>
                <button class="btn btn-sm" onclick={() => actions.clearNotifyAppPassword()}>Masquer</button>
              </div>
              <div class="alert" role="alert" style="margin-bottom:.5rem">Affiché une seule fois — copiez-le maintenant ; il ne sera plus jamais relu. Une nouvelle génération invalide et remplace ce mot de passe.</div>
              <dl class="kv">
                <dt>Instance</dt><dd><CopyValue value={notifyAppPasswordInstance} label="Instance" /></dd>
                <dt>Nom d'utilisateur</dt><dd><CopyValue value={notifyAppPassword.username || notifyMe?.username || ""} label="Nom d'utilisateur" /></dd>
                <dt>Mot de passe</dt><dd><SecretReveal value={notifyAppPassword.password || ""} label="Mot de passe applicatif" onhide={() => actions.clearNotifyAppPassword()} /></dd>
                {#if notifyAppPassword.personalTopic}
                  <dt>Topic personnel</dt><dd><CopyValue value={notifyAppPassword.personalTopic} label="Topic personnel" /></dd>
                {/if}
              </dl>
              <div class="row" style="margin-top:.5rem">
                <button class="btn btn-sm btn-primary" onclick={() => actions.copy(formatNotifyAppPasswordCopy(notifyAppPassword), "Identifiants ntfy", true)}>Copier les identifiants</button>
              </div>
            </div>
          {/if}
        </div>
      {/if}

      {#if notifySecret}
        <div class="panel panel-pad" style="margin-top:.75rem;border-color:var(--warn)" role="status">
          <div class="section-head">
            <div><strong>{notifySecret.operation === "rotated" ? "Jeton rotationné" : "Jeton créé"} — secret affiché une seule fois</strong><div class="small muted">Libellé : {notifySecret.label} · ID <span class="mono">{notifySecret.tokenId}</span></div></div>
            <button class="btn btn-sm" onclick={() => actions.clearNotifyTokenSecret()}>Masquer</button>
          </div>
          <div class="alert" role="alert" style="margin-bottom:.5rem">Copiez ce jeton maintenant : il ne sera plus jamais affiché par MiniCloud. Ne le partagez pas et ne le stockez pas dans un fichier non protégé.</div>
          <SecretReveal value={notifySecret.token} label="Jeton personnel" onhide={() => actions.clearNotifyTokenSecret()} />
        </div>
      {/if}

      {#if notifyMe}
        <div class="section-head" style="margin-top:1rem">
          <div><p class="eyebrow">Jetons personnels</p><h4>Mes jetons {service.name}</h4></div>
          <span class="tag">{notifyTokens.length}</span>
        </div>
        <div class="row" style="margin-bottom:.75rem;align-items:flex-end">
          <div class="field" style="flex:1">
            <label for="notify-token-label">Libellé du nouveau jeton (optionnel)</label>
            <input id="notify-token-label" class="input" bind:value={notifyTokenLabel} placeholder="Ex. Téléphone, CI…" aria-label="Libellé du nouveau jeton" maxlength="128" />
          </div>
          <button class="btn btn-primary" disabled={app.busy || notifyLoading} onclick={createNotifyToken}>Créer un jeton</button>
        </div>
        {#if notifyLoading}
          <div class="empty">Chargement des jetons…</div>
        {:else if !notifyTokens.length}
          <div class="empty">Aucun jeton personnel. Créez-en un pour configurer une application de notification.</div>
        {:else}
          <div class="table-wrap"><table class="table">
            <thead><tr><th>Libellé</th><th>Créé</th><th>Mis à jour</th><th>ID</th><th></th></tr></thead>
            <tbody>
              {#each notifyTokens as token (token.id || token.tokenId)}
                <tr>
                  <td><strong>{token.label || "—"}</strong></td>
                  <td class="small muted">{formatDate(token.createdAt)}</td>
                  <td class="small muted">{formatDate(token.updatedAt)}</td>
                  <td class="mono small">{token.id}</td>
                  <td>
                    <div class="actions-row">
                      <button class="btn btn-sm" disabled={app.busy} onclick={() => actions.confirmRotateNotifyToken(selectedId, token)}>Rotationner</button>
                      <button class="btn btn-danger btn-sm" disabled={app.busy} onclick={() => actions.confirmRevokeNotifyToken(selectedId, token)}>Révoquer</button>
                    </div>
                  </td>
                </tr>
              {/each}
            </tbody>
          </table></div>
        {/if}
        <p class="small muted" style="margin-top:.75rem">Les secrets des jetons ne sont jamais listés ni mis en cache ; ils ne sont retournés qu'à la création ou à la rotation.</p>
      {/if}
    {/if}
    <ServiceGuide serviceId={selectedId} context={notifyGuideContext} />
  </div>
{:else if selectedId === "notify-pool"}
  <div class="panel panel-pad" style="margin-top:1rem">
    <div class="section-head">
      <div><p class="eyebrow">MiniCloud Notify</p><h3>Ma boîte de notifications</h3></div>
      <div class="row" style="align-items:center">
        <span class="tag">{notifyInbox?.messageCount ?? 0}</span>
        {#if app.me?.kind === "user"}
          <button class="btn btn-sm" disabled={app.notifyInboxLoading} onclick={() => actions.refreshNotifyInbox()}>Rafraîchir</button>
        {/if}
      </div>
    </div>
    {#if app.me?.kind !== "user"}
      <div class="alert" role="status"><strong>Compte de service</strong> — la boîte de notifications est réservée aux comptes utilisateur. Utilisez les canaux et l'API Notify pour les intégrations de service.</div>
    {:else}
      {#if app.notifyInboxError}
        <div class="alert alert-error" role="alert" style="margin-bottom:.75rem">{app.notifyInboxError}</div>
      {/if}
      {#if app.notifyInboxLoading && !app.notifyInbox}
        <div class="empty">Chargement de vos notifications…</div>
      {:else if !app.notifyInbox?.items?.length}
        <div class="empty">Aucune notification pour votre compte.</div>
      {:else}
        <p class="small muted">Messages ciblés et diffusés visibles par votre compte ({app.notifyInbox.messageCount} message(s)).</p>
        <div class="stack" style="gap:8px">
          {#each app.notifyInbox.items as item, i (item.uid || item.id || item.timestamp || i)}
            <div class="panel panel-pad">
              <div class="row" style="justify-content:space-between;align-items:center">
                <strong>{item.title || "Sans titre"}</strong>
                <span class="tag">{item.channel || "inbox"}</span>
              </div>
              <p class="small" style="white-space:pre-wrap;margin:.4rem 0">{item.message || ""}</p>
              <div class="small muted">
                Ressource <span class="mono">{item.resourceName || item.resourceUid || "—"}</span>
                {#if item.createdAt || item.timestamp} · {formatDate(item.createdAt || item.timestamp)}{/if}
                {#if item.audience} · audience <span class="mono">{item.audience}</span>{/if}
              </div>
            </div>
          {/each}
        </div>
      {/if}
    {/if}
  </div>
{/if}
