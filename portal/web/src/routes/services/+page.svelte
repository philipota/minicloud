<script lang="ts">
  import { onMount } from "svelte";
  import { page } from "$app/state";
  import {
    apiFetch,
    errorMessage,
    type Service,
    type StatusSnapshot,
    type UnitList,
    type UnitStatus,
  } from "#lib/api";
  import { filterAndSortServices, type ServiceStatusFilter } from "#lib/filter";
  import { formatDateTime, healthClass, healthLabel, unitClass, unitLabel } from "#lib/format";
  import { startPolling } from "#lib/poll";
  import EmptyState from "#lib/components/EmptyState.svelte";
  import ErrorPanel from "#lib/components/ErrorPanel.svelte";
  import Icon from "#lib/components/Icon.svelte";
  import ServiceCard from "#lib/components/ServiceCard.svelte";
  import Skeleton from "#lib/components/Skeleton.svelte";
  import StatusBadge from "#lib/components/StatusBadge.svelte";

  const initialStatus = page.url.searchParams.get("status");
  const initialView = page.url.searchParams.get("view");

  let query = $state(page.url.searchParams.get("q") ?? "");
  let category = $state(page.url.searchParams.get("category") ?? "");
  let status = $state<ServiceStatusFilter>(
    initialStatus === "up" || initialStatus === "down" || initialStatus === "unknown" ? initialStatus : "all",
  );
  let view = $state<"grid" | "list">(initialView === "list" ? "list" : "grid");

  let loading = $state(true);
  let refreshing = $state(false);
  let services = $state<Service[]>([]);
  let snapshot = $state<StatusSnapshot | null>(null);
  let units = $state<Record<string, UnitStatus>>({});
  let unitsAvailable = $state(true);
  let catalogError = $state("");
  let statusError = $state("");
  let unitsError = $state("");
  let loadedAt = $state<Date | null>(null);
  let requestSeq = 0;

  const healthById = $derived<Record<string, string>>(
    Object.fromEntries((snapshot?.items ?? []).map((item) => [item.id, item.status])),
  );

  const categories = $derived(
    [...new Set(services.map((service) => service.category).filter((value): value is string => Boolean(value)))].sort((a, b) =>
      a.localeCompare(b, "fr", { sensitivity: "base" }),
    ),
  );

  const filtered = $derived(filterAndSortServices(services, { query, category, status }, healthById));

  const hasFilters = $derived(Boolean(query.trim() || category || status !== "all"));

  const attentionCount = $derived(
    services.filter((service) => {
      const health = healthById[service.id] || "unknown";
      const unit = service.unit ? units[service.unit] : undefined;
      return health === "down" || unit?.active_state === "failed";
    }).length,
  );

  function syncUrl() {
    if (typeof window === "undefined") return;
    const params = new URLSearchParams();
    if (query.trim()) params.set("q", query.trim());
    if (category) params.set("category", category);
    if (status !== "all") params.set("status", status);
    if (view === "list") params.set("view", "list");
    const suffix = params.toString();
    window.history.replaceState(null, "", suffix ? `/services?${suffix}` : "/services");
  }

  function resetFilters() {
    query = "";
    category = "";
    status = "all";
    syncUrl();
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
    const [servicesRes, statusRes, unitsRes] = await Promise.allSettled([
      apiFetch<{ items: Service[] }>("/api/v1/services?limit=500"),
      apiFetch<StatusSnapshot>(force ? "/api/v1/status?refresh=1" : "/api/v1/status"),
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

  $effect(() => {
    query;
    category;
    status;
    view;
    syncUrl();
  });

  onMount(() => {
    void load(false);
    return startPolling(() => load(false), 30_000);
  });
</script>

<div class="page-head">
  <div>
    <p class="eyebrow">Ressources</p>
    <h1>Catalogue des services</h1>
    <p class="muted">Trouvez, comparez et ouvrez les applications du mini-cloud. La session SSO Authelia est partagée sur le domaine public.</p>
  </div>
  <div class="head-actions">
    <span class="meta">
      {filtered.length} sur {services.length} service{services.length > 1 ? "s" : ""}
      {#if attentionCount > 0} · <strong class="text-danger">{attentionCount} à surveiller</strong>{/if}
    </span>
    <button type="button" class="btn btn-secondary" onclick={() => load(true)} disabled={refreshing} aria-busy={refreshing}>
      {#if refreshing}<span class="spinner" aria-hidden="true"></span>{:else}<Icon name="refresh" />{/if}
      Rafraîchir
    </button>
  </div>
</div>

{#if statusError}
  <div class="alert alert-warn mb-4" role="status">
    <Icon name="alert-triangle" />
    <span>Santé indisponible : {statusError}{#if snapshot?.checked_at} · dernières données : {formatDateTime(snapshot.checked_at)}{/if}</span>
  </div>
{/if}

{#if !unitsAvailable && unitsError}
  <div class="alert alert-warn mb-4" role="status">
    <Icon name="alert-triangle" />
    <span>État systemd indisponible : {unitsError}</span>
  </div>
{/if}

<form class="panel panel-pad mb-4" onsubmit={(event) => event.preventDefault()}>
  <div class="toolbar">
    <div class="search-field">
      <Icon name="search" />
      <input
        class="input"
        type="search"
        bind:value={query}
        placeholder="Rechercher un service, une catégorie, un tag…"
        aria-label="Rechercher un service"
      />
    </div>
    <div class="field">
      <label for="category-filter">Catégorie</label>
      <select id="category-filter" class="select" bind:value={category}>
        <option value="">Toutes</option>
        {#each categories as item}
          <option value={item}>{item}</option>
        {/each}
      </select>
    </div>
    <div class="field">
      <label for="status-filter">Santé HTTP</label>
      <select id="status-filter" class="select" bind:value={status}>
        <option value="all">Toutes</option>
        <option value="up">En ligne</option>
        <option value="down">Hors ligne</option>
        <option value="unknown">Non testé</option>
      </select>
    </div>
    <div class="field">
      <span class="eyebrow">Affichage</span>
      <div class="segmented" role="group" aria-label="Mode d'affichage">
        <button type="button" aria-pressed={view === "grid" ? "true" : "false"} aria-label="Vue grille" onclick={() => (view = "grid")}>
          <Icon name="grid" />
        </button>
        <button type="button" aria-pressed={view === "list" ? "true" : "false"} aria-label="Vue liste" onclick={() => (view = "list")}>
          <Icon name="list" />
        </button>
      </div>
    </div>
    <div class="flex items-end gap-2">
      {#if hasFilters}
        <button type="button" class="btn btn-ghost btn-sm" onclick={resetFilters}>Réinitialiser</button>
      {/if}
    </div>
  </div>
</form>

{#if loading}
  <div class="service-grid">
    {#each Array(6) as _}
      <div class="service-card">
        <Skeleton className="h-4 w-24" />
        <Skeleton className="h-5 w-40" />
        <Skeleton className="h-3 w-full" />
        <Skeleton className="h-3 w-2/3" />
        <div class="mt-2 flex gap-2"><Skeleton className="h-8 w-24" /><Skeleton className="h-8 w-20" /></div>
      </div>
    {/each}
  </div>
{:else if catalogError}
  <ErrorPanel message={catalogError} onretry={() => load(true)} />
{:else if services.length === 0}
  <EmptyState icon="services" title="Aucun service enregistré" message="Le catalogue est vide. Ajoutez des services dans la configuration puis actualisez." />
{:else if filtered.length === 0}
  <EmptyState icon="search" title="Aucun service ne correspond" message="Modifiez la recherche ou les filtres pour retrouver un service." actionLabel="Effacer les filtres" onaction={resetFilters} />
{:else if view === "grid"}
  <section class="service-grid" aria-label="Services">
    {#each filtered as service (service.id)}
      <ServiceCard service={service} health={healthById[service.id]} unit={unitOf(service)} unitsAvailable={unitsAvailable} />
    {/each}
  </section>
{:else}
  <div class="table-wrap">
    <table class="data-table">
      <thead>
        <tr>
          <th scope="col">Service</th>
          <th scope="col">Catégorie</th>
          <th scope="col">HTTP</th>
          <th scope="col">systemd</th>
          <th scope="col">Tags</th>
          <th scope="col"><span class="sr-only">Actions</span></th>
        </tr>
      </thead>
      <tbody>
        {#each filtered as service (service.id)}
          <tr>
            <td>
              <a class="font-semibold text-ink" href={`/services/${encodeURIComponent(service.id)}`}>{service.name}</a>
              <div class="meta mono">{service.id}</div>
            </td>
            <td class="text-muted">{service.category || "—"}</td>
            <td><StatusBadge tone={healthClass(healthById[service.id] || "unknown")} label={healthLabel(healthById[service.id] || "unknown")} /></td>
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
            <td>
              <div class="flex flex-wrap gap-1">
                {#each service.tags ?? [] as tag}<span class="tag">#{tag}</span>{/each}
              </div>
            </td>
            <td class="whitespace-nowrap text-right">
              <a class="btn btn-secondary btn-sm" href={`/services/${encodeURIComponent(service.id)}`}>Gérer</a>
            </td>
          </tr>
        {/each}
      </tbody>
    </table>
  </div>
{/if}

{#if loadedAt && !loading}
  <p class="meta mt-4">Dernière actualisation : {loadedAt.toLocaleTimeString("fr-FR")} · auto-refresh 30 s</p>
{/if}
