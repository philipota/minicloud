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
  async function create() {
    if (!newName.trim()) return;
    const ok = await actions.createSubscription(newName.trim());
    if (ok) { newName = ""; createOpen = false; }
  }
</script>

<ScreenHeader eyebrow="Organisation" title="Souscriptions" description="Souscriptions du tenant et périmètre actif." actionLabel={canManage ? "Créer une souscription" : ""} onaction={canManage ? () => (createOpen = true) : undefined} />

<SectionTabs items={[{"id": "subscriptions", "label": "Souscriptions", "path": "/organization/subscriptions"}, {"id": "projects", "label": "Projets", "path": "/organization/projects"}]} active="subscriptions" onselect={(path) => actions.navigate(path)} />

<section class="panel panel-pad">
  {#if !app.subscriptions.length}
    <EmptyState title="Aucune souscription" description="Créez une souscription pour organiser les projets.">{#if canManage}<button class="btn btn-primary" onclick={() => (createOpen = true)}>Créer une souscription</button>{/if}</EmptyState>
  {:else}
    <div class="table-wrap"><table class="table">
      <thead><tr><th>Nom</th><th>Plan</th><th>État</th><th></th></tr></thead>
      <tbody>
        {#each app.subscriptions as sub}
          <tr>
            <td><strong>{sub.name}</strong><div class="mono small muted">{sub.uid}</div></td>
            <td>{sub.plan || "—"}</td>
            <td><span class="tag ok">{sub.state || "Active"}</span></td>
            <td style="text-align:right">
              <div class="actions-row" style="justify-content:flex-end">
                {#if app.subscription?.uid !== sub.uid}<button class="btn btn-sm" onclick={() => actions.switchSubscription(sub.uid)}>Activer</button>{/if}
                {#if canManage && sub.name !== "default"}<button class="btn btn-danger btn-sm" onclick={() => actions.confirmDeleteSubscription(sub)}>Supprimer</button>{/if}
              </div>
            </td>
          </tr>
        {/each}
      </tbody>
    </table></div>
  {/if}
</section>

<Drawer open={createOpen} title="Créer une souscription" onclose={() => (createOpen = false)}>
  <div class="field"><label for="sub-name">Nom</label><input id="sub-name" class="input mono" bind:value={newName} placeholder="prod" /></div>
  <div class="row"><button class="btn btn-primary" onclick={create} disabled={app.busy || !newName.trim()}>Créer</button><button class="btn" onclick={() => (createOpen = false)}>Annuler</button></div>
</Drawer>
