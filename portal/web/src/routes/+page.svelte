<script lang="ts">
  import { onMount } from "svelte";
  import {
    apiFetch,
    errorMessage,
    type Service,
    type StatusSnapshot,
    type SystemInfo,
    type UnitList,
    type UnitStatus,
  } from "#lib/api";
  import { filterAndSortServices } from "#lib/filter";
  import {
    formatBytes,
    formatDateTime,
    formatUptime,
    healthClass,
    healthLabel,
    percentLabel,
    relativeTime,
    unitClass,
    unitLabel,
  } from "#lib/format";
  import { startPolling } from "#lib/poll";
  import EmptyState from "#lib/components/EmptyState.svelte";
  import ErrorPanel from "#lib/components/ErrorPanel.svelte";
  import Icon from "#lib/components/Icon.svelte";
  import MetricCard from "#lib/components/MetricCard.svelte";
  import Skeleton from "#lib/components/Skeleton.svelte";
  import StatusBadge from "#lib/components/StatusBadge.svelte";

  let loading = $state(true);
  let refreshing = $state(false);
  let services = $state<Service[]>([]);
  let snapshot = $state<StatusSnapshot | null>(null);
  let system = $state<SystemInfo | null>(null);
  let units = $state<Record<string, UnitStatus>>({});
  let unitsAvailable = $state(true);
  let catalogError = $state("");
  let statusError = $state("");
  let systemError = $state("");
  let unitsError = $state("");
  let loadedAt = $state<Date | null>(null);
  let requestSeq = 0;

  const healthById = $derived<Record<string, string>>(
    Object.fromEntries((snapshot?.items ?? []).map((item) => [item.id, item.status])),
  );

  const sortedServices = $derived(
    filterAndSortServices(services, { query: "", category: "", status: "all" }, healthById),
  );

  const counts = $derived.by(() => {
    let up = 0;
    let down = 0;
    let unknown = 0;
    for (const service of services) {
      const status = healthById[service.id] || "unknown";
      if (status === "up") up++;
      else if (status === "down") down++;
      else unknown++;
    }
    return { total: services.length, up, down, unknown };
  });

  const attention = $derived(
    services.filter((service) => {
      const health = healthById[service.id] || "unknown";
      const unit = service.unit ? units[service.unit] : undefined;
      return health === "down" || unit?.active_state === "failed";
    }),
  );

  const allClear = $derived(
    !loading &&
      !catalogError &&
      !statusError &&
      services.length > 0 &&
      attention.length === 0 &&
      counts.up === services.length,
  );

  function statusOf(service: Service): string {
    return healthById[service.id] || "unknown";
  }

  function unitOf(service: Service): UnitStatus | undefined {
    return service.unit ? units[service.unit] : undefined;
  }

  function unitTone(service: Service): "ok" | "danger" | "warn" | "muted" {
    if (!service.unit || !unitsAvailable) return "muted";
    return unitClass(unitOf(service)?.active_state);
  }

  function unitText(service: Service): string {
    if (!service.unit) return "Hors systemd";
    if (!unitsAvailable) return "Agent indisponible";
    const unit = unitOf(service);
    return unit ? unitLabel(unit.active_state, unit.sub_state) : "Inconnu";
  }

  async function load(force = false): Promise<void> {
    if (refreshing) return;
    const seq = ++requestSeq;
    if (force) refreshing = true;
    const [servicesRes, statusRes, systemRes, unitsRes] = await Promise.allSettled([
      apiFetch<{ items: Service[] }>("/api/v1/services?limit=500"),
      apiFetch<StatusSnapshot>(force ? "/api/v1/status?refresh=1" : "/api/v1/status"),
      apiFetch<SystemInfo>("/api/v1/system"),
      apiFetch<UnitList>("/api/v1/units"),
    ]);
    if (seq !== requestSeq) return;

    if (servicesRes.status === "fulfilled") {
      services = servicesRes.value.items ?? [];
      catalogError = "";
    } else {
      catalogError = errorMessage(servicesRes.reason, "Catalogue indisponible.");
    }
    if (statusRes.status === "fulfilled") {
      snapshot = statusRes.value;
      statusError = "";
    } else {
      statusError = errorMessage(statusRes.reason, "État de santé indisponible.");
    }
    if (systemRes.status === "fulfilled") {
      system = systemRes.value;
      systemError = "";
    } else {
      systemError = errorMessage(systemRes.reason, "Métriques système indisponibles.");
    }
    if (unitsRes.status === "fulfilled") {
      units = Object.fromEntries((unitsRes.value.units ?? []).map((unit) => [unit.unit, unit]));
      unitsAvailable = true;
      unitsError = "";
    } else {
      unitsAvailable = false;
      unitsError = errorMessage(unitsRes.reason, "Agent d'opérations indisponible.");
    }
    loadedAt = new Date();
    loading = false;
    refreshing = false;
  }

  onMount(() => {
    void load(false);
    return startPolling(() => load(false), 30_000);
  });
</script>

