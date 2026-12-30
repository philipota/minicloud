<script lang="ts">
  import Drawer from "../components/Drawer.svelte";
  import ScreenHeader from "../components/ScreenHeader.svelte";
  import SectionTabs from "../components/SectionTabs.svelte";
  import Pagination from "../components/Pagination.svelte";
  import EmptyState from "../components/EmptyState.svelte";
  import FilterSelect from "../components/FilterSelect.svelte";
  let { ctrl }: { ctrl: any } = $props();
  const app = $derived(ctrl.app);
  const actions = $derived(ctrl.actions);
  const canManage = $derived(actions.can("rbacManage"));
  let accessOpen = $state(false);
  let accessKind = $state("group");
  let managedId = $state("");
  let groupUid = $state("");
  let assignRole = $state("reader");
  let scopeType = $state("tenant");
  let scopeUid = $state("");
  const managedIdentityOptions = $derived((app.managedIdentities || []).map((mi: any) => ({
    value: mi.principalId,
    label: `${mi.resourceName} · ${mi.name || mi.principalId}`,
    keywords: `${mi.resourceName || ""} ${mi.name || ""} ${mi.principalId || ""} ${mi.resourceUid || ""}`,
  })));
  const groupOptions = $derived((app.principalGroups || []).map((g: any) => ({ value: g.uid, label: g.name, keywords: g.uid || "" })));
  const roleOptions = $derived((app.roles || []).map((role: any) => ({ value: role.name, label: role.name })));
  const scopeOptions = $derived.by(() => {
    if (scopeType === "tenant") return [{ value: app.tenant?.uid || "", label: app.tenant?.name || "Tenant", keywords: app.tenant?.uid || "" }];
    if (scopeType === "project") return (app.projects || []).map((p: any) => ({ value: p.uid, label: p.name, keywords: p.uid || "" }));
    if (scopeType === "resource_group") return (app.allGroups || []).map((g: any) => ({ value: g.uid, label: `${g.project} / ${g.name}`, keywords: g.uid || "" }));
    if (scopeType === "resource") return (app.tenantResources || []).map((r: any) => ({ value: r.uid, label: `${r.project} / ${r.name}`, keywords: r.uid || "" }));
    return [];
  });
  $effect(() => {
    if (accessOpen) {
      if (!managedId) managedId = app.managedIdentities?.[0]?.principalId || "";
      if (!groupUid) groupUid = app.principalGroups?.[0]?.uid || "";
      if (!scopeUid || !scopeOptions.some((o: any) => o.value === scopeUid)) scopeUid = scopeOptions[0]?.value || "";
    }
  });
  function openAccess(id = "") {
    managedId = id || app.managedIdentities?.[0]?.principalId || "";
    groupUid = app.principalGroups?.[0]?.uid || "";
    accessKind = "group";
    assignRole = app.roles?.[0]?.name || "reader";
    scopeType = "tenant";
    scopeUid = app.tenant?.uid || "";
    accessOpen = true;
  }
  function assignmentLabel(a: any) { return `${a.role} · ${a.scopeType}`; }
  async function addAccess() {
    if (!managedId) return;
    let ok = false;
    if (accessKind === "group") {
      if (!groupUid) return;
      ok = await actions.addManagedIdentityToGroup(managedId, groupUid);
    } else {
      if (!scopeUid) return;
      ok = await actions.addManagedIdentityRole(managedId, assignRole, scopeType, scopeUid);
    }
    if (ok) accessOpen = false;
  }
</script>

<ScreenHeader eyebrow="Identité & accès" title="Identités managées" description="Identités système des ressources, leurs groupes et droits directs." actionLabel={canManage ? "Ajouter un accès" : ""} onaction={canManage ? () => openAccess() : undefined} actionDisabled={!app.managedIdentities?.length} />

