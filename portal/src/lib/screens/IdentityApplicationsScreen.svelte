<script lang="ts">
  import Drawer from "../components/Drawer.svelte";
  import ScreenHeader from "../components/ScreenHeader.svelte";
  import Pagination from "../components/Pagination.svelte";
  import EmptyState from "../components/EmptyState.svelte";
  let { ctrl }: { ctrl: any } = $props();
  const app = $derived(ctrl.app);
  const actions = $derived(ctrl.actions);
  const canManage = $derived(actions.can("rbacManage"));
  let createOpen = $state(false);
  let appsPage = $state(1);
  const appsPageSize = 10;
  const pagedApps = $derived((app.applications || []).slice((appsPage - 1) * appsPageSize, appsPage * appsPageSize));
  $effect(() => {
    if (appsPage > 1 && (appsPage - 1) * appsPageSize >= (app.applications || []).length) appsPage = 1;
  });
  let newApp = $state({ name: "", public: true, redirects: "", scopes: "openid profile email groups offline_access api://minicloud/resources.read" });
  async function create() {
    if (!newApp.name.trim() || !newApp.redirects.trim()) return;
    const ok = await actions.createApplication({
      name: newApp.name.trim(),
      public: newApp.public,
      redirectUris: newApp.redirects.split(/[,\n]/).map((v) => v.trim()).filter(Boolean),
      scopes: newApp.scopes.split(/[,\s]+/).map((v) => v.trim()).filter(Boolean),
    });
    if (ok) { newApp = { name: "", public: true, redirects: "", scopes: "openid profile email groups offline_access api://minicloud/resources.read" }; createOpen = false; }
  }
</script>

<ScreenHeader eyebrow="Identité & accès" title="Applications" description="Applications OIDC autorisées par MiniCloud Identity." actionLabel={canManage ? "Enregistrer une application" : ""} onaction={canManage ? () => (createOpen = true) : undefined} />

{#if app.createdApplication}
  <div class="alert alert-ok small" role="status" style="margin-bottom:1rem">
    <strong>{app.createdApplication.name}</strong> · clientId <code class="mono">{app.createdApplication.clientId}</code>
    {#if app.createdApplication.clientSecret}<div>Secret client affiché une seule fois : <code class="mono">{app.createdApplication.clientSecret}</code></div>{/if}
    <button class="btn btn-sm" style="margin-left:.5rem" onclick={() => actions.dismissCreatedApplication()}>Masquer</button>
  </div>
{/if}

<section class="panel panel-pad">
  {#if app.sectionLoading?.identityApplications}<p class="muted">Chargement des applications…</p>{/if}
  {#if !app.applications.length}
    <EmptyState title="Aucune application" description="Enregistrez une application pour utiliser MiniCloud Identity.">{#if canManage}<button class="btn btn-primary" onclick={() => (createOpen = true)}>Enregistrer une application</button>{/if}</EmptyState>
  {:else}
    <div class="table-wrap"><table class="table">
      <thead><tr><th>Application</th><th>Type</th><th>Redirect URIs</th><th>Scopes</th></tr></thead>
      <tbody>
        {#each pagedApps as client}
          <tr class="clickable" onclick={() => actions.openApplication(client.clientId)}>
            <td><button class="clickable-link" onclick={(e) => { e.stopPropagation(); actions.openApplication(client.clientId); }}>{client.name}</button><div class="mono small muted">{client.clientId}</div></td>
            <td><span class="tag">{client.public ? "Public · PKCE" : "Confidentiel"}</span>{#if client.trusted}<span class="tag ok">Interne</span>{/if}</td>
            <td class="mono small">{(client.redirectUris || []).join(", ")}</td>
            <td class="small">{(client.scopes || []).join(" ")}</td>
          </tr>
        {/each}
      </tbody>
    </table></div>
    <Pagination page={appsPage} pageSize={appsPageSize} total={(app.applications || []).length} label="applications" onprev={() => (appsPage = Math.max(1, appsPage - 1))} onnext={() => (appsPage += 1)} />
  {/if}
</section>

<Drawer open={createOpen} title="Enregistrer une application" onclose={() => (createOpen = false)}>
  <div class="field"><label for="app-name">Nom</label><input id="app-name" class="input" bind:value={newApp.name} placeholder="mon-application" /></div>
  <label class="row small"><input type="checkbox" bind:checked={newApp.public} /> Client public (PKCE obligatoire, sans secret)</label>
  <div class="field"><label for="app-redirects">Redirect URIs (virgules ou retours à la ligne)</label><textarea id="app-redirects" class="input mono" bind:value={newApp.redirects} placeholder="https://app.exemple.test/callback"></textarea></div>
  <div class="field"><label for="app-scopes">Scopes autorisés</label><input id="app-scopes" class="input mono" bind:value={newApp.scopes} /></div>
  <div class="row"><button class="btn btn-primary" onclick={create} disabled={app.busy || !newApp.name.trim() || !newApp.redirects.trim()}>Enregistrer</button><button class="btn" onclick={() => (createOpen = false)}>Annuler</button></div>
</Drawer>