<div class="page-head">
  <div>
    <p class="eyebrow">Pilotage</p>
    <h1>Vue d'ensemble</h1>
    <p class="muted">
      {#if system}
        {system.hostname} · {formatUptime(system.uptime_seconds)} de disponibilité · état des services, unités et ressources.
      {:else}
        État des services, unités systemd et ressources de l'hôte.
      {/if}
    </p>
  </div>
  <div class="head-actions">
    <span class="meta">
      {#if snapshot?.checked_at}
        Dernier contrôle {relativeTime(snapshot.checked_at)}
      {:else if loadedAt}
        Actualisé {relativeTime(loadedAt)}
      {:else}
        Chargement…
      {/if}
    </span>
    <button type="button" class="btn btn-secondary" onclick={() => load(true)} disabled={refreshing} aria-busy={refreshing}>
      {#if refreshing}<span class="spinner" aria-hidden="true"></span>{:else}<Icon name="refresh" />{/if}
      Rafraîchir l'état
    </button>
  </div>
</div>

{#if statusError}
  <div class="alert alert-warn mb-4" role="status">
    <Icon name="alert-triangle" />
    <span>
      Actualisation impossible : {statusError}
      {#if snapshot?.checked_at} · dernières données valides : {formatDateTime(snapshot.checked_at)}{/if}
    </span>
  </div>
{/if}

{#if loading}
  <div class="kpi-grid mb-4">
    {#each Array(4) as _}
      <div class="kpi-card"><Skeleton className="h-3 w-20" /><div class="mt-3"><Skeleton className="h-7 w-16" /></div></div>
    {/each}
  </div>
  <div class="grid gap-4 xl:grid-cols-[minmax(0,1.15fr)_minmax(0,0.85fr)]">
    <div class="panel panel-pad"><Skeleton className="h-5 w-40" /><div class="mt-4 space-y-3"><Skeleton className="h-12 w-full" /><Skeleton className="h-12 w-full" /><Skeleton className="h-12 w-full" /></div></div>
    <div class="panel panel-pad"><Skeleton className="h-5 w-36" /><div class="mt-4 space-y-3"><Skeleton className="h-20 w-full" /><Skeleton className="h-20 w-full" /></div></div>
  </div>
{:else}
  <section class="kpi-grid mb-4" aria-label="Résumé des services">
    <article class="kpi-card">
      <span class="kpi-label"><Icon name="services" size={14} /> Services</span>
      <strong class="kpi-value mono">{counts.total}</strong>
      <span class="kpi-note">dans le catalogue</span>
    </article>
    <article class="kpi-card kpi-ok">
      <span class="kpi-label"><Icon name="check" size={14} /> En ligne</span>
      <strong class="kpi-value mono">{counts.up}</strong>
      <span class="kpi-note">healthchecks HTTP OK</span>
    </article>
    <article class={`kpi-card ${counts.down > 0 ? "kpi-danger" : ""}`}>
      <span class="kpi-label"><Icon name="alert-circle" size={14} /> Hors ligne</span>
      <strong class="kpi-value mono">{counts.down}</strong>
      <span class="kpi-note">à vérifier en priorité</span>
    </article>
    <article class="kpi-card">
      <span class="kpi-label"><Icon name="help" size={14} /> Non testés</span>
      <strong class="kpi-value mono">{counts.unknown}</strong>
      <span class="kpi-note">sans healthcheck ou en attente</span>
    </article>
  </section>

  <div class="grid gap-4 xl:grid-cols-[minmax(0,1.15fr)_minmax(0,0.85fr)]">
    <div class="section min-w-0">
      <div class="panel">
        <div class="panel-header">
          <h2>À surveiller</h2>
          <span class="meta">{attention.length} anomalie{attention.length > 1 ? "s" : ""}</span>
        </div>
        <div class="panel-pad">
          {#if catalogError}
            <ErrorPanel message={catalogError} onretry={() => load(true)} />
          {:else if allClear}
            <div class="alert alert-ok" role="status">
              <Icon name="check" />
              <span>Tous les services surveillés répondent normalement.</span>
            </div>
          {:else if attention.length > 0}
            <div class="divide-y divide-line">
              {#each attention as service (service.id)}
                <div class="flex flex-wrap items-center justify-between gap-3 py-2.5 first:pt-0 last:pb-0">
                  <div class="min-w-0">
                    <a class="font-semibold text-ink" href={`/services/${encodeURIComponent(service.id)}`}>{service.name}</a>
                    <div class="mt-1 flex flex-wrap gap-1.5">
                      <StatusBadge tone={healthClass(statusOf(service))} label={healthLabel(statusOf(service))} />
                      {#if service.unit}
                        <StatusBadge
                          tone={unitTone(service)}
                          label={unitText(service)}
                          icon={unitTone(service) === "ok" ? "check" : unitTone(service) === "danger" ? "x" : "alert-triangle"}
                        />
                      {/if}
                      {#if service.category}<span class="badge">{service.category}</span>{/if}
                    </div>
                  </div>
                  <a class="btn btn-secondary btn-sm" href={`/services/${encodeURIComponent(service.id)}`}>Diagnostiquer</a>
                </div>
              {/each}
            </div>
          {:else if services.length === 0}
            <EmptyState icon="services" title="Aucun service enregistré" message="Le catalogue est vide pour le moment." />
          {:else}
            <div class="alert alert-info">
              <Icon name="help" />
              <span>Aucune anomalie confirmée · {counts.unknown} signal{counts.unknown > 1 ? "x" : ""} non testé{counts.unknown > 1 ? "s" : ""}.</span>
            </div>
          {/if}
          {#if !unitsAvailable && unitsError}
            <p class="alert alert-warn mt-3 mb-0 text-xs">
              <Icon name="alert-triangle" />
              <span>État systemd indisponible : {unitsError}</span>
            </p>
          {/if}
        </div>
      </div>

      <div class="panel mt-4">
        <div class="panel-header">
          <h2>Services</h2>
          <a class="text-xs font-semibold" href="/services">Ouvrir le catalogue →</a>
        </div>
        {#if sortedServices.length === 0}
          <div class="panel-pad">
            <EmptyState icon="services" title="Catalogue vide" message="Ajoutez des services dans la configuration du catalogue." />
          </div>
        {:else}
          <div class="table-wrap rounded-none border-0">
            <table class="data-table">
              <thead>
                <tr>
                  <th scope="col">Service</th>
                  <th scope="col">Catégorie</th>
                  <th scope="col">HTTP</th>
                  <th scope="col">systemd</th>
                  <th scope="col"><span class="sr-only">Action</span></th>
                </tr>
              </thead>
              <tbody>
                {#each sortedServices as service (service.id)}
                  <tr>
                    <td>
                      <a class="font-semibold text-ink" href={`/services/${encodeURIComponent(service.id)}`}>{service.name}</a>
                      <div class="meta mono">{service.id}</div>
                    </td>
                    <td class="text-muted">{service.category || "—"}</td>
                    <td><StatusBadge tone={healthClass(statusOf(service))} label={healthLabel(statusOf(service))} /></td>
                    <td>
                      {#if service.unit}
                        <StatusBadge
                          tone={unitTone(service)}
                          label={unitText(service)}
                          icon={unitTone(service) === "ok" ? "check" : unitTone(service) === "danger" ? "x" : "alert-triangle"}
                        />
                      {:else}
                        <span class="meta">—</span>
                      {/if}
                    </td>
                    <td class="text-right whitespace-nowrap">
                      <a class="text-xs font-semibold" href={`/services/${encodeURIComponent(service.id)}`}>Gérer →</a>
                    </td>
                  </tr>
                {/each}
              </tbody>
            </table>
          </div>
        {/if}
      </div>
    </div>

    <div class="section min-w-0">
      <div class="panel">
        <div class="panel-header">
          <h2>Ressources système</h2>
          {#if system}<span class="meta mono">{system.hostname}</span>{/if}
        </div>
        <div class="panel-pad">
          {#if systemError}
            <ErrorPanel message={systemError} onretry={() => load(true)} />
          {:else if system}
            <div class="metric-grid">
              <MetricCard
                label="CPU"
                icon="cpu"
                value={percentLabel(system.cpu.percent)}
                percent={system.cpu.percent}
                note={`${system.cpu.count} cœurs · load ${system.cpu.load1.toFixed(2)} ${system.cpu.load5.toFixed(2)} ${system.cpu.load15.toFixed(2)}`}
              />
              <MetricCard
                label="RAM"
                icon="activity"
                value={percentLabel(system.memory.percent)}
                percent={system.memory.percent}
                note={`${formatBytes(system.memory.used_bytes)} / ${formatBytes(system.memory.total_bytes)} utilisés`}
              />
              <MetricCard
                label="Swap"
                icon="database"
                value={percentLabel(system.memory.swap_percent)}
                percent={system.memory.swap_percent}
                note={`${formatBytes(system.memory.swap_used_bytes)} / ${formatBytes(system.memory.swap_total_bytes)}`}
              />
              {#each system.disks as disk (disk.mount)}
                <MetricCard
                  label={disk.label}
                  icon="disk"
                  value={percentLabel(disk.percent)}
                  percent={disk.percent}
                  note={`${formatBytes(disk.used_bytes)} / ${formatBytes(disk.total_bytes)} · ${formatBytes(disk.free_bytes)} libres · ${disk.filesystem}`}
                />
              {/each}
            </div>
          {:else}
            <Skeleton className="h-20 w-full" />
          {/if}
        </div>
      </div>

      <div class="panel mt-4 panel-pad">
        <div class="flex items-center justify-between gap-3">
          <div>
            <p class="eyebrow mb-1">Raccourcis</p>
            <h2 class="m-0 text-base">Explorer le mini-cloud</h2>
          </div>
          <Icon name="architecture" size={20} />
        </div>
        <div class="mt-3 flex flex-wrap gap-2">
          <a class="btn btn-secondary btn-sm" href="/services"><Icon name="services" /> Catalogue</a>
          <a class="btn btn-secondary btn-sm" href="/architecture"><Icon name="architecture" /> Architecture</a>
          <a class="btn btn-secondary btn-sm" href="/account"><Icon name="account" /> Mon compte</a>
        </div>
      </div>
    </div>
  </div>
{/if}
