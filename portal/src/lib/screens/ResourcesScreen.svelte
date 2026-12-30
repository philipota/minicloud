<script lang="ts">
  import PageHeader from "../components/PageHeader.svelte";
  import SectionTabs from "../components/SectionTabs.svelte";
  import Pagination from "../components/Pagination.svelte";
  import ServiceAccessPanel from "../components/ServiceAccessPanel.svelte";
  import LoadingState from "../components/LoadingState.svelte";
  import StatusTag from "../components/StatusTag.svelte";
  import EmptyState from "../components/EmptyState.svelte";
  import FilterSelect from "../components/FilterSelect.svelte";
  let { ctrl }: { ctrl: any } = $props();
  const app = $derived(ctrl.app);
  const actions = $derived(ctrl.actions);
  const canWrite = $derived(actions.can("resourcesWrite"));
  let query = $state("");
  $effect(() => { query = app.resourceQuery || ""; });
  const typeOptions = $derived.by(() => {
    const map = new Map<string, { value: string; label: string; keywords?: string }>();
    for (const rt of app.catalog || []) {
      const value = `${rt.provider}/${rt.kind}`;
      map.set(value, { value, label: rt.name || value, keywords: `${rt.provider} ${rt.kind} ${rt.service || ""}` });
    }
    return [{ value: "", label: "Tous les types", keywords: "tous" }, ...Array.from(map.values())];
  });
  const rows = $derived((app.resourceResults || []).filter((r: any) => {
    if (app.resourceStateFilter && String(r.status?.provisioningState || "").toLowerCase() !== app.resourceStateFilter) return false;
    if (app.resourceProjectFilter && r.project !== app.resourceProjectFilter && r.projectUid !== app.resourceProjectFilter) return false;
    if (app.resourceGroupFilter && r.resourceGroup !== app.resourceGroupFilter && r.groupUid !== app.resourceGroupFilter) return false;
    return true;
  }));
  function typeLabel(item: any) {
    const found = (app.catalog || []).find((rt: any) => rt.provider === item.provider && rt.kind === item.type);
    return found?.name || `${item.provider}/${item.type}`;
  }
  function runSearch() { void actions.searchResources(query, app.resourceTypeFilter); }
  const pageTotal = $derived(app.resourcePage?.total ?? rows.length);
  const pageLimit = $derived(app.resourcePage?.limit ?? 25);
  const hasActiveFilters = $derived(!!(app.resourceTypeFilter || app.resourceStateFilter || app.resourceProjectFilter || app.resourceGroupFilter || query));
</script>

<PageHeader eyebrow="Ressources" title="Explorateur" description="Rechercher, filtrer et ouvrir une ressource." actionLabel={canWrite ? "Créer une ressource" : ""} onaction={canWrite ? () => actions.navigate("/resources/new") : undefined} />

<SectionTabs items={[{"id": "resources", "label": "Explorateur", "path": "/resources"}, {"id": "architecture", "label": "Architecture", "path": "/resources/architecture"}]} active="resources" onselect={(path) => actions.navigate(path)} />

<ServiceAccessPanel {ctrl} />

<section class="panel panel-pad">
  <div class="row mb-2">
    <input class="input resource-search" placeholder="Rechercher par nom ou UUID…" bind:value={query} oninput={runSearch} aria-label="Rechercher une ressource" />
    <FilterSelect class="resource-filter-type" ariaLabel="Filtrer par type" placeholder="Tous les types" value={app.resourceTypeFilter} options={typeOptions} onchange={(next) => actions.searchResources(query, String(next), { debounce: false })} />
    <select class="input resource-filter-state" aria-label="Filtrer par état" bind:value={app.resourceStateFilter}>
      <option value="">Tous les états</option>
      <option value="succeeded">Succeeded</option>
      <option value="failed">Failed</option>
      <option value="pending">Pending</option>
      <option value="updating">Updating</option>
    </select>
    {#if app.resourceTypeFilter || app.resourceStateFilter || app.resourceProjectFilter || app.resourceGroupFilter || query}
      <button class="btn btn-sm" onclick={() => actions.clearResourceFilters()}>Réinitialiser</button>
    {/if}
  </div>
  <details class="mb-2">
    <summary class="small muted">Filtres avancés</summary>
    <div class="row mt-1">
      <input class="input resource-filter-advanced" placeholder="Projet" bind:value={app.resourceProjectFilter} aria-label="Filtrer par projet" />
      <input class="input resource-filter-advanced" placeholder="Groupe de ressources" bind:value={app.resourceGroupFilter} aria-label="Filtrer par groupe" />
    </div>
  </details>
  <div class="row justify-between mb-1">
    <p class="small muted resource-count" aria-live="polite">{rows.length} ressource{rows.length === 1 ? "" : "s"} affichée{rows.length === 1 ? "" : "s"} sur {pageTotal}</p>
    {#if rows.length}<button class="btn btn-sm" onclick={() => actions.navigate("/resources/new")} disabled={!canWrite}>Nouvelle ressource</button>{/if}
  </div>
  {#if app.resourcesLoading}
    <LoadingState label="Chargement des ressources…" />
  {:else if !rows.length}
    {#if hasActiveFilters}
      <div class="empty">
        <p><strong>Aucune ressource ne correspond aux filtres.</strong></p>
        <p class="muted small">Modifiez la recherche ou réinitialisez les filtres.</p>
        <button class="btn" onclick={() => actions.clearResourceFilters()}>Réinitialiser les filtres</button>
      </div>
    {:else}
      <EmptyState title="Aucune ressource dans cette souscription." description="Créez une première ressource pour commencer.">{#if canWrite}<button class="btn btn-primary" onclick={() => actions.navigate("/resources/new")}>Créer une ressource</button>{/if}</EmptyState>
    {/if}
  {:else}
    <div class="table-wrap"><table class="table table-cards">
      <thead><tr><th>Nom</th><th>Type</th><th>État</th><th>Groupe</th></tr></thead>
      <tbody>
        {#each rows as r}
          <tr>
            <td data-label="Nom"><button class="clickable-link" onclick={() => actions.openResource(r.uid)}>{r.name}</button><div class="mono small muted break">{r.uid}</div></td>
            <td data-label="Type">{typeLabel(r)}</td>
            <td data-label="État"><StatusTag status={r.status?.provisioningState || "pending"} label={r.status?.provisioningState || "Pending"} /></td>
            <td data-label="Groupe" class="small">{r.project} / {r.resourceGroup}</td>
          </tr>
        {/each}
      </tbody>
    </table></div>
    <Pagination page={1} pageSize={pageLimit} total={pageTotal} hasMore={!!app.resourcePage?.hasMore} loading={app.resourcesLoading} label="ressources" onloadmore={() => actions.loadMoreResources()} />
  {/if}
</section>
