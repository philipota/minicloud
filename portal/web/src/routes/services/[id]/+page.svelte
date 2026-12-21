<script lang="ts">
  import { onMount } from "svelte";
  import { page } from "$app/state";
  import {
    ApiError,
    apiFetch,
    apiJSON,
    errorMessage,
    type ActionResult,
    type LogsResult,
    type ServiceDetail,
    type StatusResult,
    type StatusSnapshot,
    type UnitList,
    type UnitStatus,
  } from "#lib/api";
  import { loadSession, session } from "#lib/stores/session.svelte";
  import { pushToast } from "#lib/stores/toasts.svelte";
  import { startPolling } from "#lib/poll";
  import {
    formatDateTime,
    healthClass,
    healthLabel,
    safeURL,
    unitClass,
    unitLabel,
  } from "#lib/format";
  import ConfirmDialog from "#lib/components/ConfirmDialog.svelte";
  import EmptyState from "#lib/components/EmptyState.svelte";
  import ErrorPanel from "#lib/components/ErrorPanel.svelte";
  import Icon from "#lib/components/Icon.svelte";
  import Skeleton from "#lib/components/Skeleton.svelte";
  import StatusBadge from "#lib/components/StatusBadge.svelte";

  type Tab = "access" | "logs" | "operations";
  type ActionKind = "start" | "stop" | "restart" | "reload";

  interface PendingOperation {
    action: ActionKind;
    force: boolean;
    title: string;
    message: string;
    warning?: string;
    confirmLabel: string;
    tone: "primary" | "danger";
  }

  const id = $derived(page.params.id || "");
  const isAdmin = $derived(Boolean(session.me?.user.is_admin));

  let loading = $state(true);
  let refreshing = $state(false);
  let notFound = $state(false);
  let loadError = $state("");
  let service = $state<ServiceDetail | null>(null);
  let snapshot = $state<StatusSnapshot | null>(null);
  let units = $state<Record<string, UnitStatus>>({});
  let unitsAvailable = $state(true);
  let statusError = $state("");
  let unitsError = $state("");
  let activeTab = $state<Tab>("access");

  let logs = $state<string[]>([]);
  let logsLoading = $state(false);
  let logsLoaded = $state(false);
  let logsError = $state("");
  let logsLoadedAt = $state<Date | null>(null);

  let pending = $state<PendingOperation | null>(null);
  let actionBusy = $state(false);
  let actionError = $state("");
  let lastLoadedId = "";

  const healthResult = $derived<StatusResult | undefined>(snapshot?.items.find((item) => item.id === id));
  const unit = $derived<UnitStatus | undefined>(service?.unit ? units[service.unit] : undefined);
  const activeState = $derived(unit?.active_state || "");
  const unitTone = $derived(!service?.unit ? "muted" : !unitsAvailable ? "muted" : unitClass(activeState));
  const healthTone = $derived(healthClass(healthResult?.status || "unknown"));
  const protectedUnit = $derived(Boolean(service?.protected));
  const canStart = $derived(!unit || ["inactive", "dead", "failed", ""].includes(activeState));
  const canStop = $derived(["active", "activating", "reloading"].includes(activeState));
  const canRestart = $derived(["active", "activating", "reloading"].includes(activeState));
  const canReload = $derived(["active", "reloading"].includes(activeState));
  const healthURL = $derived(service?.health_url ?? "");
  const publicURL = $derived(safeURL(service?.url_public));
  const internalURL = $derived(safeURL(service?.url_internal));
  const openURL = $derived(publicURL || internalURL);
  const openLabel = $derived(publicURL ? "Ouvrir le service" : internalURL ? "Ouvrir (interne)" : "");

  function selectTab(tab: Tab) {
    if (tab !== "access" && !isAdmin) return;
    activeTab = tab;
    if (typeof window !== "undefined") {
      const url = new URL(window.location.href);
      if (tab === "access") url.searchParams.delete("tab");
      else url.searchParams.set("tab", tab);
      window.history.replaceState(null, "", url.pathname + url.search);
    }
    if (tab === "logs" && !logsLoaded) void loadLogs();
  }

  function clearLogs() {
    logs = [];
    logsLoaded = false;
    logsLoading = false;
    logsError = "";
    logsLoadedAt = null;
  }

  async function handleForbidden(err: unknown): Promise<boolean> {
    if (!(err instanceof ApiError) || err.status !== 403) return false;
    clearLogs();
    activeTab = "access";
    pending = null;
    if (typeof window !== "undefined") {
      const url = new URL(window.location.href);
      url.searchParams.delete("tab");
      window.history.replaceState(null, "", url.pathname + url.search);
    }
    await loadSession();
    return true;
  }

  async function loadLogs() {
    if (!isAdmin || !service?.unit || logsLoading) return;
    logsLoading = true;
    logsError = "";
    try {
      const result = await apiFetch<LogsResult>(`/api/v1/units/${encodeURIComponent(service.unit)}/logs?lines=120`);
      logs = result.lines ?? [];
      logsLoaded = true;
      logsLoadedAt = new Date();
    } catch (err) {
      if (await handleForbidden(err)) return;
      logsError = errorMessage(err, "Logs indisponibles.");
    } finally {
      logsLoading = false;
    }
  }

  async function load(force = false): Promise<void> {
    if (refreshing) return;
    if (force) refreshing = true;
    if (!service && loading) notFound = false;
    const servicePath = `/api/v1/services/${encodeURIComponent(id)}`;
    const [serviceRes, statusRes, unitsRes] = await Promise.allSettled([
      apiFetch<ServiceDetail>(servicePath),
      apiFetch<StatusSnapshot>(force ? "/api/v1/status?refresh=1" : "/api/v1/status"),
      apiFetch<UnitList>("/api/v1/units"),
    ]);

    if (serviceRes.status === "fulfilled") {
      service = serviceRes.value;
      notFound = false;
      loadError = "";
    } else {
      if (serviceRes.reason instanceof ApiError && serviceRes.reason.status === 404) {
        notFound = true;
      } else {
        loadError = errorMessage(serviceRes.reason, "Service indisponible.");
      }
    }
    if (statusRes.status === "fulfilled") {
      snapshot = statusRes.value;
      statusError = "";
    } else {
      statusError = errorMessage(statusRes.reason, "État de santé indisponible.");
    }
    if (unitsRes.status === "fulfilled") {
      units = Object.fromEntries((unitsRes.value.units ?? []).map((item) => [item.unit, item]));
      unitsAvailable = true;
      unitsError = "";
    } else {
      unitsAvailable = false;
      unitsError = errorMessage(unitsRes.reason, "Agent d'opérations indisponible.");
    }
    loading = false;
    refreshing = false;

    if (service && isAdmin && activeTab === "logs" && (!logsLoaded || force)) {
      void loadLogs();
    }
  }

  async function runAction(action: ActionKind, force: boolean) {
    if (!service?.unit || actionBusy) return;
    actionBusy = true;
    actionError = "";
    try {
      await apiJSON<ActionResult>(`/api/v1/units/${encodeURIComponent(service.unit)}/action`, {
        method: "POST",
        body: { action, force },
        csrf: session.me?.csrf_token ?? "",
      });
      const verb = action === "start" ? "Démarrage" : action === "stop" ? "Arrêt" : action === "restart" ? "Redémarrage" : "Rechargement";
      pushToast(`${verb}${force ? " forcé" : ""} demandé pour ${service.name}.`);
      pending = null;
      await load(true);
      if (activeTab === "logs" && isAdmin) await loadLogs();
    } catch (err) {
      const forbidden = await handleForbidden(err);
      actionError = forbidden ? "Accès refusé : vos droits administrateur ne sont plus valides." : errorMessage(err, "Action impossible.");
      if (!pending) pushToast(actionError, "error");
    } finally {
      actionBusy = false;
    }
  }

  function requestAction(action: ActionKind, force = false) {
    if (!service?.unit || actionBusy) return;
    if (action === "start" && !force) {
      void runAction("start", false);
      return;
    }
    actionError = "";
    const name = service.name;
    const target = service.unit;
    const base = { action, force } as const;
    if (action === "stop" && !force) {
      pending = {
        ...base,
        title: `Arrêter ${name} ?`,
        message: `L'unité ${target} sera arrêtée et restera indisponible jusqu'à un redémarrage manuel.`,
        confirmLabel: "Arrêter le service",
        tone: "danger",
      };
    } else if (action === "restart" && !force) {
      pending = {
        ...base,
        title: `Redémarrer ${name} ?`,
        message: `L'unité ${target} va redémarrer ; le service peut être brièvement indisponible pendant l'opération.`,
        confirmLabel: "Redémarrer le service",
        tone: "primary",
      };
    } else if (action === "reload") {
      pending = {
        ...base,
        title: `Recharger ${name} ?`,
        message: `L'unité ${target} va recharger sa configuration ; certaines requêtes peuvent être interrompues brièvement.`,
        confirmLabel: "Recharger le service",
        tone: "primary",
      };
    } else if (action === "restart" && force) {
      pending = {
        ...base,
        title: `Forcer le redémarrage de ${name} ?`,
        message: `Cette action contourne la protection de l'unité ${target} et redémarre immédiatement le service.`,
        warning: "Action forcée : le service peut être indisponible plus longtemps et des données en cours d'écriture peuvent être perdues.",
        confirmLabel: "Forcer le redémarrage",
        tone: "danger",
      };
    } else {
      pending = {
        ...base,
        title: `Forcer l'arrêt de ${name} ?`,
        message: `Cette action contourne la protection de l'unité ${target} et arrête immédiatement le service.`,
        warning: "Action forcée : le service restera arrêté et des données en cours d'écriture peuvent être perdues.",
        confirmLabel: "Forcer l'arrêt",
        tone: "danger",
      };
    }
  }

  async function copyText(value: string, label: string) {
    if (!value) return;
    try {
      await navigator.clipboard.writeText(value);
      pushToast(`${label} copié.`, "info", 2500);
    } catch {
      pushToast(`Copie impossible pour ${label}.`, "error");
    }
  }

  $effect(() => {
    const currentId = id;
    if (!currentId || currentId === lastLoadedId) return;
    lastLoadedId = currentId;
    service = null;
    loading = true;
    notFound = false;
    loadError = "";
    statusError = "";
    unitsError = "";
    unitsAvailable = true;
    clearLogs();
    pending = null;
    actionBusy = false;
    actionError = "";
    const urlTab = page.url.searchParams.get("tab");
    activeTab = (urlTab === "logs" || urlTab === "operations") && session.me?.user.is_admin ? urlTab : "access";
    void load(false).then(() => {
      if (activeTab === "logs" && session.me?.user.is_admin) void loadLogs();
    });
  });

  onMount(() => startPolling(() => load(false), 30_000));
