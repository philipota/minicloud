<script lang="ts">
  import Drawer from "../components/Drawer.svelte";
  import ScreenHeader from "../components/ScreenHeader.svelte";
  import SectionTabs from "../components/SectionTabs.svelte";
  import EmptyState from "../components/EmptyState.svelte";
  import ErrorState from "../components/ErrorState.svelte";
  import FilterSelect from "../components/FilterSelect.svelte";
  import SecretReveal from "../components/SecretReveal.svelte";
  let { ctrl }: { ctrl: any } = $props();
  const app = $derived(ctrl.app);
  const actions = $derived(ctrl.actions);
  const canManage = $derived(actions.can("rbacManage"));
  let accessOpen = $state(false);
  let accessKind = $state("role");
  let roleName = $state("");
  let roleDescription = $state("");
  let mappingGroup = $state("");
  let mappingRole = $state("");
  const client = $derived(app.selectedApplication);
  const groupOptions = $derived.by(() => {
    const names = new Set<string>();
    for (const g of app.principalGroups || []) names.add(g.name);
    for (const u of app.localUsers || []) for (const g of u.groups || []) names.add(g);
    return Array.from(names).sort();
  });
  const applicationRoleOptions = $derived((app.applicationRoles || []).map((role: any) => ({ value: role.role, label: role.role, keywords: role.description || "" })));
  function openAccess(kind = "role") { accessKind = kind; roleName = ""; roleDescription = ""; mappingGroup = ""; mappingRole = app.applicationRoles?.[0]?.role || ""; accessOpen = true; }
  async function addAccess() {
    if (!client) return;
    let ok = false;
    if (accessKind === "role") {
      if (!roleName.trim()) return;
      ok = await actions.addApplicationRole(client.clientId, roleName.trim(), roleDescription.trim());
      if (ok) { roleName = ""; roleDescription = ""; accessOpen = false; }
    } else {
      if (!mappingGroup.trim() || !mappingRole) return;
      ok = await actions.addApplicationMapping(client.clientId, mappingGroup.trim(), mappingRole);
      if (ok) { mappingGroup = ""; accessOpen = false; }
    }
  }
  function deleteApp() {
    if (!client) return;
    actions.confirmDeleteApplication(client);
  }
</script>

