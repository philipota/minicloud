<script lang="ts">
  import ScreenHeader from "../components/ScreenHeader.svelte";
  let { ctrl }: { ctrl: any } = $props();
  const app = $derived(ctrl.app);
  const actions = $derived(ctrl.actions);
  const sharedServiceIds = ["chat", "meet", "drive", "vpn"];
  let selectedId = $state("");
  let selectedEndpoint = $state("");
  let meetingTitle = $state("");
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
  const sharedAccessItems = $derived(app.sharedAccess || []);
  const meetings = $derived(app.sharedMeetings || []);
  const isSharedService = $derived(sharedServiceIds.includes(selectedId));
  const allowedLabel = $derived.by(() => accessLabel(selectedAccess));
  const rights = $derived.by(() => rightLabels(selectedAccess));
  $effect(() => {
    if (!selectedId && app.platformServices?.length) {
      selectedId = app.platformServices[0].id;
      selectedEndpoint = app.platformServices[0].endpoints?.[0] || "";
    }
  });
  function selectService(svc: any) {
    selectedId = svc.id;
    selectedEndpoint = svc.endpoints?.[0] || "";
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
</script>

<ScreenHeader eyebrow="Plateforme" title="Services MiniCloud" description="Services communs partagés hors souscription, comptes, réunions et accès effectifs." actionLabel="Copier l'endpoint sélectionné" onaction={() => selectedEndpoint && actions.copy(selectedEndpoint, "Endpoint")} actionDisabled={!selectedEndpoint} />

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
      <h3 style="margin-top:1rem">Endpoints</h3>
      <div class="stack" style="gap:6px">
        {#each selected.endpoints || [] as endpoint}
          <button class="btn wrap" style={`justify-content:space-between;text-align:left;width:100%;${selectedEndpoint === endpoint ? "border-color:var(--accent)" : ""}`} onclick={() => (selectedEndpoint = endpoint)}>
            <span class="mono small">{endpoint}</span>
            {#if selectedEndpoint === endpoint}<span class="tag ok">Sélectionné</span>{/if}
          </button>
        {/each}
      </div>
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
            <div class="stack" style="gap:8px;margin-bottom:.75rem">
              <input class="input" bind:value={meetingTitle} placeholder="Titre de la réunion" aria-label="Titre de la réunion" />
              <button class="btn btn-primary" disabled={app.busy || !meetingTitle.trim()} onclick={() => actions.createSharedMeeting(meetingTitle.trim())}>Créer une réunion</button>
              {#if app.createdMeeting}
                <div class="small"><strong>{app.createdMeeting.title}</strong><div class="mono break">{app.createdMeeting.joinUrl}</div><button class="btn btn-sm" onclick={() => actions.copy(app.createdMeeting.joinUrl, "Lien de réunion")}>Copier le lien invité</button></div>
              {/if}
            </div>
          {:else}
            <p class="small muted">La création de réunion requiert la permission <code>shared/meet/create</code>.</p>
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
                </div>
              {/each}
            </div>
          {/if}
        </div>
      {/if}

      {#if selected.id === "vpn"}
        <div class="panel panel-pad" style="margin-top:1rem">
          <p class="eyebrow">Accès VPN self-service</p>
          <h3>État VPN</h3>
          <dl class="kv">
            <dt>Permission</dt><dd><span class={`tag ${accessAllowed(vpnAccess) ? "ok" : "warn"}`}>{accessAllowed(vpnAccess) ? "Autorisée" : "Requise"}</span></dd>
            <dt>Connexion</dt><dd><span class={`tag ${vpnAccess?.canConnect ? "ok" : "warn"}`}>{vpnAccess?.canConnect ? "Autorisée" : "Refusée"}</span></dd>
            <dt>Gestion de mes accès</dt><dd><span class={`tag ${vpnAccess?.canManageOwn ? "ok" : "warn"}`}>{vpnAccess?.canManageOwn ? "Autorisée" : "Refusée"}</span></dd>
            <dt>Compte VPN</dt><dd>{#if vpnAccounts.length}{#each vpnAccounts as account}<span class={`tag ${accountStatusClass(account.status)}`}>{account.status || "Inconnu"}</span> {/each}{:else}<span class="tag warn">Aucun compte</span>{/if}</dd>
          </dl>
          {#if vpnAccounts.length}
            <p class="small muted mono" style="margin-top:.5rem">{vpnAccounts[0].externalId || "—"}</p>
          {/if}
          <p class="small muted" style="margin-top:.75rem">Les clés privées et configurations de peers ne sont jamais affichées dans les listes du portail.</p>
        </div>
      {/if}
    {/if}
  </section>
</div>
