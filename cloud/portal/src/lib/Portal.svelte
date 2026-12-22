<script lang="ts">
  import { onMount } from "svelte";
  import { pushState, replaceState } from "$app/navigation";
  import { PortalApi } from "./portalApi";
  import { legacyRedirect, parseLocation, routeTitle, routeToPath, sectionForRoute, type Route } from "./portalRoutes";
  import Sidebar from "./components/Sidebar.svelte";
  import Topbar from "./components/Topbar.svelte";
  import PlaceholderScreen from "./components/PlaceholderScreen.svelte";

  let app = $state<any>({
    bearer: "", csrf: "", me: null, tenant: null,
    subscriptions: [], subscription: null, projects: [],
    catalog: [], platformServices: [], settings: {}, roles: [],
    servicePrincipals: [], localUsers: [], applications: [], principalGroups: [],
    principals: [], managedIdentities: [], assignments: [],
    tenantResources: [], allGroups: [],
    loading: true, busy: false, error: "", notice: "", loginError: "", loginNote: "",
    clientId: "", clientSecret: "",
    route: { name: "overview" } as Route,
    mobileNavOpen: false, globalQuery: "",
  });
  let api = new PortalApi({
    getToken: () => app.bearer,
    getCsrf: () => app.csrf,
    onUnauthorized: () => { app.bearer = ""; app.me = null; },
  });

  function setURL(path: string, replace = false) {
    if (typeof window === "undefined") return;
    if (window.location.pathname + window.location.search === path) return;
    if (replace) replaceState(path, {});
    else pushState(path, {});
  }

  function navigatePath(path: string) {
    setURL(path);
    void actions.applyLocation();
  }

  async function applyLocation() {
    if (typeof window === "undefined") return;
    const redirect = legacyRedirect(window.location.pathname, window.location.search);
    if (redirect) {
      replaceState(redirect, {});
      app.route = parseLocation(redirect.split("?")[0], redirect.includes("?") ? "?" + redirect.split("?")[1] : "");
      return;
    }
    app.route = parseLocation(window.location.pathname, window.location.search);
  }

  const actions = {
    async login() {
      app.loginError = ""; app.busy = true;
      try {
        const response = await fetch("/api/v1/auth/token", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ clientId: app.clientId, clientSecret: app.clientSecret }) });
        const data = await response.json();
        if (!response.ok) throw new Error(data?.error?.message || "Identifiants invalides");
        app.bearer = data.access_token || data.token;
        sessionStorage.setItem("minicloud_token", app.bearer);
        app.clientSecret = "";
        await actions.refreshAll();
      } catch (e: any) { app.loginError = e.message || String(e); }
      finally { app.busy = false; }
    },
    async logout() {
      if (!app.bearer && app.csrf) {
        try { await fetch("/auth/logout", { method: "POST", headers: { "Content-Type": "application/x-www-form-urlencoded" }, body: new URLSearchParams({ csrf: app.csrf }).toString() }); } catch { /* ignore */ }
      }
      app.bearer = ""; app.csrf = ""; app.me = null; app.tenant = null;
      sessionStorage.removeItem("minicloud_token");
      app.route = { name: "overview" };
      setURL("/");
    },
    async refreshAll() {
      app.loading = true; app.error = "";
      try {
        const meResponse = await fetch("/api/v1/me", { headers: app.bearer ? { Authorization: `Bearer ${app.bearer}` } : {} });
        if (!meResponse.ok) {
          if (app.bearer) { app.bearer = ""; sessionStorage.removeItem("minicloud_token"); }
          throw new Error("authentification requise");
        }
        app.me = await meResponse.json();
        app.csrf = app.me.csrfToken || "";
        const tenants = await api.get("/api/v1/tenants");
        app.tenant = (tenants.items || []).find((t: any) => t.uid === app.me.tenantUid) || tenants.items?.[0] || null;
        if (!app.tenant) throw new Error("Aucun tenant disponible");
        const t = encodeURIComponent(app.tenant.name);
        app.subscriptions = (await api.get(`/api/v1/tenants/${t}/subscriptions`)).items || [];
        if (!app.subscription || !app.subscriptions.some((s: any) => s.uid === app.subscription.uid)) {
          app.subscription = app.subscriptions.find((s: any) => s.name === "default") || app.subscriptions[0] || null;
        }
        app.projects = app.subscription ? (await api.get(`/api/v1/tenants/${t}/subscriptions/${encodeURIComponent(app.subscription.uid)}/projects`)).items || [] : [];
        app.platformServices = (await api.get("/api/v1/platform/services")).items || [];
        app.catalog = (await api.get("/api/v1/catalog")).items || [];
        app.settings = (await api.get("/api/v1/settings")).sections || {};
        app.roles = (await api.get("/api/v1/roles")).items || [];
        app.servicePrincipals = (await api.get(`/api/v1/tenants/${t}/servicePrincipals`)).items || [];
        app.localUsers = (await api.get(`/api/v1/tenants/${t}/directory/users`)).items || [];
        app.applications = (await api.get(`/api/v1/tenants/${t}/applications`)).items || [];
        app.principalGroups = (await api.get(`/api/v1/tenants/${t}/groups`)).items || [];
        app.principals = (await api.get(`/api/v1/tenants/${t}/directory/principals`)).items || [];
        app.managedIdentities = (await api.get(`/api/v1/tenants/${t}/managedIdentities`)).items || [];
        app.assignments = (await api.get(`/api/v1/tenants/${t}/roleAssignments`)).items || [];
        const params = new URLSearchParams();
        if (app.subscription) params.set("subscription", app.subscription.uid);
        app.tenantResources = (await api.get(`/api/v1/tenants/${t}/resources${params.toString() ? `?${params}` : ""}`)).items || [];
        app.allGroups = await Promise.all(app.projects.map(async (p: any) => {
          try {
            const out = await api.get(`/api/v1/tenants/${t}/projects/${encodeURIComponent(p.name)}/resourceGroups`);
            return (out.items || []).map((g: any) => ({ ...g, project: p.name, projectUid: p.uid }));
          } catch { return []; }
        })).then((lists: any[]) => lists.flat());
        await actions.applyLocation();
      } catch (e: any) { app.error = e.message || String(e); }
      finally { app.loading = false; }
    },
    async applyLocation() { await applyLocation(); },
    async switchSubscription(uid: string) {
      const next = app.subscriptions.find((s: any) => s.uid === uid);
      if (!next || app.subscription?.uid === uid) return;
      app.subscription = next;
      await actions.refreshAll();
    },
    submitGlobalSearch(query: string) {
      app.globalQuery = query;
      navigatePath(query.trim() ? `/resources?q=${encodeURIComponent(query.trim())}` : "/resources");
    },
    async copy(value: string, label: string) {
      try { await navigator.clipboard.writeText(value); app.notice = `${label} copié`; } catch { app.error = "Copie impossible dans ce navigateur"; }
    },
  };
  const ctrl = { app, actions, api };

  onMount(() => {
    app.bearer = sessionStorage.getItem("minicloud_token") || "";
    if (new URLSearchParams(window.location.search).get("auth") === "unconfigured") app.loginNote = "Aucun tenant n'est encore initialisé.";
    const onPop = () => { if (app.me) void actions.applyLocation().catch((e: any) => { app.error = e.message; }); };
    window.addEventListener("popstate", onPop);
    if (app.bearer) {
      void actions.refreshAll();
    } else {
      fetch("/api/v1/me").then(async (res) => { if (res.ok) await actions.refreshAll(); else app.loading = false; }).catch(() => { app.loading = false; });
    }
    return () => window.removeEventListener("popstate", onPop);
  });
