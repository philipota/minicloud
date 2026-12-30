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
  let createOpen = $state(false);
  let newGroup = $state("");
  let selectedGroup = $state<any>(null);
  let principalToAdd = $state("");
  const principalOptions = $derived((app.principals || []).map((principal: any) => ({
    value: principal.uid,
    label: `${principal.name || principal.uid} · ${principal.kind}`,
    keywords: `${principal.uid || ""} ${principal.kind || ""}`,
  })));
  const selectedMembers = $derived(selectedGroup ? (app.principalGroups.find((g: any) => g.uid === selectedGroup.uid)?.members || selectedGroup.members || []) : []);
  async function create() {
    if (!newGroup.trim()) return;
    const ok = await actions.createGroup(newGroup.trim());
    if (ok) { newGroup = ""; createOpen = false; }
  }
  async function addMember() {
    if (!selectedGroup || !principalToAdd) return;
    const ok = await actions.addGroupMember(selectedGroup.uid, principalToAdd);
    if (ok) principalToAdd = "";
  }
  function confirmRemoveMember(member: any) {
    if (!selectedGroup) return;
    const groupUid = selectedGroup.uid;
    const groupName = selectedGroup.name;
    actions.askConfirm("Retirer le membre", `Retirer ${member?.name || member?.uid} du groupe ${groupName} ?`, async () => { await actions.removeGroupMember(groupUid, member.uid); }, "Retirer");
  }
  function deleteGroup() {
    if (!selectedGroup) return;
    const uid = selectedGroup.uid;
    actions.confirmDeleteGroup(selectedGroup, () => { if (selectedGroup?.uid === uid) selectedGroup = null; });
  }
</script>

<ScreenHeader eyebrow="Identité & accès" title="Groupes" description="Groupes locaux MiniCloud et groupes de claims OIDC." actionLabel={canManage ? "Créer un groupe" : ""} onaction={canManage ? () => (createOpen = true) : undefined} />

<SectionTabs items={[{"id": "identityUsers", "label": "Utilisateurs", "path": "/identity/users"}, {"id": "identityGroups", "label": "Groupes", "path": "/identity/groups"}, {"id": "identityApplications", "label": "Applications", "path": "/identity/applications"}, {"id": "identityRoles", "label": "Rôles & attributions", "path": "/identity/roles"}, {"id": "identityManagedIdentities", "label": "Identités managées", "path": "/identity/managed-identities"}]} active="identityGroups" onselect={(path) => actions.navigate(path)} />

<section class="panel panel-pad">
  {#if app.sectionLoading?.identityGroups}<p class="muted">Chargement des groupes…</p>{/if}
  {#if !app.principalGroups.length}
    <EmptyState title="Aucun groupe" description="Créez un groupe local pour regrouper utilisateurs, services et identités managées.">{#if canManage}<button class="btn btn-primary" onclick={() => (createOpen = true)}>Créer un groupe</button>{/if}</EmptyState>
  {:else}
    <div class="table-wrap"><table class="table">
      <thead><tr><th>Nom</th><th>Membres</th><th>Source</th><th></th></tr></thead>
      <tbody>
        {#each app.principalGroups as group}
          <tr>
            <td><strong>{group.name}</strong><div class="mono small muted">{group.uid}</div></td>
            <td>{(group.members || []).length}</td>
            <td><span class="tag">{group.source === "mixed" ? "Local + claims" : "Local"}</span></td>
            <td style="text-align:right"><button class="btn btn-sm" onclick={() => { selectedGroup = { ...group }; principalToAdd = ""; }}>{canManage ? "Gérer" : "Voir"}</button></td>
          </tr>
        {/each}
      </tbody>
    </table></div>
    <Pagination page={1} pageSize={app.groupsPage?.limit ?? 10} loaded={(app.principalGroups || []).length} total={app.groupsPage?.total ?? (app.principalGroups || []).length} hasMore={!!app.groupsPage?.hasMore} loading={!!app.sectionLoading?.identityGroups} label="groupes" onloadmore={() => actions.loadMoreGroups()} />
  {/if}
</section>

<Drawer open={createOpen} title="Créer un groupe" onclose={() => (createOpen = false)}>
  <div class="field"><label for="group-name">Nom</label><input id="group-name" class="input mono" bind:value={newGroup} placeholder="Platform Admins" /></div>
  <p class="muted small">Le nom peut reprendre un nom de groupe LDAP/OIDC (lettres, chiffres, espaces, . _ @ -).</p>
  <div class="row"><button class="btn btn-primary" onclick={create} disabled={app.busy || !newGroup.trim()}>Créer</button><button class="btn" onclick={() => (createOpen = false)}>Annuler</button></div>
</Drawer>

<Drawer open={!!selectedGroup} title={`Groupe · ${selectedGroup?.name || ""}`} onclose={() => (selectedGroup = null)}>
  {#if selectedGroup}
    <p class="small muted">UID : <code class="mono">{selectedGroup.uid}</code></p>
    <h3>Membres</h3>
    {#if !selectedMembers.length}<p class="muted small">Aucun membre.</p>
    {:else}
      <div class="stack">
        {#each selectedMembers as member}
          <div class="row" style="justify-content:space-between;border-bottom:1px solid var(--border);padding-bottom:6px">
            <div><strong>{member.name || member.uid}</strong> <span class="tag">{member.kind}</span></div>
            {#if canManage}<button class="btn btn-danger btn-sm" onclick={() => confirmRemoveMember(member)}>Retirer</button>{/if}
          </div>
        {/each}
      </div>
    {/if}
    {#if canManage}
      <h3>Ajouter un membre</h3>
      <div class="field">
        <label for="group-member">Principal (utilisateur, groupe, service principal, identité managée)</label>
        <FilterSelect id="group-member" ariaLabel="Principal" placeholder="Sélectionner…" bind:value={principalToAdd} options={principalOptions} />
      </div>
      <div class="row"><button class="btn btn-primary" onclick={addMember} disabled={app.busy || !principalToAdd}>Ajouter</button></div>
      <hr style="border:0;border-top:1px solid var(--border);width:100%" />
      <div class="row"><button class="btn btn-danger" onclick={deleteGroup}>Supprimer le groupe</button></div>
    {/if}
  {/if}
</Drawer>
