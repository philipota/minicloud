<script lang="ts">
  import { onMount } from "svelte";

  type View = "overview" | "shell" | "catalog" | "settings" | "identity" | "activity";
  let bearer = $state("");
  let csrf = $state("");
  let loginNote = $state("");
  let clientId = $state("");
  let clientSecret = $state("");
  let loginError = $state("");
  let loading = $state(true);
  let busy = $state(false);
  let error = $state("");
  let notice = $state("");
  let view = $state<View>("overview");
  let me = $state<any>(null);
  let tenant = $state<any>(null);
  let projects = $state<any[]>([]);
  let project = $state("");
  let groups = $state<any[]>([]);
  let group = $state("");
  let resources = $state<any[]>([]);
  let catalog = $state<any[]>([]);
  let settings = $state<Record<string, any>>({});
  let section = $state("identity");
  let sectionDoc = $state<any>(null);
  let sectionText = $state("{}");
  let servicePrincipals = $state<any[]>([]);
  let principalGroups = $state<any[]>([]);
  let newGroupName = $state("");
  let newRoleName = $state("");
  let newRolePerms = $state("resources/read");
  let assignments = $state<any[]>([]);
  let roles = $state<any[]>([]);
  let operations = $state<any[]>([]);
  let audit = $state<any[]>([]);
  let newProject = $state("");
  let newGroup = $state("");
  let newSP = $state("");
  let createdSecret = $state<any>(null);
  let identityNotice = $state<any>(null);
  let newAssign = $state({ principalUid: "", role: "reader", scopeType: "tenant", scopeUid: "" });
  let resForm = $state({ provider: "db", type: "postgresql", name: "", plan: "small", spec: '{"storageGb":10}' });
  let reveal = $state<Record<string, string>>({});

  const selectedType = $derived(catalog.find((rt) => rt.provider === resForm.provider && rt.kind === resForm.type));
  const selectedPlans = $derived(selectedType?.plans ?? []);

  async function api(path: string, init: RequestInit = {}) {
    const headers = new Headers(init.headers || {});
    if (bearer) headers.set("Authorization", `Bearer ${bearer}`);
    const method = (init.method || "GET").toUpperCase();
    if (csrf && method !== "GET" && method !== "HEAD") headers.set("X-CSRF-Token", csrf);
    if (init.body && !headers.has("Content-Type")) headers.set("Content-Type", "application/json");
    const response = await fetch(path, { ...init, headers });
    if (response.status === 401) { logout(); throw new Error("Session expirée"); }
    const text = await response.text();
    let data: any = null;
    if (text) { try { data = JSON.parse(text); } catch { data = text; } }
    if (!response.ok) throw new Error(data?.error?.message || `Erreur HTTP ${response.status}`);
    return data;
  }

  async function login() {
    loginError = ""; busy = true;
    try {
      const response = await fetch("/api/v1/auth/token", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ clientId, clientSecret }) });
      const data = await response.json();
      if (!response.ok) throw new Error(data?.error?.message || "Identifiants invalides");
      bearer = data.access_token || data.token;
      sessionStorage.setItem("minicloud_token", bearer);
      clientSecret = "";
      await refreshAll();
    } catch (e: any) { loginError = e.message || String(e); }
    finally { busy = false; }
  }

  async function logout() {
    if (!bearer && csrf) {
      try { await fetch("/auth/logout", { method: "POST", headers: { "Content-Type": "application/x-www-form-urlencoded" }, body: new URLSearchParams({ csrf }).toString() }); } catch { /* ignore */ }
    }
    bearer = ""; csrf = ""; me = null; sessionStorage.removeItem("minicloud_token"); view = "overview";
  }

  async function refreshAll() {
    loading = true; error = "";
    try {
      const meHeaders: Record<string, string> = {};
      if (bearer) meHeaders.Authorization = `Bearer ${bearer}`;
      const meResponse = await fetch("/api/v1/me", { headers: meHeaders });
      if (!meResponse.ok) { if (bearer) { bearer = ""; sessionStorage.removeItem("minicloud_token"); } throw new Error("authentification requise"); }
      me = await meResponse.json();
      csrf = me.csrfToken || "";
      const tenants = await api("/api/v1/tenants");
      tenant = (tenants.items || []).find((t: any) => t.uid === me.tenantUid) || tenants.items?.[0] || null;
      if (!tenant) throw new Error("Aucun tenant disponible");
      projects = (await api(`/api/v1/tenants/${tenant.name}/projects`)).items || [];
      catalog = (await api("/api/v1/catalog")).items || [];
      settings = (await api("/api/v1/settings")).sections || {};
      roles = (await api("/api/v1/roles")).items || [];
      servicePrincipals = (await api(`/api/v1/tenants/${tenant.name}/servicePrincipals`)).items || [];
      principalGroups = (await api(`/api/v1/tenants/${tenant.name}/groups`)).items || [];
      assignments = (await api(`/api/v1/tenants/${tenant.name}/roleAssignments`)).items || [];
      if (!project && projects.length) project = projects[0].name;
      await loadProject();
      newAssign.scopeUid = tenant.uid;
    } catch (e: any) { error = e.message || String(e); }
    finally { loading = false; }
  }

  async function loadProject() {
    if (!tenant || !project) { groups = []; resources = []; return; }
    groups = (await api(`/api/v1/tenants/${tenant.name}/projects/${project}/resourceGroups`)).items || [];
    if (!group && groups.length) group = groups[0].name;
    if (group && !groups.some((g) => g.name === group)) group = groups[0]?.name || "";
    await loadGroup();
    operations = (await api(`/api/v1/tenants/${tenant.name}/projects/${project}/operations`)).items || [];
    audit = (await api(`/api/v1/tenants/${tenant.name}/projects/${project}/audit`)).items || [];
  }

  async function loadGroup() {
    if (!tenant || !project || !group) { resources = []; return; }
    resources = (await api(`/api/v1/tenants/${tenant.name}/projects/${project}/resourceGroups/${group}/resources`)).items || [];
  }

  async function createProject() {
    if (!newProject.trim()) return; busy = true; error = "";
    try { await api(`/api/v1/tenants/${tenant.name}/projects`, { method: "POST", body: JSON.stringify({ name: newProject.trim() }) }); newProject = ""; projects = (await api(`/api/v1/tenants/${tenant.name}/projects`)).items || []; project = projects[projects.length - 1]?.name || project; await loadProject(); }
    catch (e: any) { error = e.message; } finally { busy = false; }
  }
  async function deleteProject(name: string) {
    if (!confirm(`Supprimer le projet ${name} ?`)) return; busy = true; error = "";
    try { await api(`/api/v1/tenants/${tenant.name}/projects/${name}`, { method: "DELETE" }); projects = (await api(`/api/v1/tenants/${tenant.name}/projects`)).items || []; if (project === name) project = projects[0]?.name || ""; await loadProject(); }
    catch (e: any) { error = e.message; } finally { busy = false; }
  }
  async function createGroup() {
    if (!newGroup.trim() || !project) return; busy = true; error = "";
    try { await api(`/api/v1/tenants/${tenant.name}/projects/${project}/resourceGroups`, { method: "POST", body: JSON.stringify({ name: newGroup.trim() }) }); newGroup = ""; groups = (await api(`/api/v1/tenants/${tenant.name}/projects/${project}/resourceGroups`)).items || []; group = groups[groups.length - 1]?.name || group; await loadGroup(); }
    catch (e: any) { error = e.message; } finally { busy = false; }
  }
  async function deleteGroup(name: string) {
    if (!confirm(`Supprimer le resource group ${name} ?`)) return; busy = true; error = "";
    try { await api(`/api/v1/tenants/${tenant.name}/projects/${project}/resourceGroups/${name}`, { method: "DELETE" }); groups = (await api(`/api/v1/tenants/${tenant.name}/projects/${project}/resourceGroups`)).items || []; if (group === name) group = groups[0]?.name || ""; await loadGroup(); }
    catch (e: any) { error = e.message; } finally { busy = false; }
  }

  function resourcePath(r?: any) {
    const provider = r?.provider ?? resForm.provider, typ = r?.type ?? resForm.type, name = r?.name ?? resForm.name;
    return `/api/v1/tenants/${tenant.name}/projects/${project}/resourceGroups/${group}/providers/${provider}/${typ}/${name}`;
  }
  async function runOp(op: any) {
    if (op?.uid) await api(`/api/v1/operations/${op.uid}/run`, { method: "POST" });
  }
  async function createResource() {
    busy = true; error = ""; notice = "";
    try {
      const body = { plan: resForm.plan, spec: JSON.parse(resForm.spec) };
      const out = await api(resourcePath(), { method: "PUT", body: JSON.stringify(body) });
      await runOp(out.operation);
      notice = `Ressource ${resForm.name} réconciliée`;
      resForm.name = ""; await loadGroup(); await loadProject();
    } catch (e: any) { error = e.message; } finally { busy = false; }
  }
  async function actionResource(r: any, action: string, params?: any) {
    busy = true; error = ""; notice = "";
    try { await api(resourcePath(r) + `/actions/${action}`, { method: "POST", body: params ? JSON.stringify(params) : undefined }); notice = `${action} exécuté sur ${r.name}`; await loadGroup(); }
    catch (e: any) { error = e.message; } finally { busy = false; }
  }
  async function putVaultSecret(r: any) {
    const name = prompt("Nom du secret"); if (!name) return;
    const value = prompt("Valeur du secret"); if (!value) return;
    await actionResource(r, "put-secret", { name, value });
  }
  async function rotateVaultSecret(r: any, secret: string) {
    const value = prompt(`Nouvelle valeur pour ${secret}`); if (!value) return;
    await actionResource(r, "rotate-secret", { name: secret, value });
  }
  async function putDNSRecord(r: any) {
    const name = prompt("Nom (ex: www ou @)"); if (!name) return;
    const type = prompt("Type (A, AAAA, CNAME, TXT, MX, NS, SRV)", "A"); if (!type) return;
    const value = prompt("Valeur"); if (!value) return;
    await actionResource(r, "put-record", { name, type, value });
  }
  async function downloadTerraform(path: string, filename: string) {
    error = "";
    try {
      const headers: Record<string, string> = {};
      if (bearer) headers.Authorization = `Bearer ${bearer}`;
      const response = await fetch(path, { headers });
      if (!response.ok) throw new Error(`Export Terraform impossible (HTTP ${response.status})`);
      const blob = new Blob([await response.text()], { type: "text/plain" });
      const url = URL.createObjectURL(blob);
      const link = document.createElement("a"); link.href = url; link.download = filename; link.click(); URL.revokeObjectURL(url);
      notice = `Export Terraform ${filename}`;
    } catch (e: any) { error = e.message; }
  }
  async function enableIdentity(r: any) {
    busy = true; error = ""; notice = ""; identityNotice = null;
    try { const out = await api(resourcePath(r) + "/identity", { method: "PUT" }); identityNotice = out; notice = `Identité managée système active pour ${r.name}`; }
    catch (e: any) { error = e.message; } finally { busy = false; }
  }
  async function rotateSecret(r: any, secret: string) {
    busy = true; error = ""; notice = "";
    try { await api(resourcePath(r) + `/secrets/${secret}/rotate`, { method: "POST" }); notice = `Secret ${secret} rotationné pour ${r.name}`; }
    catch (e: any) { error = e.message; } finally { busy = false; }
  }
  async function revealSecret(r: any, secret: string) {
    error = "";
    try { const out = await api(resourcePath(r) + `/secrets/${secret}/reveal`, { method: "POST" }); reveal = { ...reveal, [r.uid + ":" + secret]: out.value }; }
    catch (e: any) { error = e.message; }
  }
  async function deleteResource(r: any) {
    if (!confirm(`Supprimer ${r.name} ?`)) return; busy = true; error = "";
    try { const op = await api(resourcePath(r), { method: "DELETE" }); await runOp(op); await loadGroup(); await loadProject(); }
    catch (e: any) { error = e.message; } finally { busy = false; }
  }

  async function loadSection(name: string) {
    section = name; sectionDoc = await api(`/api/v1/settings/${name}`); sectionText = JSON.stringify(sectionDoc.value, null, 2);
  }
  async function saveSection() {
    busy = true; error = ""; notice = "";
    try {
      const parsed = JSON.parse(sectionText);
      sectionDoc = await api(`/api/v1/settings/${section}`, { method: "PUT", headers: { "If-Match": `"${sectionDoc?.version ?? 0}"` }, body: JSON.stringify(parsed) });
      sectionText = JSON.stringify(sectionDoc.value, null, 2); notice = `Section ${section} enregistrée (v${sectionDoc.version})`;
    } catch (e: any) { error = e.message; } finally { busy = false; }
  }
  async function createSP() {
    if (!newSP.trim()) return; busy = true; error = ""; createdSecret = null;
    try { createdSecret = await api(`/api/v1/tenants/${tenant.name}/servicePrincipals`, { method: "POST", body: JSON.stringify({ name: newSP.trim() }) }); newSP = ""; servicePrincipals = (await api(`/api/v1/tenants/${tenant.name}/servicePrincipals`)).items || []; }
    catch (e: any) { error = e.message; } finally { busy = false; }
  }
  async function deleteSP(uid: string) {
    if (!confirm("Supprimer ce service principal ?")) return;
    try { await api(`/api/v1/tenants/${tenant.name}/servicePrincipals/${uid}`, { method: "DELETE" }); servicePrincipals = (await api(`/api/v1/tenants/${tenant.name}/servicePrincipals`)).items || []; }
    catch (e: any) { error = e.message; }
  }
  async function createPrincipalGroup() {
    if (!newGroupName.trim()) return; busy = true; error = "";
    try { await api(`/api/v1/tenants/${tenant.name}/groups`, { method: "POST", body: JSON.stringify({ name: newGroupName.trim() }) }); newGroupName = ""; principalGroups = (await api(`/api/v1/tenants/${tenant.name}/groups`)).items || []; }
    catch (e: any) { error = e.message; } finally { busy = false; }
  }
  async function deletePrincipalGroup(uid: string) {
    if (!confirm("Supprimer ce groupe ?")) return;
    try { await api(`/api/v1/tenants/${tenant.name}/groups/${uid}`, { method: "DELETE" }); principalGroups = (await api(`/api/v1/tenants/${tenant.name}/groups`)).items || []; }
    catch (e: any) { error = e.message; }
  }
  async function addGroupMember(uid: string) {
    const principalUid = prompt("UID du principal (utilisateur, service principal, identité managée)"); if (!principalUid) return;
    try { await api(`/api/v1/tenants/${tenant.name}/groups/${uid}/members`, { method: "POST", body: JSON.stringify({ principalUid }) }); principalGroups = (await api(`/api/v1/tenants/${tenant.name}/groups`)).items || []; }
    catch (e: any) { error = e.message; }
  }
  async function createCustomRole() {
    if (!newRoleName.trim()) return; busy = true; error = "";
    try {
      const permissions = newRolePerms.split(",").map((v) => v.trim()).filter(Boolean);
      await api("/api/v1/roles", { method: "POST", body: JSON.stringify({ name: newRoleName.trim(), permissions }) });
      newRoleName = ""; roles = (await api("/api/v1/roles")).items || []; notice = "Rôle personnalisé créé";
    } catch (e: any) { error = e.message; } finally { busy = false; }
  }
  async function deleteCustomRole(name: string) {
    if (!confirm(`Supprimer le rôle ${name} ?`)) return;
    try { await api(`/api/v1/roles/${name}`, { method: "DELETE" }); roles = (await api("/api/v1/roles")).items || []; }
    catch (e: any) { error = e.message; }
  }
  async function createAssignment() {
    busy = true; error = "";
    try {
      const out = await api(`/api/v1/tenants/${tenant.name}/roleAssignments`, { method: "POST", body: JSON.stringify({ principalUid: newAssign.principalUid, role: newAssign.role, scopeType: newAssign.scopeType, scopeUid: newAssign.scopeUid }) });
      notice = `Rôle ${out.role} attribué`; assignments = (await api(`/api/v1/tenants/${tenant.name}/roleAssignments`)).items || [];
    } catch (e: any) { error = e.message; } finally { busy = false; }
  }
  async function deleteAssignment(uid: string) {
    try { await api(`/api/v1/tenants/${tenant.name}/roleAssignments/${uid}`, { method: "DELETE" }); assignments = (await api(`/api/v1/tenants/${tenant.name}/roleAssignments`)).items || []; }
    catch (e: any) { error = e.message; }
  }

  onMount(() => {
    bearer = sessionStorage.getItem("minicloud_token") || "";
    if (new URLSearchParams(window.location.search).get("auth") === "unconfigured") loginNote = "OIDC n'est pas encore configuré via l'API/les réglages. Utilisez un service principal ou Configurez la section identity.";
    if (bearer) { void refreshAll(); return; }
    fetch("/api/v1/me").then(async (res) => { if (res.ok) { await refreshAll(); } else { loading = false; } }).catch(() => { loading = false; });
  });
  $effect(() => {
    if (project) void loadProject().catch((e: any) => { error = e.message; });
  });
