<script lang="ts">
  import { onMount, untrack } from "svelte";
  import ScreenHeader from "../components/ScreenHeader.svelte";
  import { formatBitrate, formatBytes, formatHandshakeAge, formatPing, vpnPeerStatus } from "../vpnStatus";
  import Pagination from "../components/Pagination.svelte";
  import { normalizeWireGuardConfig, validateWireGuardConfig, wireGuardQrSvg } from "../wireguard";
  import {
    buildMeetCreatePayload,
    buildMeetEditDraft,
    buildMeetPatchPayload,
    formatSnikketAndroidInstructions,
    formatChatCredentialCopy,
    normalizeChatCredential,
  } from "../platformSurfaces";
  let { ctrl }: { ctrl: any } = $props();
  const app = $derived(ctrl.app);
  const actions = $derived(ctrl.actions);
  const sharedServiceIds = ["chat", "meet", "drive", "vpn", "git", "gotify", "ntfy"];
  onMount(() => {
    void actions.loadJobs();
    return () => actions.clearPlatformSecrets?.();
  });
  let selectedId = $state("");
  let selectedEndpoint = $state("");
  let meetingTitle = $state("");
  let meetingLobby = $state(true);
  let meetingPassword = $state("");
  let meetingExpiresInMinutes = $state(60);
  let meetingMaxParticipants = $state("");
  let meetingFormError = $state("");
  let meetingEditTitle = $state("");
  let meetingEditLobby = $state(true);
  let meetingEditPassword = $state("");
  let meetingEditClearPassword = $state(false);
  let meetingEditExpiresInMinutes = $state<any>("");
  let meetingEditExpiryEdited = $state(false);
  let meetingEditError = $state("");
  let notifyTokenLabel = $state("");
  let lastSelectedServiceId = "";
  const PASSWORD_FIELD = "password";
  let jobsPage = $state(1);
  const jobsPageSize = 10;
  const jobs = $derived(app.jobs || []);
  const pagedJobs = $derived(jobs.slice((jobsPage - 1) * jobsPageSize, jobsPage * jobsPageSize));
  const runs = $derived(app.jobRuns || []);
  const selectedConfig = $derived((app.sharedConfigs && selectedId ? app.sharedConfigs[selectedId] : null) || null);
  let configEnabled = $state(true);
  let configAutoProvision = $state(true);
  let configMaxParticipants = $state(0);
  let configDefaultQuota = $state(0);
  let configEndpoint = $state("");
  $effect(() => {
    const cfg = selectedConfig;
    if (!cfg) return;
    configEnabled = cfg.enabled ?? true;
    configAutoProvision = cfg.autoProvision ?? true;
    configMaxParticipants = cfg.maxParticipants ?? 0;
    configDefaultQuota = cfg.defaultQuota ?? 0;
    configEndpoint = cfg.endpoint || "";
  });
  async function saveConfig() {
    if (!selectedId) return;
    const payload: Record<string, any> = {
      enabled: configEnabled,
      autoProvision: configAutoProvision,
      maxParticipants: Number(configMaxParticipants) || 0,
      defaultQuota: Number(configDefaultQuota) || 0,
    };
    if (configEndpoint.trim()) payload.endpoint = configEndpoint.trim();
    await actions.saveSharedServiceConfig(selectedId, payload);
  }
  const categories = $derived.by(() => {
    const map = new Map<string, any[]>();
    for (const svc of app.platformServices || []) {
      const key = svc.category || "Autres";
      if (!map.has(key)) map.set(key, []);
      map.get(key)!.push(svc);
    }
    return Array.from(map.entries());
  });
  const selected = $derived((app.platformServices || []).find((s: any) => s.id === selectedId));
  const selectedAccess = $derived((app.sharedAccess || []).find((a: any) => a.serviceId === selectedId));
  const selectedAccounts = $derived((app.sharedAccounts && selectedId ? app.sharedAccounts[selectedId] : []) || []);
  const selectedAccountsPage = $derived(app.sharedAccountsPages?.[selectedId] || null);
  const sharedAccessItems = $derived(app.sharedAccess || []);
  const meetings = $derived(app.sharedMeetings || []);
  const isSharedService = $derived(sharedServiceIds.includes(selectedId));
  const isNotifyService = $derived(selectedId === "gotify" || selectedId === "ntfy");
  const notifyEntry = $derived((app.notifySelf && selectedId ? app.notifySelf[selectedId] : null) || null);
  const notifyMe = $derived(notifyEntry?.me || null);
  const notifyTokens = $derived(notifyEntry?.tokens || []);
  const notifySecret = $derived(app.notifyTokenSecret && app.notifyTokenSecret.serviceId === selectedId ? app.notifyTokenSecret : null);
  const notifyError = $derived(notifyEntry?.error || "");
  const notifyLoading = $derived(!!notifyEntry?.loading);
  const notifyInbox = $derived(app.notifyInbox || null);
  const chatCredential = $derived(app.chatCredential || null);
  const chatDisplay = $derived(chatCredential ? normalizeChatCredential(chatCredential) : null);
  const chatInstructions = $derived(chatCredential ? formatSnikketAndroidInstructions(chatCredential) : "");
  $effect(() => {
    if (selectedId === "vpn") void actions.loadVpn();
  });
  $effect(() => {
    const current = selectedId;
    if (lastSelectedServiceId && lastSelectedServiceId !== current) {
      actions.clearPlatformSecrets?.();
      notifyTokenLabel = "";
      meetingFormError = "";
    }
    lastSelectedServiceId = current;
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
  $effect(() => {
    const m = app.selectedMeeting;
    if (!m) return;
    meetingEditTitle = m.title || "";
    meetingEditLobby = !!m.lobby;
    meetingEditPassword = "";
    meetingEditClearPassword = false;
    meetingEditExpiresInMinutes = "";
    meetingEditExpiryEdited = false;
    meetingEditError = "";
  });
  async function createMeeting() {
    const draft = {
      title: meetingTitle,
      lobby: meetingLobby,
      [PASSWORD_FIELD]: meetingPassword,
      expiresInMinutes: meetingExpiresInMinutes,
      maxParticipants: meetingMaxParticipants,
    };
    const validation = buildMeetCreatePayload(draft);
    if (validation.error) { meetingFormError = validation.error; return; }
    meetingFormError = "";
    const out = await actions.createSharedMeeting(draft);
    if (!out) { meetingFormError = app.error || "Création de la réunion impossible."; return; }
    meetingTitle = "";
    meetingLobby = true;
    meetingPassword = "";
    meetingExpiresInMinutes = 60;
    meetingMaxParticipants = "";
  }
  async function saveMeetingEdit() {
    const uid = app.selectedMeeting?.uid;
    if (!uid) return;
    const draft = buildMeetEditDraft({
      title: meetingEditTitle,
      lobby: meetingEditLobby,
      [PASSWORD_FIELD]: meetingEditPassword,
      clearPassword: meetingEditClearPassword,
      expiresInMinutes: meetingEditExpiresInMinutes,
      expiryEdited: meetingEditExpiryEdited,
    });
    const validation = buildMeetPatchPayload(draft);
    if (validation.error) { meetingEditError = validation.error; return; }
    meetingEditError = "";
    const out = await actions.updateSharedMeeting(uid, draft);
    if (!out) meetingEditError = app.error || "Mise à jour de la réunion impossible.";
  }
  async function createNotifyToken() {
    const label = notifyTokenLabel.trim();
    const out = await actions.createNotifyToken(selectedId, label);
    if (out) notifyTokenLabel = "";
  }
  async function requestChatCredential() {
    await actions.requestChatCredential();
  }
  const allowedLabel = $derived.by(() => accessLabel(selectedAccess));
  const rights = $derived.by(() => rightLabels(selectedAccess));
  $effect(() => {
    if (!app.platformServices?.length) return;
    const requested = app.route?.service || (typeof window !== "undefined" ? new URLSearchParams(window.location.search).get("service") || "" : "");
    if (!selectedId) {
      const matched = requested ? app.platformServices.find((s: any) => s.id === requested) : null;
      const first = matched || app.platformServices[0];
      selectedId = first.id;
      selectedEndpoint = first.endpoints?.[0] || "";
    } else if (requested && requested !== selectedId) {
      const matched = app.platformServices.find((s: any) => s.id === requested);
      if (matched) {
        selectedId = matched.id;
        selectedEndpoint = matched.endpoints?.[0] || "";
      }
    }
  });
  function selectService(svc: any) {
    selectedId = svc.id;
    selectedEndpoint = svc.endpoints?.[0] || "";
    actions.selectPlatformService?.(svc.id);
  }
  function selectAccessService(serviceId: string) {
    const svc = (app.platformServices || []).find((s: any) => s.id === serviceId);
    if (svc) selectService(svc);
  }
  function accessAllowed(a: any) {
    return !!(a && (a.canUse || a.canCreate || a.canConnect || a.canManageOwn));
  }
  function accessLabel(a: any) {
    if (!a) return "Aucun accès";
    if (accessAllowed(a)) return "Accès autorisé";
    return "Permission requise";
  }
  function rightLabels(a: any) {
    const labels: { key: string; label: string }[] = [];
    if (a?.canUse) labels.push({ key: "use", label: "Utiliser" });
    if (a?.canCreate) labels.push({ key: "create", label: "Créer" });
    if (a?.canConnect) labels.push({ key: "connect", label: "Se connecter" });
    if (a?.canManageOwn) labels.push({ key: "own", label: "Gérer mes accès" });
    return labels;
  }
  function serviceName(id: string) {
    return (app.platformServices || []).find((s: any) => s.id === id)?.name || id;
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
  const vpnAccess = $derived((app.sharedAccess || []).find((a: any) => a.serviceId === "vpn"));
  const vpnAccounts = $derived((app.sharedAccounts && app.sharedAccounts.vpn) || []);
  const vpnPeers = $derived(app.vpnPeers || []);
  const vpnConfigText = $derived(app.vpnPeerConfig?.config ? normalizeWireGuardConfig(app.vpnPeerConfig.config) : "");
  const vpnConfigError = $derived(vpnConfigText ? validateWireGuardConfig(vpnConfigText) : "configuration absente");
  const vpnQrSvg = $derived(!vpnConfigError ? wireGuardQrSvg(vpnConfigText) : "");
  let vpnPeerName = $state("");
  async function createVPNPeer() {
    const out = await actions.createVPNPeer(vpnPeerName.trim());
    if (out) vpnPeerName = "";
  }
  function healthStatusClass(status: string) {
    const s = String(status || "").toLowerCase();
    if (s === "ok") return "ok";
    if (s === "degraded") return "warn";
    if (s === "unavailable" || s === "failed") return "danger";
    return "";
  }
  function jobStatusClass(status: string) {
    const s = String(status || "").toLowerCase();
    if (s === "succeeded") return "ok";
    if (s === "failed") return "danger";
    if (s === "pending" || s === "queued" || s === "running") return "warn";
    return "";
  }
</script>

<ScreenHeader eyebrow="Plateforme" title="Services MiniCloud" description="Services communs partagés hors souscription, comptes, réunions et accès effectifs." actionLabel="Copier l'endpoint sélectionné" onaction={() => selectedEndpoint && actions.copy(selectedEndpoint, "Endpoint")} actionDisabled={!selectedEndpoint} />

<div class="row" style="margin-bottom:1rem">
  <button class="btn" onclick={() => actions.navigate("/platform/messaging-dns")}>Messagerie &amp; DNS</button>
  <button class="btn" onclick={() => actions.navigate("/vpn")}>VPN</button>
</div>

<div class="grid cols-2">
  <section class="panel panel-pad">
    <h2>Services communs</h2>
    {#if !categories.length}<div class="empty">Aucun service commun.</div>{/if}
    <div class="stack">
      {#each categories as [category, services]}
        <div>
          <p class="eyebrow">{category}</p>
          <div class="stack" style="gap:6px">
            {#each services as svc}
              <button class="result-row btn wrap" style={`text-align:left;justify-content:space-between;width:100%;${selectedId === svc.id ? "border-color:var(--accent)" : ""}`} onclick={() => selectService(svc)}>
                <span><strong>{svc.name}</strong><div class="small muted">{svc.description}</div></span>
                <span class="tag">{svc.shared ? "Partagé" : "Service"}</span>
              </button>
            {/each}
          </div>
        </div>
      {/each}
    </div>

    <div style="margin-top:1rem">
      <div class="section-head">
        <div><p class="eyebrow">Droits effectifs</p><h3>Mes accès aux services</h3></div>
        {#if app.sharedPrincipalUid}<span class="small muted mono">{app.sharedPrincipalUid}</span>{/if}
      </div>
      {#if !sharedAccessItems.length}
        <div class="empty">Aucun accès effectif retourné par l'API.</div>
      {:else}
        <div class="stack" style="gap:6px">
          {#each sharedAccessItems as access}
            <button class="result-row btn wrap" style={`text-align:left;justify-content:space-between;width:100%;${selectedId === access.serviceId ? "border-color:var(--accent)" : ""}`} onclick={() => selectAccessService(access.serviceId)}>
              <span><strong>{serviceName(access.serviceId)}</strong><div class="small muted">{rightLabels(access).map((r) => r.label).join(" · ") || "Aucun droit"}</div></span>
              <span class={`tag ${accessAllowed(access) ? "ok" : "warn"}`}>{accessLabel(access)}</span>
            </button>
          {/each}
        </div>
      {/if}
    </div>
  </section>
  <section class="panel panel-pad">
    {#if !selected}
      <div class="empty">Sélectionnez un service pour voir ses endpoints.</div>
    {:else}
      <p class="eyebrow">Inspecteur</p>
      <h2>{selected.name}</h2>
      <p class="muted small">{selected.description}</p>
      <dl class="kv">
        <dt>Identifiant</dt><dd class="mono">{selected.id}</dd>
        <dt>Catégorie</dt><dd>{selected.category}</dd>
        <dt>Portée</dt><dd>{selected.scope || "platform"}</dd>
        {#if selected.capabilities?.length}<dt>Capacités</dt><dd>{#each selected.capabilities as c}<span class="tag">{c}</span>{/each}</dd>{/if}
      </dl>
      <div class="section-head" style="margin-top:1rem">
        <h3>Endpoints</h3>
        {#if selected.endpointSource}<span class="tag">{selected.endpointSource}</span>{/if}
      </div>
      <div class="stack" style="gap:6px">
        {#each selected.endpoints || [] as endpoint}
          <button class="btn wrap" style={`justify-content:space-between;text-align:left;width:100%;${selectedEndpoint === endpoint ? "border-color:var(--accent)" : ""}`} onclick={() => (selectedEndpoint = endpoint)}>
            <span class="mono small">{endpoint}</span>
            {#if selectedEndpoint === endpoint}<span class="tag ok">Sélectionné</span>{/if}
          </button>
        {/each}
      </div>
      {#if selected.alternativeEndpoints?.length}
        <h3 style="margin-top:1rem">URLs alternatives</h3>
        <div class="stack" style="gap:6px">
          {#each selected.alternativeEndpoints as endpoint}
            <button class="btn wrap" style={`justify-content:space-between;text-align:left;width:100%;${selectedEndpoint === endpoint ? "border-color:var(--accent)" : ""}`} onclick={() => (selectedEndpoint = endpoint)}>
              <span class="mono small">{endpoint}</span>
              {#if selectedEndpoint === endpoint}<span class="tag ok">Sélectionné</span>{:else}<span class="tag">Alternative</span>{/if}
            </button>
          {/each}
        </div>
      {/if}
      <div class="panel panel-pad" style="margin-top:1rem">
        <p class="eyebrow">Mon accès</p>
        <div class="row" style="justify-content:space-between;align-items:center">
          <span class="small">Droits effectifs pour {selected.name}</span>
          <span class={`tag ${accessAllowed(selectedAccess) ? "ok" : "warn"}`}>{allowedLabel}</span>
        </div>
        {#if rights.length}
          <div class="row" style="margin-top:.5rem">
            {#each rights as right}<span class="tag ok">{right.label}</span>{/each}
          </div>
        {/if}
      </div>

      {#if selected.id === "dbstudio"}
        <div class="panel panel-pad" style="margin-top:1rem">
          <div class="section-head">
            <div><p class="eyebrow">Base de données</p><h3>MiniCloud Database Studio</h3></div>
            <span class={`tag ${app.dbstudio?.status?.state === "ok" ? "ok" : "warn"}`}>{app.dbstudio?.status?.state || "non configuré"}</span>
          </div>
          <p class="small muted">LibreDB Studio déployé par MiniCloud en mode gouvernance : connexions en lecture seule dérivées des droits RBAC, credentials scellés côté serveur.</p>
          <dl class="kv">
            <dt>URL publique</dt><dd class="mono small break">{app.dbstudio?.effectiveUrl || selected.endpoints?.[0] || "—"}</dd>
            <dt>Gouvernance</dt><dd>{app.dbstudio?.config?.governanceSchema || "bridge"}</dd>
            <dt>Statut</dt><dd>{app.dbstudio?.status?.message || (app.dbstudio?.config?.enabled ? "configuré" : "désactivé")}</dd>
            <dt>Canari</dt><dd>{app.dbstudio?.status?.canaryOk ? "OK" : "non vérifié"}</dd>
          </dl>
          {#if selectedAccess?.canUse && app.dbstudio?.config?.enabled && app.dbstudio?.effectiveUrl}
            <div class="row" style="margin-top:.75rem">
              <a class="btn btn-primary" href={app.dbstudio.effectiveUrl} target="_blank" rel="noopener noreferrer">Ouvrir DB Studio</a>
            </div>
            {#if app.dbstudioConnections?.length}
              <div class="table-wrap" style="margin-top:.75rem">
                <table class="table">
                  <thead><tr><th>Base</th><th>Ressource</th><th>Moteur</th><th>Groupe</th><th>Accès</th></tr></thead>
                  <tbody>
                    {#each app.dbstudioConnections as connection}
                      <tr>
                        <td><strong>{connection.name}</strong><div class="small muted mono">{connection.database}</div></td>
                        <td class="small">{connection.project || "—"} / {connection.resourceGroup || "—"} / {connection.resource || "—"}</td>
                        <td><span class="tag">{connection.engine}</span></td>
                        <td class="small muted">{connection.group || "—"}</td>
                        <td><span class="tag ok">Lecture seule</span></td>
                      </tr>
                    {/each}
                  </tbody>
                </table>
              </div>
            {:else}
              <p class="small muted" style="margin-top:.5rem">Aucune base SQL autorisée pour votre compte.</p>
            {/if}
          {:else if !selectedAccess?.canUse}
            <p class="small muted" style="margin-top:.75rem">Permission <code>shared/dbstudio/use</code> requise.</p>
          {/if}
        </div>
      {/if}

      {#if isSharedService}
        <div class="panel panel-pad" style="margin-top:1rem">
          <div class="section-head">
            <div><p class="eyebrow">Registre automatique</p><h3>Comptes {selected.name}</h3></div>
            <span class="tag">{selectedAccounts.length}</span>
          </div>
          {#if !selectedAccounts.length}
            <div class="empty">Aucun compte visible pour ce service.</div>
          {:else}
            <div class="table-wrap"><table class="table">
              <thead><tr><th>Principal</th><th>Identifiant externe</th><th>État</th><th>Dernière synchro</th></tr></thead>
              <tbody>
                {#each selectedAccounts as account}
                  <tr>
                    <td class="mono small">{account.principalUid || "—"}</td>
                    <td class="mono small break">{account.externalId || "—"}</td>
                    <td><span class={`tag ${accountStatusClass(account.status)}`}>{account.status || "Inconnu"}</span>{#if account.lastError}<div class="small muted">{account.lastError}</div>{/if}</td>
                    <td class="small muted">{formatDate(account.lastSyncedAt)}</td>
                  </tr>
                {/each}
              </tbody>
            </table></div>
            <Pagination page={1} pageSize={selectedAccountsPage?.limit ?? 10} loaded={selectedAccounts.length} total={selectedAccountsPage?.total ?? selectedAccounts.length} hasMore={!!selectedAccountsPage?.hasMore} loading={!!app.sectionLoading?.platform} label="comptes" onloadmore={() => actions.loadMoreSharedAccounts(selectedId)} />
          {/if}
        </div>
      {/if}

      {#if selected.id === "git"}
        <div class="panel panel-pad" style="margin-top:1rem">
          <div class="section-head">
            <div><p class="eyebrow">MiniCloud Git</p><h3>Forgejo SaaS</h3></div>
            <span class={`tag ${selectedAccess?.canUse ? "ok" : "warn"}`}>{selectedAccess?.canUse ? "Accès autorisé" : "Permission requise"}</span>
          </div>
          <p class="small muted">Les comptes, groupes effectifs et rôles Git sont synchronisés depuis MiniCloud Identity par le job <code>directory-sync-shared</code>.</p>
          {#if selectedAccess?.canUse && selectedEndpoint}
            <div class="row">
              <a class="btn btn-primary" href={selectedEndpoint} target="_blank" rel="noopener noreferrer">Ouvrir Git</a>
            </div>
          {:else if !selectedAccess?.canUse}
            <p class="small muted">Permission <code>shared/git/use</code> requise.</p>
          {/if}
        </div>
      {/if}

      {#if isNotifyService}
        <div class="panel panel-pad" style="margin-top:1rem">
          <div class="section-head">
            <div><p class="eyebrow">Accès personnel {selected.name}</p><h3>Notifications push &amp; jetons personnels</h3></div>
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
              <div class="empty">Chargement de votre accès {selected.name}…</div>
            {:else if notifyMe}
              <dl class="kv">
                <dt>Endpoint</dt><dd class="mono small break">{notifyMe.endpoint || selectedEndpoint || "—"}</dd>
                <dt>Nom d'utilisateur</dt><dd class="mono small">{notifyMe.username || "—"}</dd>
                <dt>État du compte</dt><dd><span class={`tag ${accountStatusClass(notifyMe.status)}`}>{notifyMe.status || "Inconnu"}</span></dd>
                <dt>SSO MiniCloud Identity</dt>
                <dd>
                  {#if notifyMe.ssoSupported && notifyMe.ssoUrl}
                    <a class="btn btn-sm btn-primary" href={notifyMe.ssoUrl} target="_blank" rel="noopener noreferrer">Se connecter à {selected.name} via SSO</a>
                    <div class="small muted mono break" style="margin-top:.35rem">{notifyMe.ssoUrl}</div>
                    {#if selectedId === "ntfy"}
                      <div class="small muted" style="margin-top:.35rem">L'accès direct à <code>{notifyMe.endpoint || selectedEndpoint || "ntfy"}</code> ouvre le formulaire local ntfy, qui n'accepte pas les comptes MiniCloud. Utilisez ce bouton SSO : il dépose le jeton dans ce navigateur puis ouvre votre topic personnel.</div>
                    {/if}
                  {:else}
                    <span class="small muted">SSO indisponible.</span>
                  {/if}
                </dd>
                {#if selectedId === "ntfy"}
                  <dt>Topic personnel</dt><dd class="mono small break">{notifyMe.personalTopic || "—"}</dd>
                  <dt>ACL ntfy</dt>
                  <dd>
                    {#if notifyMe.acl?.length}
                      <div class="row">
                        {#each notifyMe.acl as rule}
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

            {#if notifySecret}
              <div class="panel panel-pad" style="margin-top:.75rem;border-color:var(--warn)" role="status">
                <div class="section-head">
                  <div><strong>{notifySecret.operation === "rotated" ? "Jeton rotationné" : "Jeton créé"} — secret affiché une seule fois</strong><div class="small muted">Libellé : {notifySecret.label} · ID <span class="mono">{notifySecret.tokenId}</span></div></div>
                  <button class="btn btn-sm" onclick={() => actions.clearNotifyTokenSecret()}>Masquer</button>
                </div>
                <div class="alert" role="alert" style="margin-bottom:.5rem">Copiez ce jeton maintenant : il ne sera plus jamais affiché par MiniCloud. Ne le partagez pas et ne le stockez pas dans un fichier non protégé.</div>
                <pre class="log" style="margin:0;user-select:all">{notifySecret.token}</pre>
                <div class="row" style="margin-top:.5rem">
                  <button class="btn btn-sm btn-primary" onclick={() => actions.copy(notifySecret.token, "Jeton personnel")}>Copier le jeton</button>
                </div>
              </div>
            {/if}

            {#if notifyMe}
              <div class="section-head" style="margin-top:1rem">
                <div><p class="eyebrow">Jetons personnels</p><h4>Mes jetons {selected.name}</h4></div>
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
                    {#each notifyTokens as token}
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
        </div>
      {/if}

      {#if selected.id === "notify-pool"}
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
                {#each app.notifyInbox.items as item}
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

      {#if selected.id === "chat"}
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

      {#if selected.id === "meet"}
        <div class="panel panel-pad" style="margin-top:1rem">
          <div class="section-head">
            <div><p class="eyebrow">MiniCloud Meet</p><h3>Réunions</h3></div>
            <span class="tag">{meetings.length}</span>
          </div>
          {#if selectedAccess?.canCreate}
            <div class="panel panel-pad" style="margin-bottom:.75rem">
              <p class="eyebrow">Nouvelle réunion</p>
              <div class="grid cols-2">
                <div class="field"><label for="meet-create-title">Titre de la réunion</label><input id="meet-create-title" class="input" bind:value={meetingTitle} placeholder="Titre de la réunion" aria-label="Titre de la réunion" maxlength="255" /></div>
                <div class="field"><label for="meet-create-expires">Durée (minutes, 5 à 480)</label><input id="meet-create-expires" class="input" type="number" min="5" max="480" bind:value={meetingExpiresInMinutes} aria-label="Durée de la réunion en minutes" /></div>
                <div class="field"><label for="meet-create-password">Mot de passe (optionnel)</label><input id="meet-create-password" class="input" type="password" autocomplete="new-password" bind:value={meetingPassword} placeholder="Aucun si vide" aria-label="Mot de passe de la réunion" maxlength="256" /></div>
                <div class="field"><label for="meet-create-max">Participants max (optionnel)</label><input id="meet-create-max" class="input" type="number" min="1" bind:value={meetingMaxParticipants} placeholder="Quota par défaut" aria-label="Nombre maximal de participants" /></div>
                <label class="row" style="gap:6px"><input type="checkbox" bind:checked={meetingLobby} /> Lobby activé (les invités attendent l'acceptation du modérateur)</label>
              </div>
              {#if meetingFormError}<div class="alert alert-error" role="alert" style="margin:.5rem 0">{meetingFormError}</div>{/if}
              <div class="row" style="margin-top:.5rem">
                <button class="btn btn-primary" disabled={app.busy || !meetingTitle.trim()} onclick={createMeeting}>Créer une réunion</button>
              </div>
            </div>
          {:else}
            <p class="small muted">La création de réunion requiert la permission <code>shared/meet/create</code>.</p>
          {/if}
          {#if app.createdMeeting}
            <div class="panel panel-pad" style="margin-bottom:.75rem;border-color:var(--warn)">
              <div class="section-head">
                <div><strong>{app.createdMeeting.title || app.createdMeeting.room}</strong><div class="small muted">Salle <span class="mono">{app.createdMeeting.room}</span></div></div>
                <button class="btn btn-sm" onclick={() => actions.clearCreatedMeeting()}>Masquer</button>
              </div>
              <div class="alert" role="alert" style="margin-bottom:.75rem"><strong>Lien modérateur et JWT affichés une seule fois</strong> — ils ne sont jamais relistés par l'API. Copiez-les maintenant ; seul le lien invité doit être partagé aux participants.</div>
              {#if app.createdMeeting.joinUrl}
                <div class="row" style="justify-content:space-between;align-items:center;margin-bottom:.5rem">
                  <div><span class="small muted">Lien invité</span><div class="mono small break">{app.createdMeeting.joinUrl}</div></div>
                  <button class="btn btn-sm" onclick={() => actions.copy(app.createdMeeting.joinUrl, "Lien de réunion")}>Copier le lien invité</button>
                </div>
              {/if}
              {#if app.createdMeeting.moderatorUrl}
                <div class="row" style="justify-content:space-between;align-items:center;margin-bottom:.5rem">
                  <div><span class="small muted">Lien modérateur (usage unique d'affichage)</span><div class="mono small break">{app.createdMeeting.moderatorUrl}</div></div>
                  <div class="actions-row">
                    <button class="btn btn-sm" onclick={() => actions.copy(app.createdMeeting.moderatorUrl, "Lien modérateur")}>Copier</button>
                    <a class="btn btn-sm" href={app.createdMeeting.moderatorUrl} target="_blank" rel="noopener noreferrer">Ouvrir</a>
                  </div>
                </div>
              {/if}
              {#if app.createdMeeting.moderatorJwt}
                <div style="margin-bottom:.5rem">
                  <span class="small muted">JWT modérateur (affiché une seule fois)</span>
                  <pre class="log" style="margin:.25rem 0;white-space:pre-wrap;user-select:all">{app.createdMeeting.moderatorJwt}</pre>
                  <button class="btn btn-sm" onclick={() => actions.copy(app.createdMeeting.moderatorJwt, "JWT modérateur")}>Copier le JWT modérateur</button>
                </div>
              {/if}
            </div>
          {/if}
          {#if !meetings.length}
            <div class="empty">Aucune réunion pour ce tenant.</div>
          {:else}
            <div class="stack" style="gap:8px">
              {#each meetings as meeting}
                <div class="panel panel-pad">
                  <div class="row" style="justify-content:space-between;align-items:center">
                    <strong>{meeting.title || meeting.room}</strong>
                    <div class="row">
                      {#if meeting.lobby}<span class="tag">Lobby</span>{/if}
                      {#if meeting.hasPassword}<span class="tag">Mot de passe</span>{/if}
                    </div>
                  </div>
                  <div class="small muted">Salle <span class="mono">{meeting.room}</span> · expire le {formatDate(meeting.expiresAt)}</div>
                  {#if meeting.joinUrl}
                    <div class="row" style="margin-top:.5rem;justify-content:space-between;align-items:center">
                      <span class="mono small break">{meeting.joinUrl}</span>
                      <button class="btn btn-sm" onclick={() => actions.copy(meeting.joinUrl, "Lien de réunion")}>Copier</button>
                    </div>
                  {/if}
                  <div class="actions-row" style="margin-top:.5rem">
                    <button class="btn btn-sm" onclick={() => actions.loadSharedMeeting(meeting.uid)}>Détails</button>
                    <button class="btn btn-danger btn-sm" onclick={() => actions.confirmRevokeSharedMeeting(meeting)}>Révoquer</button>
                  </div>
                </div>
              {/each}
            </div>
            <Pagination page={1} pageSize={app.sharedMeetingsPage?.limit ?? 10} loaded={meetings.length} total={app.sharedMeetingsPage?.total ?? meetings.length} hasMore={!!app.sharedMeetingsPage?.hasMore} loading={!!app.sectionLoading?.platform} label="réunions" onloadmore={() => actions.loadMoreSharedMeetings()} />
          {/if}
          {#if app.selectedMeeting}
            <div class="panel panel-pad" style="margin-top:.75rem">
              <div class="section-head">
                <div><strong>Détail réunion {app.selectedMeeting.title || app.selectedMeeting.room}</strong><div class="small muted">UID <span class="mono">{app.selectedMeeting.uid}</span></div></div>
                <button class="btn btn-sm" onclick={() => actions.clearSelectedMeeting()}>Masquer</button>
              </div>
              <dl class="kv">
                <dt>Salle</dt><dd class="mono">{app.selectedMeeting.room}</dd>
                <dt>Lien invité</dt><dd class="mono small break">{app.selectedMeeting.joinUrl || "—"}</dd>
                <dt>Lobby</dt><dd>{app.selectedMeeting.lobby ? "Activé" : "Désactivé"}</dd>
                <dt>Mot de passe</dt><dd>{app.selectedMeeting.hasPassword ? "Défini (jamais réaffiché)" : "Aucun"}</dd>
                <dt>Expire</dt><dd>{formatDate(app.selectedMeeting.expiresAt)}</dd>
              </dl>
              <div class="section-head" style="margin-top:1rem">
                <div><p class="eyebrow">Politique de salle</p><h4>Modifier la réunion</h4></div>
              </div>
              <div class="grid cols-2">
                <div class="field"><label for="meet-edit-title">Titre</label><input id="meet-edit-title" class="input" bind:value={meetingEditTitle} aria-label="Titre de la réunion" maxlength="255" /></div>
                <div class="field"><label for="meet-edit-expires">Nouvelle durée (minutes, 5 à 480 — laisser inchangé pour conserver l'expiration)</label><input id="meet-edit-expires" class="input" type="number" min="5" max="480" bind:value={meetingEditExpiresInMinutes} oninput={() => (meetingEditExpiryEdited = true)} placeholder="Conserver l'expiration actuelle" aria-label="Nouvelle durée de la réunion en minutes" /></div>
                <div class="field">
                  <label for="meet-edit-password">Nouveau mot de passe (laisser vide pour conserver)</label>
                  <input id="meet-edit-password" class="input" type="password" autocomplete="new-password" bind:value={meetingEditPassword} disabled={meetingEditClearPassword} placeholder={app.selectedMeeting.hasPassword ? "Mot de passe défini (non réaffiché)" : "Aucun mot de passe"} aria-label="Nouveau mot de passe de la réunion" maxlength="256" />
                </div>
                <label class="row" style="gap:6px"><input type="checkbox" bind:checked={meetingEditLobby} /> Lobby activé</label>
                {#if app.selectedMeeting.hasPassword}
                  <label class="row" style="gap:6px"><input type="checkbox" bind:checked={meetingEditClearPassword} /> Effacer le mot de passe</label>
                {/if}
              </div>
              {#if meetingEditError}<div class="alert alert-error" role="alert" style="margin:.5rem 0">{meetingEditError}</div>{/if}
              <div class="actions-row" style="margin-top:.5rem">
                <button class="btn btn-primary" disabled={app.busy} onclick={saveMeetingEdit}>Enregistrer les modifications</button>
              </div>
              <p class="small muted">Modifier la durée relance l'expiration à partir de maintenant (5 à 480 minutes) ; sans modification de ce champ, l'expiration existante est conservée. Le mot de passe n'est jamais réaffiché. La révocation appelle DELETE par uid ; le JWT modérateur n'est renvoyé qu'à la création et n'est jamais listé ici.</p>
            </div>
          {/if}
        </div>
      {/if}

      {#if isSharedService}
        <div class="panel panel-pad" style="margin-top:1rem">
          <div class="section-head">
            <div><p class="eyebrow">Configuration persistée</p><h3>Paramètres {selected.name}</h3></div>
            {#if selectedConfig}<span class="tag">v{selectedConfig.version ?? 0}</span>{/if}
          </div>
          {#if !selectedConfig}
            <div class="empty">Configuration indisponible (permission settings/read requise).</div>
          {:else}
            <div class="grid cols-2">
              <label class="row" style="gap:6px"><input type="checkbox" bind:checked={configEnabled} /> Activer le service</label>
              <label class="row" style="gap:6px"><input type="checkbox" bind:checked={configAutoProvision} /> Provisionnement automatique</label>
              <div class="field"><label for="cfg-max">Participants max (Meet)</label><input id="cfg-max" class="input" type="number" min="0" bind:value={configMaxParticipants} /></div>
              <div class="field"><label for="cfg-quota">Quota par défaut</label><input id="cfg-quota" class="input" type="number" min="0" bind:value={configDefaultQuota} /></div>
            </div>
            <div class="field"><label for="cfg-endpoint">Endpoint public personnalisé (optionnel)</label><input id="cfg-endpoint" class="input mono" bind:value={configEndpoint} placeholder={selected.autoEndpoint || selected.endpoints?.[0] || "https://…"} /></div>
            <p class="small muted">Laisser vide pour utiliser le mapping automatique ({selected.autoEndpoint || selected.endpoints?.[0] || "—"}) ; si une URL personnalisée est fournie, les URLs alternatives restent listées dans l'inspecteur.</p>
            <div class="row">
              <button class="btn btn-primary" disabled={app.busy} onclick={saveConfig}>Enregistrer la configuration</button>
              <button class="btn" disabled={app.busy} onclick={() => actions.resyncSharedService(selectedId)}>Resynchroniser les comptes</button>
              <button class="btn" disabled={app.busy} onclick={() => actions.resyncSharedService("all")}>Resynchroniser tous</button>
            </div>
            <dl class="kv" style="margin-top:.5rem">
              <dt>Adaptateur backend</dt><dd>{selectedConfig.adapterConfigured ? "configuré" : "non configuré"}</dd>
              <dt>Runtime</dt><dd>{selectedConfig.runtimeConfigured ? "configuré" : "non configuré"}</dd>
              {#if app.resyncResult}<dt>Dernier resync</dt><dd class="small">{app.resyncResult.status || "—"} · {app.resyncResult.synced ?? 0} synchronisé(s) · {app.resyncResult.failed ?? 0} échec(s)</dd>{/if}
            </dl>
            <p class="small muted">Les champs de configuration sensibles (secrets, jetons, clés privées) sont refusés par le serveur. La suppression Terraform d'une configuration ne l'efface pas côté backend (aucune route DELETE) ; seule une mise à jour la modifie.</p>
          {/if}
        </div>
      {/if}

      {#if selected.id === "vpn"}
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
              <div class="row" style="margin-bottom:.75rem">
                <input class="input" bind:value={vpnPeerName} placeholder="Nom du pair (ex. laptop)" aria-label="Nom du pair VPN" />
                <button class="btn btn-primary" disabled={app.busy || !vpnPeerName.trim()} onclick={createVPNPeer}>Créer un pair</button>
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
                <p class="small muted" style="margin-top:.5rem">Montant = trafic client → serveur, descendant = serveur → client ; cliquez sur « Voir l'écran VPN dédié » pour les débits actualisés automatiquement.</p>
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
              <p class="small muted" style="margin-top:.75rem">Les clés privées et configurations de pairs ne sont jamais listées ; elles ne sont renvoyées qu'à la création ou via la récupération de configuration autorisée.</p>
            </div>
          {:else}
            <p class="small muted" style="margin-top:.75rem">La gestion de vos pairs VPN requiert la permission <code>shared/vpn/connect</code>.</p>
          {/if}
        </div>
      {/if}
    {/if}
  </section>
</div>

<section class="panel panel-pad" style="margin-top:1rem">
  <div class="section-head">
    <div><p class="eyebrow">Planificateur</p><h2>Jobs récurrents</h2></div>
    <div class="row" style="align-items:center">
      <span class="tag">{jobs.length}</span>
      <button class="btn btn-sm" disabled={app.busy} onclick={() => actions.loadJobs()}>Rafraîchir</button>
    </div>
  </div>
  {#if !jobs.length}
    <div class="empty">Aucun job récurrent ou permission <code>settings/read</code> requise.</div>
  {:else}
    <div class="table-wrap"><table class="table">
      <thead><tr><th>Job</th><th>Portée</th><th>Statut</th><th>Intervalle</th><th>Prochaine exécution</th><th>Dernière erreur</th><th></th></tr></thead>
      <tbody>
        {#each pagedJobs as job}
          <tr>
            <td class="mono small">{job.jobName}</td>
            <td class="mono small">{job.scopeKey || "platform"}</td>
            <td>
              <span class={`tag ${jobStatusClass(job.status)}`}>{job.status || "inconnu"}</span>
              {#if job.failureCount}<div class="small muted">{job.failureCount} échec(s)</div>{/if}
            </td>
            <td class="small">{job.intervalSeconds ?? "—"} s</td>
            <td class="small muted">{formatDate(job.nextRunAt)}</td>
            <td class="small muted break">{job.lastError || "—"}</td>
            <td>
              <button class="btn btn-sm" disabled={app.busy} onclick={() => actions.triggerJob(job.jobName, job.scopeKey || "platform")}>Lancer</button>
            </td>
          </tr>
        {/each}
      </tbody>
    </table></div>
    <Pagination page={jobsPage} pageSize={jobsPageSize} total={jobs.length} label="jobs" onprev={() => (jobsPage = Math.max(1, jobsPage - 1))} onnext={() => (jobsPage += 1)} />
  {/if}
  {#if app.jobRuns?.length}
    <h3 style="margin-top:1rem">Runs récents</h3>
    <div class="table-wrap"><table class="table">
      <thead><tr><th>Run</th><th>Job</th><th>Portée</th><th>Déclencheur</th><th>Statut</th><th>Créé</th><th>Erreur</th></tr></thead>
      <tbody>
        {#each runs as run}
          <tr>
            <td class="mono small">{run.uid}</td>
            <td class="mono small">{run.jobName}</td>
            <td class="mono small">{run.scopeKey || "platform"}</td>
            <td class="small">{run.trigger || "—"}</td>
            <td><span class={`tag ${jobStatusClass(run.status)}`}>{run.status || "inconnu"}</span></td>
            <td class="small muted">{formatDate(run.createdAt)}</td>
            <td class="small muted break">{run.error || "—"}</td>
          </tr>
        {/each}
      </tbody>
    </table></div>
    <Pagination page={1} pageSize={app.jobsRunsPage?.limit ?? 10} loaded={runs.length} total={app.jobsRunsPage?.total ?? runs.length} hasMore={!!app.jobsRunsPage?.hasMore} label="runs" onloadmore={() => actions.loadMoreJobRuns()} />
  {/if}
</section>

<div class="grid cols-2" style="margin-top:1rem">
  <section class="panel panel-pad">
    <div class="section-head"><div><p class="eyebrow">Observabilité</p><h2>Santé de la plateforme</h2></div>{#if app.platformHealth}<span class={`tag ${healthStatusClass(app.platformHealth.status)}`}>{app.platformHealth.status || "inconnu"}</span>{/if}</div>
    {#if !app.platformHealth}
      <div class="empty">Rapport de santé indisponible ou permission <code>settings/read</code> requise.</div>
    {:else}
      <p class="small muted">Mis à jour {formatDate(app.platformHealth.timestamp)}</p>
      <div class="table-wrap"><table class="table">
        <thead><tr><th>Composant</th><th>Statut</th><th>Latence</th><th>Message</th></tr></thead>
        <tbody>
          {#each app.platformHealth.components || [] as component}
            <tr>
              <td class="mono small">{component.name}</td>
              <td><span class={`tag ${healthStatusClass(component.status)}`}>{component.status || "inconnu"}</span></td>
              <td class="small">{component.latencyMs ?? 0} ms</td>
              <td class="small muted">{component.message || "—"}</td>
            </tr>
          {/each}
        </tbody>
      </table></div>
    {/if}
  </section>
  <section class="panel panel-pad">
    <div class="section-head"><div><p class="eyebrow">PKI interne</p><h2>Autorités et certificats</h2></div>{#if app.pkiStatus}<span class="tag ok">métadonnées</span>{/if}</div>
    {#if !app.pkiStatus}
      <div class="empty">Statut PKI indisponible ou permission <code>settings/read</code> requise.</div>
    {:else}
      <dl class="kv">
        {#if app.pkiStatus.root?.subject}<dt>CA racine</dt><dd>{app.pkiStatus.root.subject} · expire {formatDate(app.pkiStatus.root.notAfter)}</dd>{/if}
        {#if app.pkiStatus.intermediate?.subject}<dt>CA intermédiaire</dt><dd>{app.pkiStatus.intermediate.subject} · expire {formatDate(app.pkiStatus.intermediate.notAfter)}</dd>{/if}
        {#if app.pkiStatus.trustBundle}<dt>Trust bundle</dt><dd class="mono small break">{app.pkiStatus.trustBundle}</dd>{/if}
      </dl>
      {#if app.pkiStatus.leaves?.length}
        <div class="table-wrap" style="margin-top:.5rem"><table class="table">
          <thead><tr><th>Certificat</th><th>Sujet</th><th>Expire</th></tr></thead>
          <tbody>
            {#each app.pkiStatus.leaves as leaf}
              <tr>
                <td class="mono small">{leaf.name}</td>
                <td class="small">{leaf.subject}</td>
                <td class="small muted">{formatDate(leaf.notAfter)}</td>
              </tr>
            {/each}
          </tbody>
        </table></div>
      {/if}
      <p class="small muted" style="margin-top:.5rem">Seules les métadonnées publiques sont affichées ; aucune clé privée n'est exposée.</p>
    {/if}
  </section>
</div>