<div class="crumbs"><button class="crumb" onclick={() => actions.navigate("/identity/applications")}>Identité & accès</button><span aria-hidden="true">/</span><span>{client?.name || app.route.clientId}</span></div>
{#if app.applicationLoading && !client}
  <div class="panel panel-pad">Chargement de l'application…</div>
{:else if !client && app.errorStatus === 403}
  <ErrorState message={`Accès refusé (403) : ${app.error}`} onretry={() => actions.loadApplication(app.route.clientId)} />
{:else if !client && app.error}
  <ErrorState message={app.error} onretry={() => actions.loadApplication(app.route.clientId)} />
{:else if !client}
  <EmptyState title="Application introuvable" description="Revenez à la liste des applications."><button class="btn" onclick={() => actions.navigate("/identity/applications")}>Retour</button></EmptyState>
{:else}
  <ScreenHeader eyebrow="Application OIDC" title={client.name} description={`clientId ${client.clientId} · ${client.public ? "public (PKCE)" : "confidentiel"}`} actionLabel={canManage ? "Ajouter un rôle ou un mapping" : ""} onaction={canManage ? () => openAccess("role") : undefined} />

<SectionTabs items={[{"id": "identityUsers", "label": "Utilisateurs", "path": "/identity/users"}, {"id": "identityGroups", "label": "Groupes", "path": "/identity/groups"}, {"id": "identityApplications", "label": "Applications", "path": "/identity/applications"}, {"id": "identityRoles", "label": "Rôles & attributions", "path": "/identity/roles"}, {"id": "identityManagedIdentities", "label": "Identités managées", "path": "/identity/managed-identities"}]} active="identityApplications" onselect={(path) => actions.navigate(path)} />
  {#if app.createdApplication?.clientId === client.clientId && app.createdApplication?.clientSecret}
    <div class="alert alert-ok small" role="status" style="margin-bottom:1rem">
      <SecretReveal value={app.createdApplication.clientSecret} label="Secret client affiché une seule fois" onhide={() => actions.dismissCreatedApplication()} />
    </div>
  {/if}

  <div class="grid cols-2">
    <section class="panel panel-pad">
      <div class="section-head"><h2>Rôles applicatifs</h2>{#if canManage}<button class="btn btn-sm" onclick={() => openAccess("role")}>Ajouter un rôle</button>{/if}</div>
      {#if !app.applicationRoles?.length}<div class="empty">Aucun rôle applicatif déclaré.</div>
      {:else}
        <div class="stack">
          {#each app.applicationRoles as role}
            <div class="row" style="justify-content:space-between;border-bottom:1px solid var(--border);padding-bottom:6px">
              <div><strong class="mono">{role.role}</strong>{#if role.description}<div class="small muted">{role.description}</div>{/if}</div>
              {#if canManage}<button class="btn btn-danger btn-sm" onclick={() => actions.confirmDeleteApplicationRole(client.clientId, role.role)}>Supprimer</button>{/if}
            </div>
          {/each}
        </div>
      {/if}
    </section>
    <section class="panel panel-pad">
      <div class="section-head"><h2>Mapping groupes → rôles</h2>{#if canManage}<button class="btn btn-sm" onclick={() => openAccess("mapping")}>Ajouter un mapping</button>{/if}</div>
      {#if !app.applicationMappings?.length}<div class="empty">Aucun mapping groupe → rôle.</div>
      {:else}
        <div class="stack">
          {#each app.applicationMappings as mapping}
            <div class="row" style="justify-content:space-between;border-bottom:1px solid var(--border);padding-bottom:6px">
              <div><strong>{mapping.group}</strong> <span class="muted">→</span> <code class="mono">{mapping.role}</code></div>
              {#if canManage}<button class="btn btn-danger btn-sm" onclick={() => actions.confirmDeleteApplicationMapping(client.clientId, mapping.group, mapping.role)}>Supprimer</button>{/if}
            </div>
          {/each}
        </div>
      {/if}
    </section>
  </div>

  <section class="panel panel-pad" style="margin-top:1rem">
    <details>
      <summary class="small muted">Configuration de l'application</summary>
      <div class="form-grid" style="margin-top:1rem">
        <dl class="kv">
          <dt>Client ID</dt><dd class="mono">{client.clientId}</dd>
          <dt>Service principal lié</dt><dd class="mono">{client.servicePrincipalId || "—"}</dd>
          <dt>Type</dt><dd>{client.public ? "Public · PKCE" : "Confidentiel"}</dd>
          <dt>Trusted</dt><dd>{client.trusted ? "Oui" : "Non"}</dd>
          <dt>Redirect URIs</dt><dd class="mono">{(client.redirectUris || []).join(", ") || "—"}</dd>
          <dt>Scopes</dt><dd class="mono">{(client.scopes || []).join(" ")}</dd>
        </dl>
        {#if canManage}
          <div class="row">
            {#if !client.public}<button class="btn" onclick={() => actions.askConfirm("Rotationner le secret client", `Générer un nouveau secret pour ${client.name} ? L'ancien secret ne sera plus valide.`, () => actions.rotateApplicationSecret(client), "Rotationner")}>Nouveau secret</button>{/if}
            {#if client.clientId !== "minicloud-portal" && client.clientId !== "minicloud-cli"}<button class="btn btn-danger" onclick={deleteApp}>Supprimer l'application</button>{/if}
          </div>
        {/if}
      </div>
    </details>
  </section>
{/if}

<Drawer open={accessOpen} title="Ajouter un rôle ou un mapping" onclose={() => (accessOpen = false)}>
  <div class="field">
    <label for="access-kind">Type</label>
    <select id="access-kind" class="input" bind:value={accessKind}>
      <option value="role">Rôle applicatif</option>
      <option value="mapping">Mapping groupe → rôle</option>
    </select>
  </div>
  {#if accessKind === "role"}
    <div class="field"><label for="role-name">Rôle</label><input id="role-name" class="input mono" bind:value={roleName} placeholder="admin" /></div>
    <div class="field"><label for="role-description">Description</label><input id="role-description" class="input" bind:value={roleDescription} /></div>
  {:else}
    <div class="field"><label for="mapping-group">Groupe (local ou claim OIDC)</label><input id="mapping-group" class="input mono" list="mapping-groups" bind:value={mappingGroup} /><datalist id="mapping-groups">{#each groupOptions as group}<option value={group}></option>{/each}</datalist></div>
    <div class="field"><label for="mapping-role">Rôle</label><FilterSelect id="mapping-role" ariaLabel="Rôle" placeholder="Sélectionner un rôle" bind:value={mappingRole} options={applicationRoleOptions} /></div>
  {/if}
  <div class="row"><button class="btn btn-primary" onclick={addAccess} disabled={app.busy || !client}>Ajouter</button><button class="btn" onclick={() => (accessOpen = false)}>Annuler</button></div>
</Drawer>
