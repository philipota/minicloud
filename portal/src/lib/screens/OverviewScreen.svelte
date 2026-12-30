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

<div class="panel panel-pad" style="margin-bottom:1rem">
  <div class="section-head">
    <div><p class="eyebrow">Périmètre actif</p><h2>{app.tenant?.name || "—"} › {app.subscription?.name || "—"}</h2></div>
    <span class="tag">{app.projects.length} projet{app.projects.length === 1 ? "" : "s"} · {app.tenantResources.length} ressource{app.tenantResources.length === 1 ? "" : "s"}</span>
  </div>
  <div class="row">
    <button class="btn" onclick={() => actions.navigate("/organization/projects")}>Voir les projets</button>
    <button class="btn" onclick={() => actions.navigate("/resources")}>Explorer les ressources</button>
    <button class="btn" onclick={() => actions.navigate("/platform/services")}>Services MiniCloud</button>
  </div>
</div>

<ServiceAccessPanel {ctrl} />

{#if failedOps.length}
  <div class="alert alert-error" role="alert" style="margin-bottom:1rem">
    <strong>Opérations à traiter</strong>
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
