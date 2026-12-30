<script lang="ts">
  import Drawer from "../components/Drawer.svelte";
  import ScreenHeader from "../components/ScreenHeader.svelte";
  import SectionTabs from "../components/SectionTabs.svelte";
  import EmptyState from "../components/EmptyState.svelte";
  let { ctrl }: { ctrl: any } = $props();
  const app = $derived(ctrl.app);
  const actions = $derived(ctrl.actions);
  const canWrite = $derived(actions.can("resourcesWrite"));
  const canDelete = $derived(actions.can("resourcesDelete"));
  let createOpen = $state(false);
  let newName = $state("");
  const project = $derived((app.projects || []).find((p: any) => p.uid === app.route.project || p.name === app.route.project));
  const groups = $derived((app.allGroups || []).filter((g: any) => project && (g.projectUid === project.uid || g.project === project.name)));
  function resourcesFor(group: any) {
    return (app.tenantResources || []).filter((r: any) => r.groupUid === group.uid || (r.project === group.project && r.resourceGroup === group.name)).length;
  }
  async function create() {
    if (!newName.trim() || !project) return;
    const ok = await actions.createResourceGroup(project, newName.trim());
    if (ok) { newName = ""; createOpen = false; }
  }
</script>

<div class="crumbs"><button class="crumb" onclick={() => actions.navigate("/organization/projects")}>Organisation</button><span aria-hidden="true">/</span><span>{project?.name || app.route.project}</span></div>
<ScreenHeader eyebrow="Projet" title={project?.name || "Projet introuvable"} description={`${groups.length} groupe${groups.length === 1 ? "" : "s"} de ressources`} actionLabel={canWrite ? "Créer un groupe de ressources" : ""} onaction={canWrite ? () => (createOpen = true) : undefined} actionDisabled={!project} />

<SectionTabs items={[{"id": "subscriptions", "label": "Souscriptions", "path": "/organization/subscriptions"}, {"id": "projects", "label": "Projets", "path": "/organization/projects"}]} active="projects" onselect={(path) => actions.navigate(path)} />

<section class="panel panel-pad">
  {#if !project}
    <EmptyState title="Projet introuvable" description="Revenez à la liste des projets."><button class="btn" onclick={() => actions.navigate("/organization/projects")}>Retour</button></EmptyState>
  {:else if !groups.length}
    <EmptyState title="Aucun groupe de ressources" description="Créez un groupe pour accueillir des ressources.">{#if canWrite}<button class="btn btn-primary" onclick={() => (createOpen = true)}>Créer un groupe de ressources</button>{/if}</EmptyState>
  {:else}
    <div class="table-wrap"><table class="table">
      <thead><tr><th>Nom</th><th>Ressources</th><th></th></tr></thead>
      <tbody>
        {#each groups as group}
          <tr>
            <td><strong>{group.name}</strong><div class="mono small muted">{group.uid}</div></td>
            <td>{resourcesFor(group)}</td>
            <td style="text-align:right"><div class="actions-row" style="justify-content:flex-end"><button class="btn btn-sm" onclick={() => actions.openResourcesFiltered(project.name, group.name)}>Voir les ressources</button>{#if canDelete}<button class="btn btn-danger btn-sm" onclick={() => actions.confirmDeleteResourceGroup(project, group)}>Supprimer</button>{/if}</div></td>
          </tr>
        {/each}
      </tbody>
    </table></div>
  {/if}
</section>

<Drawer open={createOpen} title="Créer un groupe de ressources" onclose={() => (createOpen = false)}>
  <div class="field"><label for="group-name">Nom</label><input id="group-name" class="input mono" bind:value={newName} placeholder="data" /></div>
  <div class="row"><button class="btn btn-primary" onclick={create} disabled={app.busy || !newName.trim() || !project}>Créer</button><button class="btn" onclick={() => (createOpen = false)}>Annuler</button></div>
</Drawer>