</script>

<div class="breadcrumb">
  <a href="/services">Services</a>
  <Icon name="chevron-right" size={12} />
  <span>{service?.name || id}</span>
</div>

{#if loading && !service}
  <div class="panel panel-pad">
    <Skeleton className="h-4 w-24" />
    <div class="mt-3"><Skeleton className="h-8 w-64" /></div>
    <div class="mt-2"><Skeleton className="h-4 w-full max-w-xl" /></div>
    <div class="mt-5 grid gap-3 md:grid-cols-2"><Skeleton className="h-40 w-full" /><Skeleton className="h-40 w-full" /></div>
  </div>
{:else if notFound}
  <EmptyState icon="search" title="Service introuvable" message="Ce service n'existe pas dans le catalogue ou a été retiré." />
  <div class="mt-4 text-center"><a class="btn btn-secondary" href="/services">Retour au catalogue</a></div>
{:else if loadError && !service}
  <ErrorPanel message={loadError} onretry={() => load(true)} />
{:else if service}
  <section class="panel detail-hero">
    <div class="min-w-0">
      <div class="flex flex-wrap items-center gap-2">
        {#if service.category}<span class="badge badge-accent">{service.category}</span>{/if}
        {#if protectedUnit}<StatusBadge tone="warn" label="Unité protégée" icon="lock" />{/if}
      </div>
      <h1 class="m-0 mt-2 text-3xl tracking-tight">{service.name}</h1>
      <p class="muted m-0 mt-1 max-w-2xl text-sm">{service.description || "Aucune description fournie pour ce service."}</p>
      <div class="mt-2 flex flex-wrap items-center gap-x-3 gap-y-1 font-mono text-xs text-muted">
        <span>{service.id}</span>
        {#if service.unit}<span>· {service.unit}</span>{/if}
      </div>
      <div class="mt-3 flex flex-wrap gap-2">
        <StatusBadge tone={healthTone} label={`HTTP : ${healthLabel(healthResult?.status || "unknown")}`} />
        {#if service.unit}
          <StatusBadge
            tone={unitTone}
            label={`systemd : ${!unitsAvailable ? "Agent indisponible" : unit ? unitLabel(unit.active_state, unit.sub_state) : "Inconnu"}`}
            icon={unitTone === "ok" ? "check" : unitTone === "danger" ? "x" : "alert-triangle"}
          />
        {/if}
      </div>
    </div>
    <div class="head-actions">
      {#if openURL}
        <a class="btn btn-primary" href={openURL} target="_blank" rel="noopener noreferrer">
          {openLabel}
          <Icon name="external" />
        </a>
      {/if}
      <button type="button" class="btn btn-secondary" onclick={() => load(true)} disabled={refreshing} aria-busy={refreshing}>
        {#if refreshing}<span class="spinner" aria-hidden="true"></span>{:else}<Icon name="refresh" />{/if}
        Rafraîchir
      </button>
    </div>
  </section>

  {#if statusError}
    <div class="alert alert-warn mb-4" role="status">
      <Icon name="alert-triangle" /><span>Santé indisponible : {statusError}</span>
    </div>
  {/if}

  {#if isAdmin}
    <div class="tabs" role="tablist" aria-label="Sections du service">
      <button type="button" class="tab" role="tab" aria-selected={activeTab === "access" ? "true" : "false"} onclick={() => selectTab("access")}>
        <Icon name="info" /> Accès &amp; état
      </button>
      <button type="button" class="tab" role="tab" aria-selected={activeTab === "logs" ? "true" : "false"} onclick={() => selectTab("logs")}>
        <Icon name="terminal" /> Logs
      </button>
      <button type="button" class="tab" role="tab" aria-selected={activeTab === "operations" ? "true" : "false"} onclick={() => selectTab("operations")}>
        <Icon name="cpu" /> Opérations
      </button>
    </div>
  {/if}

  {#if activeTab === "access" || !isAdmin}
    <div class="detail-grid">
      <section class="panel">
        <div class="panel-header"><h2>Accès</h2><span class="meta">Ressource</span></div>
        <div class="panel-pad">
          <dl class="kv">
            <dt>URL publique</dt>
            <dd>
              {#if publicURL}
                <div class="url-line">
                  <a href={publicURL} target="_blank" rel="noopener noreferrer">{publicURL}</a>
                  <button type="button" class="copy-btn" aria-label="Copier l'URL publique" onclick={() => copyText(publicURL, "URL publique")}>
                    <Icon name="copy" />
                  </button>
                </div>
              {:else}<span class="muted">Non fournie</span>{/if}
            </dd>
            <dt>URL interne</dt>
            <dd>
              {#if internalURL}
                <div class="url-line">
                  <a href={internalURL} target="_blank" rel="noopener noreferrer">{internalURL}</a>
                  <button type="button" class="copy-btn" aria-label="Copier l'URL interne" onclick={() => copyText(internalURL, "URL interne")}>
                    <Icon name="copy" />
                  </button>
                </div>
                <span class="meta">Domaine interne : session SSO distincte.</span>
              {:else}<span class="muted">Non fournie</span>{/if}
            </dd>
            <dt>Healthcheck</dt>
            <dd>
              {#if healthURL}
                <div class="url-line">
                  <code class="mono text-xs">{healthURL}</code>
                  <button type="button" class="copy-btn" aria-label="Copier l'URL de healthcheck" onclick={() => copyText(healthURL, "Healthcheck")}>
                    <Icon name="copy" />
                  </button>
                </div>
              {:else}<span class="muted">Non configuré</span>{/if}
            </dd>
            <dt>Tags</dt>
            <dd>
              {#if service.tags?.length}
                <div class="service-tags">
                  {#each service.tags as tag}<span class="tag">#{tag}</span>{/each}
                </div>
              {:else}<span class="muted">Aucun tag</span>{/if}
            </dd>
          </dl>
        </div>
      </section>

      <section class="panel">
        <div class="panel-header"><h2>État &amp; exploitation</h2><span class="meta">Temps réel</span></div>
        <div class="panel-pad">
          <dl class="kv">
            <dt>Unité systemd</dt>
            <dd>
              {#if service.unit}
                <code class="mono">{service.unit}</code>
                <span class="meta block">Version catalogue {service.version ?? "—"} · mis à jour {formatDateTime(service.updated_at)}</span>
              {:else}<span class="muted">Aucune unité associée</span>{/if}
            </dd>
            <dt>État systemd</dt>
            <dd>
              {#if service.unit}
                <StatusBadge
                  tone={unitTone}
                  label={!unitsAvailable ? "Agent indisponible" : unit ? unitLabel(unit.active_state, unit.sub_state) : "Inconnu"}
                  icon={unitTone === "ok" ? "check" : unitTone === "danger" ? "x" : "alert-triangle"}
                />
                {#if unit?.sub_state && unit.active_state === "active" && unit.sub_state !== "running"}
                  <span class="meta block">Sous-état : {unit.sub_state}</span>
                {/if}
              {:else}<span class="muted">—</span>{/if}
            </dd>
            <dt>Santé HTTP</dt>
            <dd>
              <StatusBadge tone={healthTone} label={healthLabel(healthResult?.status || "unknown")} />
              {#if healthResult?.latency_ms !== undefined}
                <span class="meta block">Latence : {healthResult.latency_ms} ms</span>
              {/if}
              {#if healthResult?.error}
                <span class="meta block">{healthResult.error}</span>
              {/if}
            </dd>
            <dt>Dernier contrôle</dt>
            <dd>{snapshot?.checked_at ? formatDateTime(snapshot.checked_at) : "—"}</dd>
          </dl>
          {#if !unitsAvailable && unitsError}
            <p class="alert alert-warn mt-3 mb-0 text-xs"><Icon name="alert-triangle" /><span>{unitsError}</span></p>
          {/if}
          {#if protectedUnit}
            <p class="mt-3 mb-0 text-xs text-warn">
              <Icon name="lock" size={13} /> Unité protégée : les actions d'arrêt et de redémarrage nécessitent l'onglet Opérations et une confirmation forcée.
            </p>
          {/if}
        </div>
      </section>
    </div>
    {#if !isAdmin}
      <p class="meta mt-3">Affichage en lecture seule : les logs et les opérations sont réservés aux administrateurs.</p>
    {/if}
  {:else if activeTab === "logs"}
    <section class="panel">
      <div class="panel-header">
        <div>
          <h2>Logs récents</h2>
          <span class="meta">
            {service.unit || "Sans unité"}
            {#if logsLoadedAt} · chargé à {logsLoadedAt.toLocaleTimeString("fr-FR")}{/if}
          </span>
        </div>
        <div class="head-actions">
          <button type="button" class="btn btn-secondary btn-sm" onclick={() => copyText(logs.join("\n"), "Journal")} disabled={logs.length === 0}>
            <Icon name="copy" /> Copier
          </button>
          <button type="button" class="btn btn-secondary btn-sm" onclick={() => loadLogs()} disabled={logsLoading || !service.unit} aria-busy={logsLoading}>
            {#if logsLoading}<span class="spinner" aria-hidden="true"></span>{:else}<Icon name="refresh" />{/if}
            Actualiser
          </button>
        </div>
      </div>
      <div class="panel-pad">
        {#if !service.unit}
          <EmptyState icon="terminal" title="Aucune unité systemd" message="Les logs ne sont pas disponibles pour ce service." />
        {:else if logsLoading && !logsLoaded}
          <div class="space-y-2"><Skeleton className="h-4 w-full" /><Skeleton className="h-4 w-5/6" /><Skeleton className="h-4 w-2/3" /></div>
        {:else if logsError}
          <ErrorPanel message={logsError} onretry={() => loadLogs()} />
        {:else if logs.length === 0}
          <EmptyState icon="terminal" title="Aucun log récent" message="Aucune ligne retournée pour cette unité." />
        {:else}
          <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
          <pre class="terminal" role="region" tabindex="0" aria-label="Journal systemd de {service.unit}">{logs.join("\n")}</pre>
        {/if}
      </div>
    </section>
  {:else if activeTab === "operations"}
    <section class="panel">
      <div class="panel-header">
        <h2>Opérations</h2>
        <span class="meta">{service.unit || "Sans unité"}</span>
      </div>
      <div class="panel-pad">
        {#if !service.unit}
          <EmptyState icon="cpu" title="Aucune unité systemd" message="Aucune opération n'est disponible pour ce service." />
        {:else if !unitsAvailable}
          <div class="alert alert-warn"><Icon name="alert-triangle" /><span>Agent d'opérations indisponible : {unitsError || "actions désactivées."}</span></div>
        {:else}
          {#if unit}
            <p class="meta m-0 mb-3">État courant : <strong class="text-ink">{unitLabel(unit.active_state, unit.sub_state)}</strong> · {service.unit}</p>
          {/if}
          {#if protectedUnit}
            <div class="alert alert-warn mb-3">
              <Icon name="lock" />
              <span>Unité protégée : l'arrêt et le redémarrage normaux sont désactivés. Utilisez la zone « Actions forcées » avec précaution.</span>
            </div>
          {/if}
          <div class="action-row">
            <button type="button" class="btn btn-primary btn-sm" disabled={actionBusy || !canStart} onclick={() => requestAction("start")}>
              <Icon name="play" /> Démarrer
            </button>
            <button type="button" class="btn btn-secondary btn-sm" disabled={actionBusy || !canRestart || protectedUnit} onclick={() => requestAction("restart")}>
              <Icon name="restart" /> Redémarrer
            </button>
            <button type="button" class="btn btn-secondary btn-sm" disabled={actionBusy || !canReload || protectedUnit} onclick={() => requestAction("reload")}>
              <Icon name="reload" /> Recharger
            </button>
            <button type="button" class="btn btn-danger btn-sm" disabled={actionBusy || !canStop || protectedUnit} onclick={() => requestAction("stop")}>
              <Icon name="stop" /> Arrêter
            </button>
          </div>
          {#if protectedUnit}
            <details class="danger-disclosure">
              <summary>Actions forcées (danger)</summary>
              <div class="danger-body">
                <p class="meta m-0">Ces actions contournent la protection de l'unité <code class="mono">{service.unit}</code>. Elles sont tracées dans l'audit.</p>
                <div class="action-row">
                  <button type="button" class="btn btn-danger btn-sm" disabled={actionBusy || !canRestart} onclick={() => requestAction("restart", true)}>
                    <Icon name="restart" /> Forcer le redémarrage
                  </button>
                  <button type="button" class="btn btn-danger btn-sm" disabled={actionBusy || !canStop} onclick={() => requestAction("stop", true)}>
                    <Icon name="stop" /> Forcer l'arrêt
                  </button>
                </div>
              </div>
            </details>
          {/if}
          {#if actionError && !pending}
            <div class="alert alert-danger mt-3" role="alert"><Icon name="alert-circle" /><span>{actionError}</span></div>
          {/if}
        {/if}
      </div>
    </section>
  {/if}

  <ConfirmDialog
    open={pending !== null}
    title={pending?.title ?? ""}
    message={pending?.message ?? ""}
    warning={pending?.warning}
    error={actionError}
    confirmLabel={pending?.confirmLabel ?? "Confirmer"}
    tone={pending?.tone ?? "primary"}
    busy={actionBusy}
    onconfirm={() => { if (pending) void runAction(pending.action, pending.force); }}
    oncancel={() => { if (!actionBusy) { pending = null; actionError = ""; } }}
  />
{/if}
