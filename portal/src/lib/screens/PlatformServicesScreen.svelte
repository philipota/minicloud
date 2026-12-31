<script lang="ts">
  import { onMount } from "svelte";
  import PageHeader from "../components/PageHeader.svelte";
  import SectionTabs from "../components/SectionTabs.svelte";
  import Pagination from "../components/Pagination.svelte";
  import StatusTag from "../components/StatusTag.svelte";
  import { isResolvedEndpoint, navigateServiceTarget, serviceAccessAllowed, serviceAccessTarget, serviceAdminAllowed, serviceAdminTarget } from "../serviceAccess";
  let { ctrl }: { ctrl: any } = $props();
  const app = $derived(ctrl.app);
  const actions = $derived(ctrl.actions);
  onMount(() => {
    void actions.loadJobs();
    return () => actions.clearPlatformSecrets?.();
  });
  let query = $state("");
  let jobsPage = $state(1);
  const jobsPageSize = 10;
  const jobs = $derived(app.jobs || []);
  const pagedJobs = $derived(jobs.slice((jobsPage - 1) * jobsPageSize, jobsPage * jobsPageSize));
  const runs = $derived(app.jobRuns || []);
  const allServices = $derived(app.platformServices || []);
  const filteredServices = $derived.by(() => {
    const q = query.trim().toLowerCase();
    if (!q) return allServices;
    return allServices.filter((svc: any) =>
      [svc.name, svc.description, svc.id, svc.category]
        .filter(Boolean)
        .some((value: any) => String(value).toLowerCase().includes(q))
    );
  });
  const categories = $derived.by(() => {
    const map = new Map<string, any[]>();
    for (const svc of filteredServices) {
      const access = accessFor(svc.id);
      const allowed = serviceAccessAllowed(access);
      const key = svc.category || "Autres";
      if (!map.has(key)) map.set(key, []);
      map.get(key)!.push({
        svc,
        allowed,
        target: serviceCardTarget(svc),
        adminTarget: serviceAdminTarget(app, svc.id),
        accessLabel: accessLabel(access),
      });
    }
    return Array.from(map.entries());
  });
  const sharedAccessItems = $derived(app.sharedAccess || []);

  function accessFor(serviceId: string) {
    return (app.sharedAccess || []).find((a: any) => a.serviceId === serviceId);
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
    if (a?.canAdmin) labels.push({ key: "admin", label: "Administration" });
    return labels;
  }
  function serviceCardTarget(svc: any) {
    if (svc.id === "broker" && !serviceAdminAllowed(app, "broker")) {
      return { kind: "route" as const, route: "/platform/services?service=broker", label: "Gérer mon accès" };
    }
    return serviceAccessTarget(svc, app);
  }
  function serviceName(id: string) {
    return allServices.find((s: any) => s.id === id)?.name || id;
  }
  function formatDate(value: string) {
    if (!value) return "—";
    const date = new Date(value);
    return Number.isNaN(date.getTime()) ? value : date.toLocaleString("fr-FR");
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

<PageHeader eyebrow="Plateforme" title="Services MiniCloud" description="Services communs partagés hors souscription, comptes, réunions et accès effectifs." />

<SectionTabs items={[{"id": "platformServices", "label": "Services MiniCloud", "path": "/platform/services"}, {"id": "vpn", "label": "VPN", "path": "/vpn"}, {"id": "vault", "label": "Coffres & clés", "path": "/vault"}, {"id": "platformMessagingDNS", "label": "Messagerie & DNS", "path": "/platform/messaging-dns"}, {"id": "platformActivity", "label": "Activité", "path": "/platform/activity"}, {"id": "platformSettings", "label": "Réglages", "path": "/platform/settings"}]} active="platformServices" onselect={(path) => actions.navigate(path)} />

<div class="row mb-2">
  <button class="btn" onclick={() => actions.navigate("/platform/messaging-dns")}>Messagerie &amp; DNS</button>
  <button class="btn" onclick={() => actions.navigate("/vpn")}>VPN</button>
  <a class="btn" href="/api/docs" target="_blank" rel="noopener noreferrer">Documentation API</a>
</div>

<section class="panel panel-pad">
  <div class="section-head">
    <div><p class="eyebrow">Catalogue</p><h2>Services communs</h2></div>
    <div class="field">
      <label for="services-search">Rechercher un service</label>
      <input id="services-search" class="input" bind:value={query} placeholder="Nom, catégorie, identifiant…" aria-label="Rechercher un service" />
    </div>
  </div>
  {#if !allServices.length}
    <div class="empty">Aucun service commun.</div>
  {:else if !filteredServices.length}
    <div class="empty">
      <p><strong>Aucun service ne correspond à votre recherche.</strong></p>
      <button class="btn btn-sm" onclick={() => (query = "")}>Réinitialiser</button>
    </div>
  {:else}
    <div class="stack">
      {#each categories as [category, services]}
        <div>
          <p class="eyebrow">{category}</p>
          <div class="service-access-grid">
            {#each services as item}
              <article class="service-access-card">
                <div class="section-head">
                  <div>
                    <strong>{item.svc.name}</strong>
                    <div class="small muted">{item.svc.description}</div>
                  </div>
                  <StatusTag status={item.allowed ? "active" : "required"} label={item.accessLabel} />
                </div>
                {#if isResolvedEndpoint(item.svc.endpoints?.[0])}
                  <div class="mono small muted break">{item.svc.endpoints[0]}</div>
                {:else}
                  <div class="small muted">Endpoint non configuré</div>
                {/if}
                <div class="actions-row mt-1">
                  {#if item.allowed && item.target.kind === "link"}
                    <a class="btn btn-primary btn-sm" href={item.target.href} target="_blank" rel="noopener noreferrer">{item.target.label}</a>
                  {:else if item.allowed && item.target.kind === "route"}
                    <button class="btn btn-primary btn-sm" onclick={() => navigateServiceTarget(actions, item.target)}>{item.target.label}</button>
                  {:else if item.allowed}
                    <span class="small muted">{item.target.label}</span>
                  {:else}
                    <span class="small muted">Permission requise</span>
                  {/if}
                  {#if item.adminTarget?.kind === "link"}
                    <a class="btn btn-sm" href={item.adminTarget.href} target="_blank" rel="noopener noreferrer">{item.adminTarget.label}</a>
                  {/if}
                  <button class="btn btn-sm" onclick={() => actions.selectPlatformService(item.svc.id)}>Configurer</button>
                </div>
              </article>
            {/each}
          </div>
        </div>
      {/each}
    </div>
  {/if}

  <div class="mt-2">
    <div class="section-head">
      <div><p class="eyebrow">Droits effectifs</p><h3>Mes accès aux services</h3></div>
      {#if app.sharedPrincipalUid}<span class="small muted mono">{app.sharedPrincipalUid}</span>{/if}
    </div>
    {#if !sharedAccessItems.length}
      <div class="empty">Aucun accès effectif retourné par l'API.</div>
    {:else}
      <div class="stack gap-0">
        {#each sharedAccessItems as access}
          <button class="result-row btn wrap" onclick={() => actions.selectPlatformService(access.serviceId)}>
            <span><strong>{serviceName(access.serviceId)}</strong><div class="small muted">{rightLabels(access).map((r) => r.label).join(" · ") || "Aucun droit"}</div></span>
            <StatusTag status={accessAllowed(access) ? "active" : "required"} label={accessLabel(access)} />
          </button>
        {/each}
      </div>
    {/if}
  </div>
</section>

<section class="panel panel-pad mt-2">
  <div class="section-head">
    <div><p class="eyebrow">Planificateur</p><h2>Jobs récurrents</h2></div>
    <div class="row items-center">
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
              <StatusTag status={job.status || ""} label={job.status || "inconnu"} />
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
    <h3 class="mt-2">Runs récents</h3>
    <div class="table-wrap"><table class="table">
      <thead><tr><th>Run</th><th>Job</th><th>Portée</th><th>Déclencheur</th><th>Statut</th><th>Créé</th><th>Erreur</th></tr></thead>
      <tbody>
        {#each runs as run}
          <tr>
            <td class="mono small">{run.uid}</td>
            <td class="mono small">{run.jobName}</td>
            <td class="mono small">{run.scopeKey || "platform"}</td>
            <td class="small">{run.trigger || "—"}</td>
            <td><StatusTag status={run.status || ""} label={run.status || "inconnu"} /></td>
            <td class="small muted">{formatDate(run.createdAt)}</td>
            <td class="small muted break">{run.error || "—"}</td>
          </tr>
        {/each}
      </tbody>
    </table></div>
    <Pagination page={1} pageSize={app.jobsRunsPage?.limit ?? 10} loaded={runs.length} total={app.jobsRunsPage?.total ?? runs.length} hasMore={!!app.jobsRunsPage?.hasMore} label="runs" onloadmore={() => actions.loadMoreJobRuns()} />
  {/if}
</section>

<div class="grid cols-2 mt-2">
  <section class="panel panel-pad">
    <div class="section-head"><div><p class="eyebrow">Observabilité</p><h2>Santé de la plateforme</h2></div>{#if app.platformHealth}<StatusTag status={app.platformHealth.status || ""} label={app.platformHealth.status || "inconnu"} />{/if}</div>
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
              <td><StatusTag status={component.status || ""} label={component.status || "inconnu"} /></td>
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
        <div class="table-wrap mt-1"><table class="table">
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
      <p class="small muted mt-1">Seules les métadonnées publiques sont affichées ; aucune clé privée n'est exposée.</p>
    {/if}
  </section>
</div>