</script>

{#if !bearer && !me}
  <main class="login-shell">
    <section class="login-card grid">
      <div class="brand"><span class="brand-dot">MC</span><span>Mini Cloud</span></div>
      <div>
        <p class="eyebrow">Control plane</p>
        <h1>Connexion administrateur</h1>
        <p class="muted small">Connectez-vous avec un service principal <span class="mono">owner</span> issu du bootstrap ou créé par l'API.</p>
      </div>
      {#if loginNote}<div class="alert">{loginNote}</div>{/if}
      {#if loginError}<div class="alert alert-error">{loginError}</div>{/if}
      <a class="btn btn-primary" href="/auth/login">Se connecter avec OIDC</a>
      <div class="muted small" style="text-align:center">— ou service principal —</div>
      <div class="field"><label for="cid">Client ID</label><input id="cid" class="input mono" bind:value={clientId} placeholder="0193f4c2-..." autocomplete="username" /></div>
      <div class="field"><label for="csec">Client secret</label><input id="csec" class="input mono" type="password" bind:value={clientSecret} autocomplete="current-password" /></div>
      <button class="btn btn-primary" onclick={login} disabled={busy || !clientId || !clientSecret}>{busy ? "Connexion…" : "Se connecter"}</button>
    </section>
  </main>
{:else}
  <div class="app">
    <aside class="sidebar">
      <div class="brand"><span class="brand-dot">MC</span><span>Mini Cloud</span></div>
      <nav class="nav" aria-label="Navigation">
        <button class={view === "overview" ? "active" : ""} onclick={() => { view = "overview"; }}>Vue d'ensemble</button>
        <button class={view === "shell" ? "active" : ""} onclick={() => { view = "shell"; }}>Ressources</button>
        <button class={view === "catalog" ? "active" : ""} onclick={() => { view = "catalog"; }}>Marketplace</button>
        <button class={view === "settings" ? "active" : ""} onclick={() => { view = "settings"; }}>Réglages</button>
        <button class={view === "identity" ? "active" : ""} onclick={() => { view = "identity"; }}>Identité & accès</button>
        <button class={view === "activity" ? "active" : ""} onclick={() => { view = "activity"; }}>Activité</button>
      </nav>
      <div class="panel small" style="margin-top:auto">
        <div class="mono" style="overflow-wrap:anywhere">{me?.name || me?.email || me?.uid || "administrateur"}</div>
        <div class="muted">{tenant?.name || "…"} · owner</div>
        <button class="btn btn-sm" style="margin-top:.6rem" onclick={() => logout()}>Déconnexion</button>
      </div>
    </aside>
    <main class="main">
      <div class="topline">
        <div>
          <p class="eyebrow">Console cloud</p>
          <h1>{view === "overview" ? "Vue d'ensemble" : view === "shell" ? "Ressources" : view === "catalog" ? "Marketplace" : view === "settings" ? "Réglages de la plateforme" : view === "identity" ? "Identité & accès" : "Activité & opérations"}</h1>
        </div>
        <div class="row">
          <button class="btn" onclick={() => downloadTerraform(`/api/v1/tenants/${tenant.name}/terraform`, `minicloud-tenant-${tenant.name}.tf`)}>Terraform tenant</button>
          <button class="btn" onclick={() => refreshAll()} disabled={busy || loading}>Rafraîchir</button>
        </div>
      </div>
      {#if error}<div class="alert alert-error" role="alert" style="margin-bottom:1rem">{error}</div>{/if}
      {#if notice}<div class="alert alert-ok" role="status" style="margin-bottom:1rem">{notice}</div>{/if}
      {#if identityNotice}
        <div class="alert alert-ok small" style="margin-bottom:1rem">
          <strong>Identité managée système</strong> · principalId <code class="mono">{identityNotice.principalId}</code> · clientId <code class="mono">{identityNotice.clientId}</code>
          {#if identityNotice.identityKey}<div>Clé de bootstrap locale (affichée une seule fois) : <code class="mono">{identityNotice.identityKey}</code> · endpoint <code class="mono">POST /api/v1/identity/token</code></div>{/if}
        </div>
      {/if}

      {#if view === "overview"}
        <div class="grid cols-3">
          <div class="panel"><div class="eyebrow">Tenant</div><div class="stat">{tenant?.name || "—"}</div><div class="muted small">Projets, ressources et quotas centralisés</div></div>
          <div class="panel"><div class="eyebrow">Projets</div><div class="stat">{projects.length}</div><div class="muted small">Groupes: {groups.length} · Ressources: {resources.length}</div></div>
          <div class="panel"><div class="eyebrow">Catalogue</div><div class="stat">{catalog.length}</div><div class="muted small">Services provisionnables via API, portail et OpenTofu</div></div>
        </div>
        <div class="grid cols-2" style="margin-top:1rem">
          <section class="panel panel-pad">
            <h2>Ressources récentes</h2>
            {#if !resources.length}<div class="empty">Aucune ressource dans ce groupe.</div>{:else}
              <table class="table"><thead><tr><th>Nom</th><th>Type</th><th>État</th></tr></thead><tbody>
                {#each resources.slice(0, 6) as r}<tr><td>{r.name}</td><td class="mono small">{r.provider}/{r.type}</td><td><span class="tag ok">{r.status?.provisioningState || "Pending"}</span></td></tr>{/each}
              </tbody></table>
            {/if}
          </section>
          <section class="panel panel-pad">
            <h2>Dernières opérations</h2>
            {#if !operations.length}<div class="empty">Aucune opération.</div>{:else}
              <table class="table"><thead><tr><th>Type</th><th>Statut</th><th>Cible</th></tr></thead><tbody>
                {#each operations.slice(0, 6) as op}<tr><td class="mono small">{op.kind}</td><td><span class="tag">{op.status}</span></td><td class="mono small">{op.targetId || op.targetUid}</td></tr>{/each}
              </tbody></table>
            {/if}
          </section>
        </div>
      {/if}

      {#if view === "shell"}
        <div class="grid cols-2">
          <section class="panel panel-pad">
            <h2>Projets</h2>
            <div class="row" style="margin-bottom:.75rem">
              <input class="input" style="max-width:220px" placeholder="nouveau-projet" bind:value={newProject} />
              <button class="btn btn-primary btn-sm" onclick={createProject} disabled={busy || !newProject}>Créer</button>
            </div>
            {#if !projects.length}<div class="empty">Aucun projet.</div>{:else}
              <table class="table"><tbody>
                {#each projects as p}
                  <tr><td><button class={`btn btn-sm ${project === p.name ? "btn-primary" : ""}`} onclick={() => { project = p.name; group = ""; }}>{p.name}</button></td><td class="mono small muted">{p.uid}</td><td style="text-align:right"><button class="btn btn-danger btn-sm" onclick={() => deleteProject(p.name)}>Supprimer</button></td></tr>
                {/each}
              </tbody></table>
            {/if}
          </section>
          <section class="panel panel-pad">
            <h2>Resource groups · {project || "—"}</h2>
            <div class="row" style="margin-bottom:.75rem">
              <input class="input" style="max-width:220px" placeholder="data" bind:value={newGroup} />
              <button class="btn btn-primary btn-sm" onclick={createGroup} disabled={busy || !newGroup || !project}>Créer</button>
            </div>
            {#if !groups.length}<div class="empty">Aucun resource group.</div>{:else}
              <table class="table"><tbody>
                {#each groups as g}
                  <tr><td><button class={`btn btn-sm ${group === g.name ? "btn-primary" : ""}`} onclick={() => { group = g.name; }}>{g.name}</button></td><td class="mono small muted">{g.uid}</td><td style="text-align:right"><button class="btn btn-danger btn-sm" onclick={() => deleteGroup(g.name)}>Supprimer</button></td></tr>
                {/each}
              </tbody></table>
            {/if}
          </section>
        </div>
        <section class="panel panel-pad" style="margin-top:1rem">
          <div class="row" style="justify-content:space-between">
            <h2>Ressources · {project || "—"} / {group || "—"}</h2>
            {#if project && group}<button class="btn btn-sm" onclick={() => downloadTerraform(`/api/v1/tenants/${tenant.name}/projects/${project}/resourceGroups/${group}/terraform`, `minicloud-rg-${project}-${group}.tf`)}>Terraform resource group</button>{/if}
          </div>
          {#if !resources.length}<div class="empty">Aucune ressource dans ce resource group.</div>{:else}
            <table class="table">
              <thead><tr><th>Nom</th><th>Type</th><th>Plan</th><th>État</th><th>Sorties</th><th></th></tr></thead>
              <tbody>
                {#each resources as r}
                  <tr>
                    <td><strong>{r.name}</strong><div class="mono small muted">{r.uid}</div></td>
                    <td class="mono small">{r.provider}/{r.type}</td>
                    <td>{r.plan}</td>
                    <td><span class="tag ok">{r.status?.provisioningState}</span> <span class="tag">{r.status?.health || "n/a"}</span></td>
                    <td class="mono small">
                      {#each Object.entries(r.outputs || {}) as [k, v]}<div>{k}: {String(v)}</div>{/each}
                      {#each Object.keys(r.secretRefs || {}) as secret}
                        <div class="row" style="margin-top:.25rem">
                          {#if reveal[r.uid + ":" + secret]}<code>{reveal[r.uid + ":" + secret]}</code>{:else}<button class="btn btn-sm" onclick={() => revealSecret(r, secret)}>Révéler {secret}</button>{/if}
                          {#if r.provider === "security"}
                            <button class="btn btn-sm" onclick={() => rotateVaultSecret(r, secret)}>Rotation</button>
                          {:else}
                            <button class="btn btn-sm" onclick={() => rotateSecret(r, secret)}>Rotation</button>
                          {/if}
                        </div>
                      {/each}
                    </td>
                    <td>
                      <div class="row">
                        <button class="btn btn-sm" onclick={() => actionResource(r, "restart")}>Restart</button>
                        {#if r.provider !== "security" && r.type !== "dns-zone"}<button class="btn btn-sm" onclick={() => actionResource(r, "backup")}>Backup</button><button class="btn btn-sm" onclick={() => actionResource(r, "restore")}>Restore</button>{/if}
                        {#if r.provider === "security"}
                          <button class="btn btn-sm" onclick={() => putVaultSecret(r)}>Ajouter secret</button>
                        {/if}
                        {#if r.provider === "network"}
                          <button class="btn btn-sm" onclick={() => putDNSRecord(r)}>Ajouter enregistrement</button>
                        {/if}
                        <button class="btn btn-sm" onclick={() => downloadTerraform(resourcePath(r) + "/terraform", `${r.name}.tf`)}>TF</button>
                        <button class="btn btn-sm" onclick={() => enableIdentity(r)}>MSI</button>
                        <button class="btn btn-danger btn-sm" onclick={() => deleteResource(r)}>Supprimer</button>
                      </div>
                    </td>
                  </tr>
                {/each}
              </tbody>
            </table>
          {/if}
          <div class="panel panel-pad" style="margin-top:1rem;background:var(--panel2)">
            <h3>Créer une ressource</h3>
            <div class="grid cols-3">
              <div class="field"><label for="rt">Type</label><select id="rt" class="input" bind:value={resForm.provider} onchange={() => { const first = catalog.find((rt) => rt.provider === resForm.provider); if (first) { resForm.type = first.kind; resForm.plan = first.plans?.[0]?.name || "small"; } }}>
                {#each [...new Set(catalog.map((rt) => rt.provider))] as provider}<option value={provider}>{provider}</option>{/each}
              </select></div>
              <div class="field"><label for="rkind">Service</label><select id="rkind" class="input" bind:value={resForm.type}>
                {#each catalog.filter((rt) => rt.provider === resForm.provider) as rt}<option value={rt.kind}>{rt.name} ({rt.kind})</option>{/each}
              </select></div>
              <div class="field"><label for="rplan">Plan</label><select id="rplan" class="input" bind:value={resForm.plan}>
                {#each selectedPlans as p}<option value={p.name}>{p.name} · {p.cpuMillicores}m CPU / {p.memoryMB} Mo / {p.storageGB} Go</option>{/each}
              </select></div>
              <div class="field"><label for="rname">Nom</label><input id="rname" class="input" bind:value={resForm.name} placeholder="orders" /></div>
              <div class="field" style="grid-column: span 2"><label for="spec">Spec JSON</label><input id="spec" class="input mono" bind:value={resForm.spec} /></div>
            </div>
            <button class="btn btn-primary" style="margin-top:.85rem" onclick={createResource} disabled={busy || !resForm.name || !group}>Provisionner via API</button>
          </div>
        </section>
      {/if}

      {#if view === "catalog"}
        <div class="grid cols-2">
          {#each catalog as rt}
            <article class="panel panel-pad">
              <div class="row" style="justify-content:space-between"><span class="eyebrow">{rt.provider}</span><span class="tag">{rt.kind}</span></div>
              <h2>{rt.name}</h2>
              <p class="muted small">Versions: {(rt.versions || []).join(", ")} · Actions: {(rt.actions || []).join(", ") || "—"}</p>
              <div class="row">
                {#each rt.plans || [] as p}<span class="tag">{p.name}: {p.cpuMillicores}m / {p.memoryMB} Mo / {p.storageGB} Go</span>{/each}
              </div>
              <button class="btn btn-sm" style="margin-top:.75rem" onclick={() => { resForm.provider = rt.provider; resForm.type = rt.kind; resForm.plan = rt.plans?.[0]?.name || "small"; view = "shell"; }}>Créer</button>
            </article>
          {/each}
        </div>
      {/if}

      {#if view === "settings"}
        <div class="grid cols-2">
          <section class="panel panel-pad">
            <h2>Sections</h2>
            <div class="nav">
              {#each Object.entries(settings) as [name, meta]}
                <button class={section === name ? "active" : ""} onclick={() => loadSection(name)}><strong>{name}</strong><div class="small muted">{meta.title || ""}</div></button>
              {/each}
            </div>
          </section>
          <section class="panel panel-pad">
            <div class="row" style="justify-content:space-between"><h2>{section}</h2><span class="tag">v{sectionDoc?.version ?? 0}</span></div>
            <p class="muted small">Les champs secrets sont en écriture seule et ne sont jamais relus par l'API.</p>
            <textarea class="input mono" style="min-height:260px" bind:value={sectionText} spellcheck="false"></textarea>
            <button class="btn btn-primary" style="margin-top:.75rem" onclick={saveSection} disabled={busy}>Enregistrer</button>
          </section>
        </div>
      {/if}

      {#if view === "identity"}
        <div class="grid cols-2">
          <section class="panel panel-pad">
            <h2>Groupes</h2>
            <div class="row" style="margin-bottom:.75rem"><input class="input" style="max-width:220px" placeholder="devs" bind:value={newGroupName} /><button class="btn btn-primary btn-sm" onclick={createPrincipalGroup} disabled={busy || !newGroupName}>Créer</button></div>
            {#if !principalGroups.length}<div class="empty">Aucun groupe.</div>{:else}
              <table class="table"><tbody>
                {#each principalGroups as g}
                  <tr><td><strong>{g.name}</strong><div class="mono small muted">{g.uid}</div><div class="small muted">Membres : {(g.members || []).map((m: any) => m.name || m.uid).join(", ") || "—"}</div></td><td style="text-align:right"><div class="row"><button class="btn btn-sm" onclick={() => addGroupMember(g.uid)}>Ajouter membre</button><button class="btn btn-danger btn-sm" onclick={() => deletePrincipalGroup(g.uid)}>Supprimer</button></div></td></tr>
                {/each}
              </tbody></table>
            {/if}
          </section>
          <section class="panel panel-pad">
            <h2>Rôles</h2>
            <p class="muted small">Rôles intégrés + rôles personnalisés (permissions séparées par des virgules).</p>
            <div class="row" style="margin-bottom:.75rem">
              <input class="input" style="max-width:170px" placeholder="mon-role" bind:value={newRoleName} />
              <input class="input" style="flex:1;min-width:180px" placeholder="resources/read,quotas/read" bind:value={newRolePerms} />
              <button class="btn btn-primary btn-sm" onclick={createCustomRole} disabled={busy || !newRoleName}>Créer</button>
            </div>
            <table class="table"><tbody>
              {#each roles as r}<tr><td><strong>{r.name}</strong> <span class="tag">{r.builtIn ? "intégré" : "personnalisé"}</span><div class="mono small muted">{(r.permissions || []).join(", ")}</div></td><td style="text-align:right">{#if !r.builtIn}<button class="btn btn-danger btn-sm" onclick={() => deleteCustomRole(r.name)}>Supprimer</button>{/if}</td></tr>{/each}
            </tbody></table>
          </section>
        </div>
        <div class="grid cols-2" style="margin-top:1rem">
          <section class="panel panel-pad">
            <h2>Service principals</h2>
            <div class="row" style="margin-bottom:.75rem"><input class="input" style="max-width:220px" placeholder="ci-runner" bind:value={newSP} /><button class="btn btn-primary btn-sm" onclick={createSP} disabled={busy || !newSP}>Créer</button></div>
            {#if createdSecret}<div class="alert alert-ok small">Secret affiché une seule fois : <code class="mono">clientId={createdSecret.clientId}</code> · <code class="mono">clientSecret={createdSecret.clientSecret}</code></div>{/if}
            <table class="table"><tbody>
              {#each servicePrincipals as sp}<tr><td>{sp.name}<div class="mono small muted">{sp.uid}</div></td><td style="text-align:right"><button class="btn btn-danger btn-sm" onclick={() => deleteSP(sp.uid)}>Supprimer</button></td></tr>{/each}
            </tbody></table>
          </section>
          <section class="panel panel-pad">
            <h2>Attributions RBAC</h2>
            <div class="grid cols-2" style="margin-bottom:.75rem">
              <div class="field"><label for="ap">Principal UID / groupe</label><input id="ap" class="input mono" bind:value={newAssign.principalUid} /></div>
              <div class="field"><label for="ar">Rôle</label><select id="ar" class="input" bind:value={newAssign.role}>{#each roles as r}<option value={r.name}>{r.name}</option>{/each}</select></div>
              <div class="field"><label for="ast">Scope</label><select id="ast" class="input" bind:value={newAssign.scopeType}><option value="tenant">tenant</option><option value="project">project</option><option value="resource_group">resource_group</option><option value="resource">resource</option></select></div>
              <div class="field"><label for="asu">Scope UID</label><input id="asu" class="input mono" bind:value={newAssign.scopeUid} /></div>
            </div>
            <button class="btn btn-primary btn-sm" onclick={createAssignment} disabled={busy || !newAssign.principalUid || !newAssign.scopeUid}>Attribuer</button>
            <table class="table" style="margin-top:.75rem"><tbody>
              {#each assignments as a}<tr><td>{a.role}<div class="mono small muted">{a.scopeType}:{a.scopeUid}</div></td><td class="mono small">{a.principalUid}</td><td style="text-align:right"><button class="btn btn-danger btn-sm" onclick={() => deleteAssignment(a.uid)}>Retirer</button></td></tr>{/each}
            </tbody></table>
          </section>
        </div>
      {/if}

      {#if view === "activity"}
        <div class="grid cols-2">
          <section class="panel panel-pad">
            <h2>Opérations</h2>
            {#if !operations.length}<div class="empty">Aucune opération.</div>{:else}
              <table class="table"><thead><tr><th>Type</th><th>Statut</th><th>Cible</th></tr></thead><tbody>
                {#each operations as op}<tr><td class="mono small">{op.kind}</td><td><span class="tag">{op.status}</span></td><td class="mono small">{op.targetId || op.targetUid}<div class="muted">{op.uid}</div></td></tr>{/each}
              </tbody></table>
            {/if}
          </section>
          <section class="panel panel-pad">
            <h2>Journal d'audit</h2>
            {#if !audit.length}<div class="empty">Aucun événement.</div>{:else}
              <table class="table"><thead><tr><th>Action</th><th>Résultat</th><th>Cible</th></tr></thead><tbody>
                {#each audit as ev}<tr><td class="mono small">{ev.action}</td><td><span class="tag">{ev.result}</span></td><td class="mono small">{ev.targetUid || ev.targetKind}</td></tr>{/each}
              </tbody></table>
            {/if}
          </section>
        </div>
      {/if}
    </main>
  </div>
{/if}
