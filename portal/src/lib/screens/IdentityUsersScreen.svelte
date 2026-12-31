<script lang="ts">
  import Drawer from "../components/Drawer.svelte";
  import ScreenHeader from "../components/ScreenHeader.svelte";
  import SectionTabs from "../components/SectionTabs.svelte";
  import Pagination from "../components/Pagination.svelte";
  import EmptyState from "../components/EmptyState.svelte";
  let { ctrl }: { ctrl: any } = $props();
  const app = $derived(ctrl.app);
  const actions = $derived(ctrl.actions);
  const canManage = $derived(actions.can("rbacManage"));
  let createOpen = $state(false);
  let newUser = $state({ name: "", email: "", password: "", groups: "" });
  let selectedUser = $state<any>(null);
  let editUser = $state({ name: "", email: "", disabled: false });
  let resetPassword = $state("");
  function openUser(user: any) {
    selectedUser = user;
    editUser = { name: user.name || "", email: user.email || "", disabled: !!user.disabled };
    resetPassword = "";
  }
  async function create() {
    if (!newUser.name.trim() || !newUser.email.trim() || newUser.password.length < 8) return;
    const groups = newUser.groups.split(",").map((g) => g.trim()).filter(Boolean);
    const { password } = newUser;
    const ok = await actions.createUser({ name: newUser.name.trim(), email: newUser.email.trim(), password, groups });
    if (ok) { newUser = { name: "", email: "", password: "", groups: "" }; createOpen = false; }
  }
  async function saveUser() {
    if (!selectedUser) return;
    const ok = await actions.updateUser(selectedUser.uid, { name: editUser.name.trim(), email: editUser.email.trim(), disabled: editUser.disabled });
    if (ok) selectedUser = app.localUsers.find((u: any) => u.uid === selectedUser.uid) || selectedUser;
  }
  async function savePassword() {
    if (!selectedUser || resetPassword.length < 8) return;
    const ok = await actions.setUserPassword(selectedUser.uid, resetPassword);
    if (ok) resetPassword = "";
  }
  function deleteUser() {
    if (!selectedUser) return;
    actions.confirmDeleteUser(selectedUser, () => { selectedUser = null; });
  }
  function resetMFA() {
    if (!selectedUser) return;
    actions.confirmResetUserMFA(selectedUser, () => { selectedUser = app.localUsers.find((u: any) => u.uid === selectedUser.uid) || selectedUser; });
  }
  function closeCreate() {
    createOpen = false;
    newUser = { name: "", email: "", password: "", groups: "" };
  }
  function closeEdit() {
    selectedUser = null;
    editUser = { name: "", email: "", disabled: false };
    resetPassword = "";
  }
</script>

<ScreenHeader eyebrow="Identité & accès" title="Utilisateurs" description="Comptes locaux et fédérés de MiniCloud Identity." actionLabel={canManage ? "Créer un utilisateur" : ""} onaction={canManage ? () => (createOpen = true) : undefined} />

<SectionTabs items={[{"id": "identityUsers", "label": "Utilisateurs", "path": "/identity/users"}, {"id": "identityGroups", "label": "Groupes", "path": "/identity/groups"}, {"id": "identityApplications", "label": "Applications", "path": "/identity/applications"}, {"id": "identityRoles", "label": "Rôles & attributions", "path": "/identity/roles"}, {"id": "identityManagedIdentities", "label": "Identités managées", "path": "/identity/managed-identities"}]} active="identityUsers" onselect={(path) => actions.navigate(path)} />