<SectionTabs items={[{"id": "identityUsers", "label": "Utilisateurs", "path": "/identity/users"}, {"id": "identityGroups", "label": "Groupes", "path": "/identity/groups"}, {"id": "identityApplications", "label": "Applications", "path": "/identity/applications"}, {"id": "identityRoles", "label": "Rôles & attributions", "path": "/identity/roles"}, {"id": "identityManagedIdentities", "label": "Identités managées", "path": "/identity/managed-identities"}]} active="identityManagedIdentities" onselect={(path) => actions.navigate(path)} />

<section class="panel panel-pad">
  {#if app.sectionLoading?.identityManagedIdentities}<p class="muted">Chargement des identités managées…</p>{/if}
  {#if !app.managedIdentities?.length}
    <EmptyState title="Aucune identité managée" description="Activez l'identité managée d'une ressource dans sa fiche, puis ajoutez-lui des accès ici." />
  {:else}
    <div class="table-wrap"><table class="table">
      <thead><tr><th>Ressource</th><th>Identité</th><th>Groupes</th><th>Attributions directes</th></tr></thead>
      <tbody>
        {#each app.managedIdentities as mi}
          <tr>
            <td><strong>{mi.resourceName || "—"}</strong><div class="mono small muted">{mi.resourceUid}</div></td>
            <td>{mi.name}<div class="mono small muted">{mi.principalId}</div></td>
            <td>{#if mi.groups?.length}{#each mi.groups as g}<span class="tag">{g}</span>{/each}{:else}<span class="muted small">—</span>{/if}</td>
            <td>{#if mi.roleAssignments?.length}{#each mi.roleAssignments as a}<div><span class="tag">{assignmentLabel(a)}</span></div>{/each}{:else}<span class="muted small">—</span>{/if}</td>
          </tr>
        {/each}
      </tbody>
    </table></div>
    <Pagination page={1} pageSize={app.managedIdentitiesPage?.limit ?? 10} loaded={(app.managedIdentities || []).length} total={app.managedIdentitiesPage?.total ?? (app.managedIdentities || []).length} hasMore={!!app.managedIdentitiesPage?.hasMore} loading={!!app.sectionLoading?.identityManagedIdentities} label="identités" onloadmore={() => actions.loadMoreManagedIdentities()} />
  {/if}
</section>

<Drawer open={accessOpen} title="Ajouter un accès à une identité managée" onclose={() => (accessOpen = false)}>
  <div class="field"><label for="mi-select">Identité managée</label><FilterSelect id="mi-select" ariaLabel="Identité managée" placeholder="Sélectionner…" bind:value={managedId} options={managedIdentityOptions} /></div>
  <div class="field"><label for="mi-access-kind">Type d'accès</label><select id="mi-access-kind" class="input" bind:value={accessKind}><option value="group">Membre d'un groupe</option><option value="role">Rôle RBAC direct</option></select></div>
  {#if accessKind === "group"}
    <div class="field"><label for="mi-group">Groupe</label><FilterSelect id="mi-group" ariaLabel="Groupe" placeholder="Sélectionner un groupe" bind:value={groupUid} options={groupOptions} /></div>
  {:else}
    <div class="field"><label for="mi-role">Rôle</label><FilterSelect id="mi-role" ariaLabel="Rôle" placeholder="Sélectionner un rôle" bind:value={assignRole} options={roleOptions} /></div>
    <div class="field"><label for="mi-scope-type">Type de portée</label><select id="mi-scope-type" class="input" bind:value={scopeType}><option value="tenant">Tenant</option><option value="project">Projet</option><option value="resource_group">Groupe de ressources</option><option value="resource">Ressource</option></select></div>
    <div class="field"><label for="mi-scope-uid">Portée</label><FilterSelect id="mi-scope-uid" ariaLabel="Portée" placeholder="Sélectionner une portée" bind:value={scopeUid} options={scopeOptions} /></div>
  {/if}
  <div class="row">{#if canManage}<button class="btn btn-primary" onclick={addAccess} disabled={app.busy || !managedId}>Ajouter l'accès</button>{/if}<button class="btn" onclick={() => (accessOpen = false)}>Annuler</button></div>
</Drawer>
