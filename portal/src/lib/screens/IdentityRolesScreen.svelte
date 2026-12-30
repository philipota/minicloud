<script lang="ts">
  import Drawer from "../components/Drawer.svelte";
  import ScreenHeader from "../components/ScreenHeader.svelte";
  import SectionTabs from "../components/SectionTabs.svelte";
  import Pagination from "../components/Pagination.svelte";
  import Tabs from "../components/Tabs.svelte";
  import FilterSelect from "../components/FilterSelect.svelte";
  let { ctrl }: { ctrl: any } = $props();
  const app = $derived(ctrl.app);
  const actions = $derived(ctrl.actions);
  const canManage = $derived(actions.can("rbacManage"));
  let tab = $state("assignments");
  let assignOpen = $state(false);
  let roleOpen = $state(false);
  let assign = $state({ principalUid: "", role: "reader", scopeType: "tenant", scopeUid: "" });
  let roleDraft = $state({ name: "", permissions: "resources/read" });
  let rolesPage = $state(1);
  const rolesPageSize = 10;
  // The role catalog /api/v1/roles is bounded (built-ins + tenant custom roles)
  // and not server-paginated; assignments are paginated by the API.
  const pagedRoles = $derived((app.roles || []).slice((rolesPage - 1) * rolesPageSize, rolesPage * rolesPageSize));
  $effect(() => {
    if (rolesPage > 1 && (rolesPage - 1) * rolesPageSize >= (app.roles || []).length) rolesPage = 1;
  });
  const tabs = [{ id: "assignments", label: "Attributions" }, { id: "roles", label: "Rôles" }];
  const principalOptions = $derived((app.principals || []).map((p: any) => ({
    value: p.uid,
    label: `${p.name || p.uid} · ${p.kind}`,
    keywords: `${p.uid || ""} ${p.kind || ""}`,
  })));
  const roleOptions = $derived((app.roles || []).map((role: any) => ({ value: role.name, label: role.name })));
  const scopeOptions = $derived.by(() => {
    if (assign.scopeType === "tenant") return [{ value: app.tenant?.uid || "", label: app.tenant?.name || "Tenant", keywords: app.tenant?.uid || "" }];
    if (assign.scopeType === "project") return (app.projects || []).map((p: any) => ({ value: p.uid, label: p.name, keywords: p.uid || "" }));
    if (assign.scopeType === "resource_group") return (app.allGroups || []).map((g: any) => ({ value: g.uid, label: `${g.project} / ${g.name}`, keywords: g.uid || "" }));
    if (assign.scopeType === "resource") return (app.tenantResources || []).map((r: any) => ({ value: r.uid, label: `${r.project} / ${r.name}`, keywords: r.uid || "" }));
    return [];
  });
  $effect(() => {
    if (assignOpen && (!assign.scopeUid || !scopeOptions.some((o: any) => o.value === assign.scopeUid))) {
      assign.scopeUid = scopeOptions[0]?.value || "";
    }
  });
  function openAssign() {
    assign = { principalUid: app.principals?.[0]?.uid || "", role: app.roles?.[0]?.name || "reader", scopeType: "tenant", scopeUid: app.tenant?.uid || "" };
    assignOpen = true;
  }
  function principalLabel(uid: string) {
    const found = (app.principals || []).find((p: any) => p.uid === uid);
    return found ? `${found.name || found.uid} · ${found.kind}` : uid;
  }
  async function submitAssign() {
    if (!assign.principalUid || !assign.role || !assign.scopeUid) return;
    const ok = await actions.createAssignment(assign);
    if (ok) assignOpen = false;
  }
  async function submitRole() {
    if (!roleDraft.name.trim()) return;
    const permissions = roleDraft.permissions.split(",").map((p) => p.trim()).filter(Boolean);
    const ok = await actions.createCustomRole(roleDraft.name.trim(), permissions);
    if (ok) { roleDraft = { name: "", permissions: "resources/read" }; roleOpen = false; }
  }
</script>

<ScreenHeader eyebrow="Identité & accès" title="Rôles & attributions" description="Droits RBAC MiniCloud et rôles personnalisés." actionLabel={canManage ? (tab === "assignments" ? "Attribuer un rôle" : "Créer un rôle personnalisé") : ""} onaction={canManage ? () => (tab === "assignments" ? openAssign() : (roleOpen = true)) : undefined} />

<SectionTabs items={[{"id": "identityUsers", "label": "Utilisateurs", "path": "/identity/users"}, {"id": "identityGroups", "label": "Groupes", "path": "/identity/groups"}, {"id": "identityApplications", "label": "Applications", "path": "/identity/applications"}, {"id": "identityRoles", "label": "Rôles & attributions", "path": "/identity/roles"}, {"id": "identityManagedIdentities", "label": "Identités managées", "path": "/identity/managed-identities"}]} active="identityRoles" onselect={(path) => actions.navigate(path)} />