<section class="panel panel-pad">
  {#if app.sectionLoading?.identityUsers}<p class="muted">Chargement des utilisateurs…</p>{/if}
  {#if !app.localUsers.length}
    <EmptyState title="Aucun utilisateur" description="Créez un compte local ou connectez un fournisseur OIDC fédéré.">{#if canManage}<button class="btn btn-primary" onclick={() => (createOpen = true)}>Créer un utilisateur</button>{/if}</EmptyState>
  {:else}
    <div class="table-wrap"><table class="table">
      <thead><tr><th>Utilisateur</th><th>Groupes</th><th>Type</th><th></th></tr></thead>
      <tbody>
        {#each app.localUsers as user}
          <tr>
            <td><strong>{user.name}</strong><div class="small muted">{user.email}</div></td>
            <td class="small">{(user.groups || []).join(", ") || "—"}</td>
            <td><span class="tag">{user.authSource === "local" ? "Local" : "Fédéré"}</span>{#if user.mfaEnabled}<span class="tag">MFA</span>{:else if user.mfaPending}<span class="tag">MFA en attente</span>{/if}{#if user.disabled}<span class="tag danger">Désactivé</span>{/if}</td>
            <td style="text-align:right"><button class="btn btn-sm" onclick={() => openUser(user)}>Gérer</button></td>
          </tr>
        {/each}
      </tbody>
    </table></div>
    <Pagination page={1} pageSize={app.usersPage?.limit ?? 10} loaded={(app.localUsers || []).length} total={app.usersPage?.total ?? (app.localUsers || []).length} hasMore={!!app.usersPage?.hasMore} loading={!!app.sectionLoading?.identityUsers} label="utilisateurs" onloadmore={() => actions.loadMoreUsers()} />
  {/if}
</section>

<Drawer open={createOpen} title="Créer un utilisateur" onclose={closeCreate}>
  <div class="field"><label for="user-name">Nom complet</label><input id="user-name" class="input" bind:value={newUser.name} /></div>
  <div class="field"><label for="user-email">Email</label><input id="user-email" class="input" type="email" bind:value={newUser.email} /></div>
  <div class="field"><label for="user-password">Mot de passe (8 caractères minimum)</label><input id="user-password" class="input" type="password" bind:value={newUser.password} autocomplete="new-password" /></div>
  <div class="field"><label for="user-groups">Groupes (séparés par des virgules)</label><input id="user-groups" class="input mono" bind:value={newUser.groups} placeholder="admins,devs" /></div>
  <div class="row"><button class="btn btn-primary" onclick={create} disabled={app.busy || !newUser.name.trim() || !newUser.email.trim() || newUser.password.length < 8}>Créer l'utilisateur</button><button class="btn" onclick={closeCreate}>Annuler</button></div>
</Drawer>

<Drawer open={!!selectedUser} title={`Utilisateur · ${selectedUser?.name || ""}`} onclose={closeEdit}>
  {#if selectedUser}
    <div class="field"><label for="edit-user-name">Nom</label><input id="edit-user-name" class="input" bind:value={editUser.name} /></div>
    <div class="field"><label for="edit-user-email">Email</label><input id="edit-user-email" class="input" type="email" bind:value={editUser.email} /></div>
    <label class="row small"><input type="checkbox" bind:checked={editUser.disabled} /> Compte désactivé</label>
    <div class="small muted">Subject / sub OIDC : <code class="mono">{selectedUser.subject || "—"}</code></div>
    {#if canManage}<div class="row"><button class="btn btn-primary" onclick={saveUser} disabled={app.busy}>Enregistrer</button></div>{/if}
    <hr style="border:0;border-top:1px solid var(--border);width:100%" />
    <h3>Groupes</h3>
    <p class="small">{(selectedUser.groups || []).join(", ") || "Aucun groupe"} {#if selectedUser.localGroups?.length}<span class="muted">(locaux : {selectedUser.localGroups.join(", ")})</span>{/if}</p>
    {#if canManage}
      {#if selectedUser.mfaEnabled || selectedUser.mfaPending}<h3>Authentification multifacteur</h3>
      <p class="small">MFA active · {selectedUser.recoveryCodesRemaining || 0} code(s) de récupération restant(s).</p>
      <div class="row"><button class="btn btn-danger" onclick={resetMFA}>Réinitialiser la MFA</button></div>{/if}
      <h3>Réinitialiser le mot de passe</h3>
      <div class="field"><label for="reset-user-password">Nouveau mot de passe</label><input id="reset-user-password" class="input" type="password" bind:value={resetPassword} autocomplete="new-password" /></div>
      <div class="row"><button class="btn" onclick={savePassword} disabled={app.busy || resetPassword.length < 8}>Mettre à jour le mot de passe</button></div>
      <hr style="border:0;border-top:1px solid var(--border);width:100%" />
      <div class="row"><button class="btn btn-danger" onclick={deleteUser}>Supprimer l'utilisateur</button></div>
    {/if}
  {/if}
</Drawer>
