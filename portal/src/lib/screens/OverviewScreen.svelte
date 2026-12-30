<script lang="ts">
  import ScreenHeader from "../components/ScreenHeader.svelte";
  import ServiceAccessPanel from "../components/ServiceAccessPanel.svelte";
  let { ctrl }: { ctrl: any } = $props();
  const app = $derived(ctrl.app);
  const actions = $derived(ctrl.actions);
  const canWrite = $derived(actions.can("resourcesWrite"));
  const recentResources = $derived((app.tenantResources || []).slice(0, 6));
  const recentOps = $derived((app.operations || []).slice(0, 6));
  const failedOps = $derived((app.operations || []).filter((o: any) => ["Failed", "Canceled"].includes(String(o.status))).slice(0, 3));
  const resourcesTotal = $derived((app.tenantResources || []).length);
  const resourceOkCount = $derived((app.tenantResources || []).filter((r: any) => String(r?.status?.provisioningState || "").toLowerCase() === "succeeded").length);
  const resourceFailedCount = $derived((app.tenantResources || []).filter((r: any) => String(r?.status?.provisioningState || "").toLowerCase() === "failed").length);
  const resourcePendingCount = $derived(Math.max(0, resourcesTotal - resourceOkCount - resourceFailedCount));
  const servicesAccessible = $derived((app.sharedAccess || []).filter((a: any) => a && (a.canUse || a.canCreate || a.canConnect || a.canManageOwn)).length);
  function stateClass(item: any) {
    const s = String(item?.status?.provisioningState || "").toLowerCase();
    return s === "succeeded" ? "ok" : s === "failed" ? "danger" : "warn";
  }
  function typeLabel(item: any) {
    const found = (app.catalog || []).find((rt: any) => rt.provider === item.provider && rt.kind === item.type);
    return found?.name || `${item.provider}/${item.type}`;
  }
</script>

<ScreenHeader eyebrow="Accueil" title={`Bonjour ${app.me?.name || app.me?.email || ""}`} description="Vue d'ensemble de la souscription active." actionLabel={canWrite ? "Créer une ressource" : ""} onaction={canWrite ? () => actions.navigate("/resources/new") : undefined} />

<section class="panel panel-pad" style="margin-bottom:1rem" aria-labelledby="overview-summary-title">
  <div class="section-head">
    <div><p class="eyebrow">Périmètre actif</p><h2 id="overview-summary-title">Résumé de la souscription</h2></div>
    <div class="row">
      <span class="tag">{app.tenant?.name || "—"} › {app.subscription?.name || "—"}</span>
      <a class="btn btn-sm" href="/api/docs" target="_blank" rel="noopener noreferrer">Documentation API</a>
    </div>
  </div>
  <div class="grid cols-3 summary-grid">
    <div class="stat-card">
      <span class="eyebrow">Ressources suivies</span>
      <strong class="stat">{resourcesTotal}</strong>
      <div class="row small muted"><span class="tag ok">{resourceOkCount} OK</span><span class="tag warn">{resourcePendingCount} en cours</span>{#if resourceFailedCount}<span class="tag danger">{resourceFailedCount} échec</span>{/if}</div>
      <button class="link-btn small" onclick={() => actions.navigate("/resources")}>Explorer les ressources</button>
    </div>
    <div class="stat-card">
      <span class="eyebrow">Opérations en échec</span>
      <strong class={failedOps.length > 0 ? "stat danger" : "stat"}>{failedOps.length}</strong>
      <div class="small muted">{failedOps.length ? "Une action est attendue." : "Aucune opération à traiter."}</div>
      <button class="link-btn small" onclick={() => actions.navigate("/platform/activity")}>Voir l'activité</button>
    </div>
    <div class="stat-card">
      <span class="eyebrow">Services accessibles</span>
      <strong class="stat">{servicesAccessible}</strong>
      <div class="small muted">{app.projects?.length || 0} projet{(app.projects?.length || 0) === 1 ? "" : "s"} dans la souscription</div>
      <button class="link-btn small" onclick={() => actions.navigate("/platform/services")}>Services MiniCloud</button>
    </div>
  </div>
</section>

<ServiceAccessPanel {ctrl} />

{#if failedOps.length}
  <div class="alert alert-error" role="alert" style="margin-bottom:1rem">
    <strong>À traiter · Opérations en échec</strong>
    <div class="stack" style="margin-top:.5rem">
      {#each failedOps as op}
        <div class="row"><span class="mono small">{op.kind}</span><span class="tag danger">{op.status}</span><button class="link-btn small" onclick={() => actions.navigate("/platform/activity")}>Voir l'activité</button></div>
      {/each}
    </div>
  </div>
{/if}

<div class="grid cols-2">
  <section class="panel panel-pad">
    <div class="section-head"><h2>Ressources récentes</h2><button class="btn btn-sm" onclick={() => actions.navigate("/resources")}>Tout voir</button></div>
    {#if !recentResources.length}
      <div class="empty">Aucune ressource dans cette souscription.</div>
    {:else}
      <div class="table-wrap"><table class="table">
        <thead><tr><th>Nom</th><th>Type</th><th>État</th></tr></thead>
        <tbody>
          {#each recentResources as r}
            <tr><td><button class="clickable-link" onclick={() => actions.openResource(r.uid)}>{r.name}</button></td><td>{typeLabel(r)}</td><td><span class={`tag ${stateClass(r)}`}>{r.status?.provisioningState || "Pending"}</span></td></tr>
          {/each}
        </tbody>
      </table></div>
    {/if}
  </section>
  <section class="panel panel-pad">
    <div class="section-head"><h2>Opérations récentes</h2><button class="btn btn-sm" onclick={() => actions.navigate("/platform/activity")}>Activité</button></div>
    {#if !recentOps.length}
      <div class="empty">Aucune opération.</div>
    {:else}
      <div class="table-wrap"><table class="table">
        <thead><tr><th>Type</th><th>Statut</th><th>Cible</th></tr></thead>
        <tbody>
          {#each recentOps as op}
            <tr><td class="mono small">{op.kind}</td><td><span class="tag">{op.status}</span></td><td class="mono small">{op.targetId || op.targetUid || "—"}</td></tr>
          {/each}
        </tbody>
      </table></div>
    {/if}
  </section>
</div>
