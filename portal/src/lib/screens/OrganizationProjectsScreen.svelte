<script lang="ts">
  import Drawer from "../components/Drawer.svelte";
  import ScreenHeader from "../components/ScreenHeader.svelte";
  import SectionTabs from "../components/SectionTabs.svelte";
  import EmptyState from "../components/EmptyState.svelte";
  let { ctrl }: { ctrl: any } = $props();
  const app = $derived(ctrl.app);
  const actions = $derived(ctrl.actions);
  const canManage = $derived(actions.can("projectsManage"));
  let createOpen = $state(false);
  let newName = $state("");
  function groupsFor(project: any) { return (app.allGroups || []).filter((g: any) => g.projectUid === project.uid || g.project === project.name).length; }
  function resourcesFor(project: any) { return (app.tenantResources || []).filter((r: any) => r.projectUid === project.uid || r.project === project.name).length; }
  async function create() {
    if (!newName.trim()) return;
    const ok = await actions.createProject(newName.trim());
    if (ok) { newName = ""; createOpen = false; }
  }
</script>

<ScreenHeader eyebrow={`Organisation · ${app.subscription?.name || ""}`} title="Projets" description="Projets de la souscription active." actionLabel={canManage ? "Créer un projet" : ""} onaction={canManage ? () => (createOpen = true) : undefined} />

<SectionTabs items={[{"id": "subscriptions", "label": "Souscriptions", "path": "/organization/subscriptions"}, {"id": "projects", "label": "Projets", "path": "/organization/projects"}]} active="projects" onselect={(path) => actions.navigate(path)} />

<section class="panel panel-pad">
  {#if !app.projects.length}
    <EmptyState title="Aucun projet" description="Créez un projet pour regrouper les ressources.">{#if canManage}<button class="btn btn-primary" onclick={() => (createOpen = true)}>Créer un projet</button>{/if}</EmptyState>
  {:else}
    <div class="table-wrap"><table class="table">
      <thead><tr><th>Nom</th><th>Groupes</th><th>Ressources</th><th></th></tr></thead>
      <tbody>
        {#each app.projects as p}
          <tr>
            <td><button class="clickable-link" onclick={() => actions.openProject(p)}>{p.name}</button><div class="mono small muted">{p.uid}</div></td>
            <td>{groupsFor(p)}</td>
            <td>{resourcesFor(p)}</td>
            <td style="text-align:right">{#if canManage}<button class="btn btn-danger btn-sm" onclick={() => actions.confirmDeleteProject(p)}>Supprimer</button>{/if}</td>
          </tr>
        {/each}
      </tbody>
    </table></div>
  {/if}
</section>

<Drawer open={createOpen} title="Créer un projet" onclose={() => (createOpen = false)}>
  <div class="field"><label for="project-name">Nom</label><input id="project-name" class="input mono" bind:value={newName} placeholder="prod" /></div>
  <p class="muted small">Souscription : {app.subscription?.name || "—"}</p>
  <div class="row"><button class="btn btn-primary" onclick={create} disabled={app.busy || !newName.trim()}>Créer</button><button class="btn" onclick={() => (createOpen = false)}>Annuler</button></div>
</Drawer>