</script>

{#if !app.bearer && !app.me}
  <main class="login-shell">
    <section class="login-card">
      <div class="brand"><span class="brand-dot">MC</span><span>MiniCloud</span></div>
      <div>
        <p class="eyebrow">Control plane</p>
        <h1>Connexion</h1>
        <p class="muted small">Utilisez MiniCloud Identity, un fournisseur OIDC fédéré ou un service principal.</p>
      </div>
      {#if app.loginNote}<div class="alert">{app.loginNote}</div>{/if}
      {#if app.loginError}<div class="alert alert-error" role="alert">{app.loginError}</div>{/if}
      <a class="btn btn-primary" href="/auth/login" data-sveltekit-reload>Se connecter avec MiniCloud Identity</a>
      <details>
        <summary>Connexion service principal</summary>
        <div style="display:grid;gap:.75rem;margin-top:.75rem">
          <div class="field"><label for="cid">Client ID</label><input id="cid" class="input mono" bind:value={app.clientId} autocomplete="username" /></div>
          <div class="field"><label for="csec">Client secret</label><input id="csec" class="input mono" type="password" bind:value={app.clientSecret} autocomplete="current-password" /></div>
          <button class="btn btn-primary" onclick={actions.login} disabled={app.busy || !app.clientId || !app.clientSecret}>{app.busy ? "Connexion…" : "Se connecter"}</button>
        </div>
      </details>
    </section>
  </main>
{:else}
  <div class="app">
    <Sidebar active={sectionForRoute(app.route.name)} open={app.mobileNavOpen} onnavigate={navigatePath} onclose={() => (app.mobileNavOpen = false)} />
    <main class="main">
      <Topbar title={routeTitle(app.route.name)} query={app.globalQuery} tenantName={app.tenant?.name} subscriptionName={app.subscription?.name} me={app.me}
        onsearch={(q) => actions.submitGlobalSearch(q)} onlogout={actions.logout} onmenu={() => (app.mobileNavOpen = !app.mobileNavOpen)} />
      {#if app.error}<div class="alert alert-error" role="alert" style="margin-bottom:1rem">{app.error}</div>{/if}
      {#if app.notice}<div class="alert alert-ok" role="status" style="margin-bottom:1rem">{app.notice}</div>{/if}
      {#if app.loading}
        <div class="panel panel-pad">Chargement…</div>
      {:else}
        <PlaceholderScreen title={routeTitle(app.route.name)} description={`Écran ${routeToPath(app.route)} en cours de migration.`} />
      {/if}
    </main>
  </div>
{/if}