<Tabs {tabs} active={tab} onselect={(id) => (tab = id)} />

{#if tab === "assignments"}
  <section class="panel panel-pad">
    {#if app.sectionLoading?.identityRoles}<p class="muted">Chargement des attributions…</p>{/if}
    {#if !app.assignments.length}<div class="empty">Aucune attribution RBAC.</div>
    {:else}
      <div class="table-wrap"><table class="table">
        <thead><tr><th>Bénéficiaire</th><th>Rôle</th><th>Portée</th><th></th></tr></thead>
        <tbody>
          {#each app.assignments as a}
            <tr>
              <td>{principalLabel(a.principalUid)}</td>
              <td><span class="tag">{a.role}</span></td>
              <td class="small">{a.scopeType} · <span class="mono">{a.scopeUid}</span></td>
              <td style="text-align:right">{#if canManage}<button class="btn btn-danger btn-sm" onclick={() => actions.confirmDeleteAssignment(a)}>Retirer</button>{/if}</td>
            </tr>
          {/each}
        </tbody>
      </table></div>
      <Pagination page={1} pageSize={app.assignmentsPage?.limit ?? 10} loaded={(app.assignments || []).length} total={app.assignmentsPage?.total ?? (app.assignments || []).length} hasMore={!!app.assignmentsPage?.hasMore} loading={!!app.sectionLoading?.identityRoles} label="attributions" onloadmore={() => actions.loadMoreAssignments()} />
    {/if}
  </section>
{:else}
  <section class="panel panel-pad">
    <div class="section-head"><h2>Rôles disponibles</h2>{#if canManage}<button class="btn btn-sm" onclick={() => (roleOpen = true)}>Créer un rôle personnalisé</button>{/if}</div>
    <div class="table-wrap"><table class="table">
      <thead><tr><th>Nom</th><th>Type</th><th>Permissions</th><th></th></tr></thead>
      <tbody>
        {#each pagedRoles as role}
          <tr>
            <td><strong>{role.name}</strong></td>
            <td><span class="tag">{role.builtIn ? "Intégré" : "Personnalisé"}</span></td>
            <td class="mono small">{(role.permissions || []).join(", ")}</td>
            <td style="text-align:right">{#if !role.builtIn && canManage}<button class="btn btn-danger btn-sm" onclick={() => actions.confirmDeleteRole(role)}>Supprimer</button>{/if}</td>
          </tr>
        {/each}
      </tbody>
    </table></div>
    <Pagination page={rolesPage} pageSize={rolesPageSize} total={(app.roles || []).length} label="rôles" onprev={() => (rolesPage = Math.max(1, rolesPage - 1))} onnext={() => (rolesPage += 1)} />
  </section>
{/if}

<Drawer open={assignOpen} title="Attribuer un rôle" onclose={() => (assignOpen = false)}>
  <div class="field"><label for="assign-principal">Bénéficiaire</label><FilterSelect id="assign-principal" ariaLabel="Bénéficiaire" placeholder="Sélectionner un bénéficiaire" bind:value={assign.principalUid} options={principalOptions} /></div>
  <div class="field"><label for="assign-role">Rôle</label><FilterSelect id="assign-role" ariaLabel="Rôle" placeholder="Sélectionner un rôle" bind:value={assign.role} options={roleOptions} /></div>
  <div class="field"><label for="assign-scope-type">Type de portée</label><select id="assign-scope-type" class="input" bind:value={assign.scopeType}><option value="tenant">Tenant</option><option value="project">Projet</option><option value="resource_group">Groupe de ressources</option><option value="resource">Ressource</option></select></div>
  <div class="field"><label for="assign-scope-uid">Portée</label><FilterSelect id="assign-scope-uid" ariaLabel="Portée" placeholder="Sélectionner une portée" bind:value={assign.scopeUid} options={scopeOptions} /></div>
  <div class="row"><button class="btn btn-primary" onclick={submitAssign} disabled={app.busy || !assign.principalUid || !assign.scopeUid}>Attribuer</button><button class="btn" onclick={() => (assignOpen = false)}>Annuler</button></div>
</Drawer>

<Drawer open={roleOpen} title="Créer un rôle personnalisé" onclose={() => (roleOpen = false)}>
  <div class="field"><label for="custom-role-name">Nom</label><input id="custom-role-name" class="input mono" bind:value={roleDraft.name} placeholder="catalog-reader" /></div>
  <div class="field"><label for="custom-role-perms">Permissions (séparées par des virgules)</label><input id="custom-role-perms" class="input mono" bind:value={roleDraft.permissions} placeholder="resources/read,quotas/read" /></div>
  <div class="row"><button class="btn btn-primary" onclick={submitRole} disabled={app.busy || !roleDraft.name.trim()}>Créer</button><button class="btn" onclick={() => (roleOpen = false)}>Annuler</button></div>
</Drawer>
