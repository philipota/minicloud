<script lang="ts">
  import { onMount } from "svelte";
  import { pushState, replaceState } from "$app/navigation";
  import { PortalApi } from "./portalApi";
  import { normalizeWireGuardConfig, validateWireGuardConfig, wireGuardConfigFilename } from "./wireguard";
  import { legacyRedirect, parseLocation, routeTitle, routeToPath, sectionForRoute, type Route } from "./portalRoutes";
  import Sidebar from "./components/Sidebar.svelte";
  import Topbar from "./components/Topbar.svelte";
  import ConfirmDialog from "./components/ConfirmDialog.svelte";
  import PlaceholderScreen from "./components/PlaceholderScreen.svelte";
  import OverviewScreen from "./screens/OverviewScreen.svelte";
  import ResourcesScreen from "./screens/ResourcesScreen.svelte";
  import ResourceCreateScreen from "./screens/ResourceCreateScreen.svelte";
  import ResourceDetailScreen from "./screens/ResourceDetailScreen.svelte";
  import ArchitectureScreen from "./screens/ArchitectureScreen.svelte";
  import OrganizationSubscriptionsScreen from "./screens/OrganizationSubscriptionsScreen.svelte";
  import OrganizationProjectsScreen from "./screens/OrganizationProjectsScreen.svelte";
  import OrganizationProjectScreen from "./screens/OrganizationProjectScreen.svelte";
  import IdentityUsersScreen from "./screens/IdentityUsersScreen.svelte";
  import IdentityGroupsScreen from "./screens/IdentityGroupsScreen.svelte";
  import IdentityApplicationsScreen from "./screens/IdentityApplicationsScreen.svelte";
  import IdentityApplicationScreen from "./screens/IdentityApplicationScreen.svelte";
  import IdentityRolesScreen from "./screens/IdentityRolesScreen.svelte";
  import IdentityManagedIdentitiesScreen from "./screens/IdentityManagedIdentitiesScreen.svelte";
  import VaultScreen from "./screens/VaultScreen.svelte";
  import PlatformServicesScreen from "./screens/PlatformServicesScreen.svelte";
  import MessagingDNSScreen from "./screens/MessagingDNSScreen.svelte";
  import PlatformSettingsScreen from "./screens/PlatformSettingsScreen.svelte";
  import PlatformActivityScreen from "./screens/PlatformActivityScreen.svelte";
  import AccountScreen from "./screens/AccountScreen.svelte";
  import { passkeysSupported, prepareRequestOptions, credentialToJSON } from "./webauthn";

  function initialAppState() {
    return {
      bearer: "", csrf: "", me: null, tenant: null,
      subscriptions: [], subscription: null, projects: [],
      catalog: [], platformServices: [], sharedAccess: [], sharedMeetings: [], sharedAccounts: {}, sharedConfigs: {}, sharedPrincipalUid: "", createdMeeting: null, selectedMeeting: null, resyncResult: null, jobs: [], jobRuns: [], settings: {}, roles: [],
      messagingBrokerNamespace: "default", messagingBrokerQueues: [], messagingBrokerTopics: [], messagingBrokerSubscriptions: [], messagingBrokerMessages: [],
      dnsSubscription: "default", dnsGroup: "default", dnsZone: "", dnsZones: [], dnsRecords: [],
      platformHealth: null, pkiStatus: null, vpnPeers: [], vpnPeerConfig: null, dbstudio: null, dbstudioConnections: [],
      resourceCredentials: [], issuedCredential: null,
      servicePrincipals: [], localUsers: [], applications: [], principalGroups: [],
      principals: [], managedIdentities: [], assignments: [], vaultSets: [],
      tenantResources: [], allGroups: [], operations: [],
      loading: true, busy: false, error: "", errorStatus: 0, notice: "", loginError: "", loginNote: "",
      clientId: "", clientSecret: "",
      route: { name: "overview" } as Route,
      mobileNavOpen: false, globalQuery: "",
      resourceQuery: "", resourceResults: [], resourcesLoading: false,
      resourceTypeFilter: "", resourceStateFilter: "", resourceProjectFilter: "", resourceGroupFilter: "",
      selectedResource: null, selectedResourceUid: "", resourceLoading: false, resourceTab: "overview",
      resourceActivity: { operations: [], audit: [] }, activityLoading: false, reveal: {}, resourceIdentity: null, identityNotice: null,
      architecture: null, architectureLoading: false, architectureSelectedId: "", architectureMode: "logical",
      selectedApplication: null, applicationRoles: [], applicationMappings: [], createdApplication: null, applicationLoading: false,
      settingsSection: "identity", settingsDoc: null, settingsLoading: false,
      activityProject: "", activityTab: "operations", activityOperations: [], activityAudit: [], selectedOperation: null,
    };
  }
  let app = $state<any>(initialAppState());
  let confirmState = $state<any>({ open: false, title: "", message: "", confirmLabel: "Supprimer" });
  let confirmCallback: (() => Promise<void> | void) | null = null;

  function setError(e: any) {
    app.errorStatus = typeof e?.status === "number" ? e.status : 0;
    app.error = e?.message || String(e);
  }
  function clearError() {
    app.error = "";
    app.errorStatus = 0;
  }
  function resetConfirmState() {
    confirmCallback = null;
    confirmState = { open: false, title: "", message: "", confirmLabel: "Supprimer" };
  }
  function purgeSecrets() {
    app.reveal = {};
    app.issuedCredential = null;
    app.resourceCredentials = [];
    app.identityNotice = null;
    app.resourceIdentity = null;
    app.selectedResource = null;
    app.createdApplication = null;
    app.selectedMeeting = null;
    app.createdMeeting = null;
    app.vpnPeerConfig = null;
    app.selectedApplication = null;
    app.applicationRoles = [];
    app.applicationMappings = [];
    app.settingsDoc = null;
  }
  function resetSessionState(overrides: Record<string, any> = {}) {
    const fresh = { ...initialAppState(), loading: false, ...overrides };
    for (const key of Object.keys(app)) {
      if (!(key in fresh)) delete app[key];
    }
    Object.assign(app, fresh);
    resetConfirmState();
    try { sessionStorage.removeItem("minicloud_token"); } catch { /* stockage indisponible */ }
  }
  const api = new PortalApi({
    getToken: () => app.bearer,
    getCsrf: () => app.csrf,
    onUnauthorized: () => {
      resetSessionState({ loginNote: "Session expirée. Veuillez vous reconnecter." });
    },
  });
  const base = () => `/api/v1/tenants/${encodeURIComponent(app.tenant.name)}`;
  const sharedServiceIds = ["chat", "meet", "drive", "vpn"];

  async function waitForOperation(op: any) {
    const terminal = new Set(["Succeeded", "Failed", "Canceled", "Cancelled"]);
    const uid = op?.uid;
    if (!uid) return op;
    let current = op;
    let delay = 200;
    const deadline = Date.now() + 30 * 60 * 1000;
    while (!terminal.has(String(current?.status || ""))) {
      if (Date.now() > deadline) throw new Error(`Opération ${uid} non terminée (timeout)`);
      current = await api.get(`/api/v1/operations/${encodeURIComponent(uid)}`);
      if (terminal.has(String(current?.status || ""))) break;
      await new Promise((resolve) => setTimeout(resolve, delay));
      delay = Math.min(delay * 2, 2000);
    }
    return current;
  }

  function setURL(path: string, replace = false) {
    if (typeof window === "undefined") return;
    if (window.location.pathname + window.location.search === path) return;
    if (replace) replaceState(path, {});
    else pushState(path, {});
  }

  function navigatePath(path: string) {
    setURL(path);
    void actions.applyLocation(path);
  }

  function resourcePath(r: any) {
    return `${base()}/projects/${encodeURIComponent(r.project)}/resourceGroups/${encodeURIComponent(r.resourceGroup)}/providers/${r.provider}/${r.type}/${encodeURIComponent(r.name)}`;
  }

  function projectRef(p: any) { return p?.uid || p?.name || p; }

  async function reloadUsers() {
    const t = encodeURIComponent(app.tenant.name);
    app.localUsers = (await api.get(`/api/v1/tenants/${t}/directory/users`)).items || [];
    app.principals = (await api.get(`/api/v1/tenants/${t}/directory/principals`)).items || [];
  }
  async function reloadGroups() {
    const t = encodeURIComponent(app.tenant.name);
    app.principalGroups = (await api.get(`/api/v1/tenants/${t}/groups`)).items || [];
    app.principals = (await api.get(`/api/v1/tenants/${t}/directory/principals`)).items || [];
    app.managedIdentities = (await api.get(`/api/v1/tenants/${t}/managedIdentities`)).items || [];
    app.assignments = (await api.get(`/api/v1/tenants/${t}/roleAssignments`)).items || [];
  }
  async function loadSharedAccounts(encodedTenant: string) {
    const entries = await Promise.all(sharedServiceIds.map(async (serviceId) => {
      try {
        const out = await api.get(`/api/v1/tenants/${encodedTenant}/shared-services/${encodeURIComponent(serviceId)}/accounts`);
        return [serviceId, out?.items || []] as const;
      } catch { return [serviceId, []] as const; }
    }));
    return Object.fromEntries(entries);
  }
  async function reloadApplications() {
    const t = encodeURIComponent(app.tenant.name);
    app.applications = (await api.get(`/api/v1/tenants/${t}/applications`)).items || [];
  }
  async function reloadAssignments() {
    const t = encodeURIComponent(app.tenant.name);
    app.assignments = (await api.get(`/api/v1/tenants/${t}/roleAssignments`)).items || [];
    app.managedIdentities = (await api.get(`/api/v1/tenants/${t}/managedIdentities`)).items || [];
  }

  const actions = {
    navigate(path: string) { navigatePath(path); },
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
    async changePassword(currentPassword: string, newPassword: string) {
      clearError(); app.notice = "";
      try {
        await api.post("/api/v1/me/password", { currentPassword, newPassword });
        resetSessionState({ loginNote: "Mot de passe modifié. Reconnectez-vous avec votre nouveau mot de passe." });
        if (typeof window !== "undefined") replaceState("/", {});
        return true;
      } catch (e: any) { setError(e); throw e; }
    },
    async loginWithPasskey() {
      app.loginError = ""; app.busy = true;
      try {
        if (!passkeysSupported()) throw new Error("WebAuthn/passkeys n'est pas pris en charge par ce navigateur.");
        const begin = await fetch("/api/v1/auth/passkey/begin", { method: "POST", headers: { "Content-Type": "application/json" }, body: "{}" });
        const beginData = await begin.json();
        if (!begin.ok) throw new Error(beginData?.error?.message || "Défi passkey impossible");
        const publicKey = prepareRequestOptions(beginData.publicKey);
        const credential = await navigator.credentials.get({ publicKey });
        if (!credential) throw new Error("Aucune passkey sélectionnée");
        const finish = await fetch("/api/v1/auth/passkey/finish", {
          method: "POST", headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ flowToken: beginData.flowToken, credential: credentialToJSON(credential as PublicKeyCredential) }),
        });
        const finishData = await finish.json();
        if (!finish.ok) throw new Error(finishData?.error?.message || "Authentification passkey refusée");
        await actions.refreshAll();
      } catch (e: any) { app.loginError = e?.message || String(e); }
      finally { app.busy = false; }
    },
    async logout(note = "Déconnecté.") {
      clearError();
      app.notice = "";
      if (!app.bearer && app.csrf) {
        try {
          const response = await fetch("/auth/logout", { method: "POST", headers: { "Content-Type": "application/x-www-form-urlencoded" }, body: new URLSearchParams({ csrf: app.csrf }).toString() });
          if (!response.ok) throw new Error(`HTTP ${response.status}`);
        } catch (e: any) {
          setError(e);
          app.error = `Échec de la déconnexion : ${app.error}`;
          return;
        }
      }
      if (note === "Déconnecté.") resetSessionState({ loginNote: "Déconnecté." });
      else resetSessionState({ loginNote: note });
      if (typeof window !== "undefined") replaceState("/", {});
    },
    async refreshAll() {
      app.loading = true; clearError();
      try {
        const meResponse = await fetch("/api/v1/me", { headers: app.bearer ? { Authorization: `Bearer ${app.bearer}` } : {} });
        if (!meResponse.ok) {
          if (meResponse.status === 401) {
            resetSessionState({ loginNote: "Session expirée. Veuillez vous reconnecter." });
          }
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
        const safeItems = async (path: string) => {
          try { const out = await api.get(path); return out?.items || []; } catch { return []; }
        };
        app.platformServices = await safeItems("/api/v1/platform/services");
        try {
          const access = await api.get(`/api/v1/tenants/${t}/shared-services/access`);
          app.sharedAccess = access?.items || [];
          app.sharedPrincipalUid = access?.principalUid || "";
        } catch { app.sharedAccess = []; app.sharedPrincipalUid = ""; }
        app.sharedMeetings = await safeItems(`/api/v1/tenants/${t}/shared-services/meet/meetings`);
        app.sharedAccounts = await loadSharedAccounts(t);
        await actions.loadSharedConfigs();
        app.platformHealth = await api.get("/api/v1/health").catch(() => null);
        app.pkiStatus = await api.get("/api/v1/pki/status").catch(() => null);
        app.dbstudio = await api.get(`/api/v1/tenants/${t}/dbstudio/status`).catch(() => null);
        app.dbstudioConnections = [];
        if (app.dbstudio?.config?.enabled && (app.sharedAccess || []).some((a: any) => a.serviceId === "dbstudio" && a.canUse)) {
          try { app.dbstudioConnections = (await api.get(`/api/v1/tenants/${t}/dbstudio/connections`)).items || []; } catch { app.dbstudioConnections = []; }
        }
        app.vpnPeers = [];
        if (app.me?.kind === "user" && (app.sharedAccess || []).some((a: any) => a.serviceId === "vpn" && a.canConnect)) {
          try { app.vpnPeers = (await api.get(`/api/v1/tenants/${t}/shared-services/vpn/peers`)).items || []; } catch { app.vpnPeers = []; }
        }
        app.catalog = await safeItems("/api/v1/catalog");
        try { app.settings = (await api.get("/api/v1/settings")).sections || {}; } catch { app.settings = {}; }
        app.roles = await safeItems("/api/v1/roles");
        app.servicePrincipals = await safeItems(`/api/v1/tenants/${t}/servicePrincipals`);
        app.localUsers = await safeItems(`/api/v1/tenants/${t}/directory/users`);
        app.applications = await safeItems(`/api/v1/tenants/${t}/applications`);
        app.principalGroups = await safeItems(`/api/v1/tenants/${t}/groups`);
        app.principals = await safeItems(`/api/v1/tenants/${t}/directory/principals`);
        app.managedIdentities = await safeItems(`/api/v1/tenants/${t}/managedIdentities`);
        app.assignments = await safeItems(`/api/v1/tenants/${t}/roleAssignments`);
        app.vaultSets = await safeItems(`/api/v1/tenants/${t}/vault/sets`);
        await actions.refreshCollections();
        await actions.applyLocation();
      } catch (e: any) { setError(e); }
      finally { app.loading = false; }
    },
    async refreshSharedServices() {
      if (!app.tenant) return;
      const t = encodeURIComponent(app.tenant.name);
      try {
        const access = await api.get(`/api/v1/tenants/${t}/shared-services/access`);
        app.sharedAccess = access?.items || [];
        app.sharedPrincipalUid = access?.principalUid || "";
      } catch { app.sharedAccess = []; app.sharedPrincipalUid = ""; }
      try { app.sharedMeetings = (await api.get(`/api/v1/tenants/${t}/shared-services/meet/meetings`)).items || []; } catch { app.sharedMeetings = []; }
      app.sharedAccounts = await loadSharedAccounts(t);
      await actions.loadSharedConfigs();
      if (app.me?.kind === "user" && (app.sharedAccess || []).some((a: any) => a.serviceId === "vpn" && a.canConnect)) {
        try { app.vpnPeers = (await api.get(`/api/v1/tenants/${t}/shared-services/vpn/peers`)).items || []; } catch { app.vpnPeers = []; }
      } else {
        app.vpnPeers = [];
      }
    },
    async refreshVPNPeers() {
      if (!app.tenant) return;
      const t = encodeURIComponent(app.tenant.name);
      try { app.vpnPeers = (await api.get(`/api/v1/tenants/${t}/shared-services/vpn/peers`)).items || []; }
      catch (e: any) { app.vpnPeers = []; setError(e); }
    },
    async createVPNPeer(name: string, expiresAt = "") {
      if (!app.tenant) return null;
      app.busy = true; clearError(); app.notice = "";
      try {
        const t = encodeURIComponent(app.tenant.name);
        const body: Record<string, any> = {};
        if (name.trim()) body.name = name.trim();
        if (expiresAt.trim()) body.expiresAt = expiresAt.trim();
        const out = await api.post(`/api/v1/tenants/${t}/shared-services/vpn/peers`, body);
        app.vpnPeerConfig = out;
        app.notice = "Pair VPN créé : configuration affichée une seule fois dans cette vue";
        await actions.refreshVPNPeers();
        return out;
      } catch (e: any) { setError(e); return null; }
      finally { app.busy = false; }
    },
    async loadVPNPeerConfig(peerId: string) {
      if (!app.tenant) return null;
      clearError();
      try {
        const t = encodeURIComponent(app.tenant.name);
        const out = await api.get(`/api/v1/tenants/${t}/shared-services/vpn/peers/${encodeURIComponent(peerId)}/config`);
        app.vpnPeerConfig = out;
        return out;
      } catch (e: any) { app.vpnPeerConfig = null; setError(e); return null; }
    },
    async revokeVPNPeer(peerId: string) {
      if (!app.tenant) return;
      app.busy = true; clearError(); app.notice = "";
      try {
        const t = encodeURIComponent(app.tenant.name);
        await api.del(`/api/v1/tenants/${t}/shared-services/vpn/peers/${encodeURIComponent(peerId)}`);
        if (app.vpnPeerConfig?.id === peerId) app.vpnPeerConfig = null;
        app.notice = `Pair VPN ${peerId} révoqué`;
        await actions.refreshVPNPeers();
      } catch (e: any) { setError(e); }
      finally { app.busy = false; }
    },
    confirmRevokeVPNPeer(peer: any) {
      const label = peer?.name ? `${peer.name} (${peer.id})` : peer?.id;
      actions.askConfirm("Révoquer le pair VPN", `Révoquer l'accès WireGuard ${label} ? La clé privée ne sera plus valide.`, async () => { await actions.revokeVPNPeer(peer.id); }, "Révoquer");
    },
    clearVPNPeerConfig() { app.vpnPeerConfig = null; },
    async downloadVPNPeerConfig() {
      const peerConfig = app.vpnPeerConfig;
      if (!peerConfig?.config) {
        setError("Aucune configuration WireGuard à télécharger");
        return;
      }
      const invalid = validateWireGuardConfig(peerConfig.config);
      if (invalid) {
        setError(`Configuration WireGuard invalide : ${invalid}`);
        return;
      }
      const text = normalizeWireGuardConfig(peerConfig.config);
      const filename = wireGuardConfigFilename(peerConfig, app.tenant?.name || "");
      const url = URL.createObjectURL(new Blob([text], { type: "application/x-wireguard-profile;charset=utf-8" }));
      const link = document.createElement("a");
      link.href = url;
      link.download = filename;
      document.body.appendChild(link);
      link.click();
      link.remove();
      URL.revokeObjectURL(url);
      app.notice = `Configuration WireGuard ${filename} téléchargée`;
    },
    async createSharedMeeting(title: string) {
      if (!app.tenant) return null;
      app.busy = true;
      try {
        const t = encodeURIComponent(app.tenant.name);
        const meeting = await api.post(`/api/v1/tenants/${t}/shared-services/meet/meetings`, { title, lobby: true, expiresInMinutes: 60 });
        app.createdMeeting = meeting;
        app.notice = "Réunion MiniCloud Meet créée";
        await actions.refreshSharedServices();
        return meeting;
      } catch (e: any) { setError(e); return null; }
      finally { app.busy = false; }
    },
    async loadSharedMeeting(uid: string) {
      if (!app.tenant || !uid) return null;
      clearError();
      try {
        const t = encodeURIComponent(app.tenant.name);
        const meeting = await api.get(`/api/v1/tenants/${t}/shared-services/meet/meetings/${encodeURIComponent(uid)}`);
        app.selectedMeeting = meeting;
        return meeting;
      } catch (e: any) { app.selectedMeeting = null; setError(e); return null; }
    },
    async revokeSharedMeeting(uid: string) {
      if (!app.tenant || !uid) return;
      app.busy = true; clearError(); app.notice = "";
      try {
        const t = encodeURIComponent(app.tenant.name);
        await api.del(`/api/v1/tenants/${t}/shared-services/meet/meetings/${encodeURIComponent(uid)}`);
        if (app.selectedMeeting?.uid === uid) app.selectedMeeting = null;
        if (app.createdMeeting?.uid === uid) app.createdMeeting = null;
        app.notice = `Réunion ${uid} révoquée`;
        await actions.refreshSharedServices();
      } catch (e: any) { setError(e); }
      finally { app.busy = false; }
    },
    clearSelectedMeeting() { app.selectedMeeting = null; },
    confirmRevokeSharedMeeting(meeting: any) {
      const label = meeting?.title ? `${meeting.title} (${meeting.uid})` : meeting?.uid;
      actions.askConfirm("Révoquer la réunion", `Révoquer la réunion Meet ${label} ? Le lien invité et le JWT modérateur ne seront plus valides.`, async () => { await actions.revokeSharedMeeting(meeting?.uid); }, "Révoquer");
    },
    async loadSharedConfigs() {
      if (!app.tenant) return;
      const t = encodeURIComponent(app.tenant.name);
      try {
        const out = await api.get(`/api/v1/tenants/${t}/shared-services/config`);
        const configs: Record<string, any> = {};
        for (const item of out?.items || []) {
          if (item?.service) configs[item.service] = item;
        }
        for (const [serviceId, value] of Object.entries(out?.services || {})) {
          if (!configs[serviceId]) {
            configs[serviceId] = { service: serviceId, config: value, version: out?.version || 0, ...(value as any) };
          }
        }
        app.sharedConfigs = configs;
      } catch { app.sharedConfigs = {}; }
    },
    async saveSharedServiceConfig(service: string, payload: Record<string, any>) {
      if (!app.tenant || !service) return false;
      app.busy = true; clearError(); app.notice = "";
      try {
        const t = encodeURIComponent(app.tenant.name);
        const version = app.sharedConfigs?.[service]?.version || 0;
        const headers: Record<string, string> = version > 0 ? { "If-Match": `"${version}"` } : {};
        const out = await api.putHeaders(`/api/v1/tenants/${t}/shared-services/${encodeURIComponent(service)}/config`, payload, headers);
        app.sharedConfigs = { ...app.sharedConfigs, [service]: out };
        try { app.platformServices = (await api.get("/api/v1/platform/services"))?.items || app.platformServices; } catch { /* endpoints mis à jour au prochain chargement */ }
        app.notice = `Configuration ${service} enregistrée (v${out.version})`;
        return true;
      } catch (e: any) { setError(e); return false; }
      finally { app.busy = false; }
    },
    async resyncSharedService(service: string) {
      if (!app.tenant) return null;
      app.busy = true; clearError(); app.notice = "";
      try {
        const t = encodeURIComponent(app.tenant.name);
        const path = service === "all"
          ? `/api/v1/tenants/${t}/shared-services/resync`
          : `/api/v1/tenants/${t}/shared-services/${encodeURIComponent(service)}/accounts/resync`;
        const out = await api.post(path, {});
        app.resyncResult = out;
        app.notice = `Resynchronisation ${service} : ${out.status || "terminée"}`;
        await actions.refreshSharedServices();
        return out;
      } catch (e: any) { setError(e); return null; }
      finally { app.busy = false; }
    },
    async loadJobs() {
      try {
        const out = await api.get("/api/v1/jobs");
        app.jobs = out?.items || [];
        app.jobRuns = out?.runs || [];
      } catch {
        app.jobs = [];
        app.jobRuns = [];
      }
    },
    async triggerJob(jobName: string, scopeKey = "platform") {
      if (!jobName) return null;
      app.busy = true; clearError(); app.notice = "";
      try {
        const scope = scopeKey || "platform";
        const out = await api.post(`/api/v1/jobs/${encodeURIComponent(jobName)}/run`, { scopeKey: scope });
        app.notice = `Job ${jobName} déclenché (${out?.uid || "en file"})`;
        await actions.loadJobs();
        return out;
      } catch (e: any) { setError(e); return null; }
      finally { app.busy = false; }
    },
    async loadMessaging(service: "queues" | "topics") {
      clearError();
      try {
        const ns = encodeURIComponent(app.messagingBrokerNamespace || "default");
        const out = await api.get(`/api/v1/messaging/${ns}/${service}`);
        if (service === "queues") app.messagingBrokerQueues = out?.value || [];
        else app.messagingBrokerTopics = out?.value || [];
      } catch (e: any) { setError(e); }
    },
    async loadMessagingSubscriptions(topic: string) {
      clearError();
      try {
        const ns = encodeURIComponent(app.messagingBrokerNamespace || "default");
        const out = await api.get(`/api/v1/messaging/${ns}/topics/${encodeURIComponent(topic)}/subscriptions`);
        app.messagingBrokerSubscriptions = out?.value || [];
      } catch (e: any) { setError(e); }
    },
    async createMessagingQueue(name: string) {
      app.busy = true; clearError(); app.notice = "";
      try {
        const ns = encodeURIComponent(app.messagingBrokerNamespace || "default");
        await api.put(`/api/v1/messaging/${ns}/queues/${encodeURIComponent(name)}`, { status: "Active" });
        app.notice = `File ${name} enregistrée`;
        await actions.loadMessaging("queues");
        return true;
      } catch (e: any) { setError(e); return false; }
      finally { app.busy = false; }
    },
    async deleteMessagingQueue(name: string) {
      app.busy = true; clearError(); app.notice = "";
      try {
        const ns = encodeURIComponent(app.messagingBrokerNamespace || "default");
        await api.del(`/api/v1/messaging/${ns}/queues/${encodeURIComponent(name)}`);
        app.notice = `File ${name} supprimée`;
        await actions.loadMessaging("queues");
      } catch (e: any) { setError(e); }
      finally { app.busy = false; }
    },
    async createMessagingTopic(name: string) {
      app.busy = true; clearError(); app.notice = "";
      try {
        const ns = encodeURIComponent(app.messagingBrokerNamespace || "default");
        await api.put(`/api/v1/messaging/${ns}/topics/${encodeURIComponent(name)}`, { status: "Active" });
        app.notice = `Topic ${name} enregistré`;
        await actions.loadMessaging("topics");
        return true;
      } catch (e: any) { setError(e); return false; }
      finally { app.busy = false; }
    },
    async deleteMessagingTopic(name: string) {
      app.busy = true; clearError(); app.notice = "";
      try {
        const ns = encodeURIComponent(app.messagingBrokerNamespace || "default");
        await api.del(`/api/v1/messaging/${ns}/topics/${encodeURIComponent(name)}`);
        app.notice = `Topic ${name} supprimé`;
        await actions.loadMessaging("topics");
      } catch (e: any) { setError(e); }
      finally { app.busy = false; }
    },
    async createMessagingSubscription(topic: string, name: string) {
      app.busy = true; clearError(); app.notice = "";
      try {
        const ns = encodeURIComponent(app.messagingBrokerNamespace || "default");
        await api.put(`/api/v1/messaging/${ns}/topics/${encodeURIComponent(topic)}/subscriptions/${encodeURIComponent(name)}`, { status: "Active" });
        app.notice = `Subscription ${name} enregistrée`;
        await actions.loadMessagingSubscriptions(topic);
        return true;
      } catch (e: any) { setError(e); return false; }
      finally { app.busy = false; }
    },
    async loadDNSZones() {
      clearError();
      try {
        const sub = encodeURIComponent(app.dnsSubscription || "default");
        const grp = encodeURIComponent(app.dnsGroup || "default");
        const out = await api.get(`/api/v1/dns/zones/subscriptions/${sub}/resourceGroups/${grp}/providers/Microsoft.Network/dnsZones?api-version=2023-07-01`);
        app.dnsZones = out?.value || [];
      } catch (e: any) { setError(e); }
    },
    async createDNSZone(name: string) {
      app.busy = true; clearError(); app.notice = "";
      try {
        const sub = encodeURIComponent(app.dnsSubscription || "default");
        const grp = encodeURIComponent(app.dnsGroup || "default");
        await api.put(`/api/v1/dns/zones/subscriptions/${sub}/resourceGroups/${grp}/providers/Microsoft.Network/dnsZones/${encodeURIComponent(name)}?api-version=2023-07-01`, { location: "global" });
        app.dnsZone = name;
        app.notice = `Zone DNS ${name} enregistrée`;
        await actions.loadDNSZones();
        return true;
      } catch (e: any) { setError(e); return false; }
      finally { app.busy = false; }
    },
    async deleteDNSZone(name: string) {
      app.busy = true; clearError(); app.notice = "";
      try {
        const sub = encodeURIComponent(app.dnsSubscription || "default");
        const grp = encodeURIComponent(app.dnsGroup || "default");
        await api.del(`/api/v1/dns/zones/subscriptions/${sub}/resourceGroups/${grp}/providers/Microsoft.Network/dnsZones/${encodeURIComponent(name)}?api-version=2023-07-01`);
        app.notice = `Zone DNS ${name} supprimée`;
        await actions.loadDNSZones();
      } catch (e: any) { setError(e); }
      finally { app.busy = false; }
    },
    async loadDNSRecords(zone = app.dnsZone) {
      if (!zone) return;
      clearError();
      try {
        const sub = encodeURIComponent(app.dnsSubscription || "default");
        const grp = encodeURIComponent(app.dnsGroup || "default");
        const out = await api.get(`/api/v1/dns/zones/subscriptions/${sub}/resourceGroups/${grp}/providers/Microsoft.Network/dnsZones/${encodeURIComponent(zone)}/recordsets?api-version=2023-07-01`);
        app.dnsRecords = out?.value || [];
        app.dnsZone = zone;
      } catch (e: any) { app.dnsRecords = []; setError(e); }
    },
    async putDNSRecord(zone: string, name: string, type: string, ttl: number, value: string) {
      app.busy = true; clearError(); app.notice = "";
      try {
        const sub = encodeURIComponent(app.dnsSubscription || "default");
        const grp = encodeURIComponent(app.dnsGroup || "default");
        const props: Record<string, any> = { TTL: ttl };
        if (type.toUpperCase() === "A") props.ARecords = [{ ipv4Address: value }];
        else if (type.toUpperCase() === "AAAA") props.AAAARecords = [{ ipv6Address: value }];
        else if (type.toUpperCase() === "CNAME") props.CNAMERecord = { cname: value };
        else if (type.toUpperCase() === "TXT") props.TXTRecords = [{ value: [value] }];
        await api.put(`/api/v1/dns/zones/subscriptions/${sub}/resourceGroups/${grp}/providers/Microsoft.Network/dnsZones/${encodeURIComponent(zone)}/${encodeURIComponent(type.toUpperCase())}/${encodeURIComponent(name)}?api-version=2023-07-01`, { properties: props });
        app.notice = `Enregistrement ${name} (${type}) enregistré`;
        await actions.loadDNSRecords(zone);
        return true;
      } catch (e: any) { setError(e); return false; }
      finally { app.busy = false; }
    },
    async deleteDNSRecord(zone: string, name: string, type: string) {
      app.busy = true; clearError(); app.notice = "";
      try {
        const sub = encodeURIComponent(app.dnsSubscription || "default");
        const grp = encodeURIComponent(app.dnsGroup || "default");
        await api.del(`/api/v1/dns/zones/subscriptions/${sub}/resourceGroups/${grp}/providers/Microsoft.Network/dnsZones/${encodeURIComponent(zone)}/${encodeURIComponent(type.toUpperCase())}/${encodeURIComponent(name)}?api-version=2023-07-01`);
        app.notice = `Enregistrement ${name} supprimé`;
        await actions.loadDNSRecords(zone);
      } catch (e: any) { setError(e); }
      finally { app.busy = false; }
    },
    async refreshCollections() {
      if (!app.tenant) return;
      const t = encodeURIComponent(app.tenant.name);
      const params = new URLSearchParams();
      if (app.subscription) params.set("subscription", app.subscription.uid);
      try { app.tenantResources = (await api.get(`/api/v1/tenants/${t}/resources${params.toString() ? `?${params}` : ""}`)).items || []; } catch { app.tenantResources = []; }
      app.allGroups = (await Promise.all((app.projects || []).map(async (p: any) => {
        try {
          const out = await api.get(`/api/v1/tenants/${t}/projects/${encodeURIComponent(projectRef(p))}/resourceGroups`);
          return (out.items || []).map((g: any) => ({ ...g, project: p.name, projectUid: p.uid }));
        } catch { return []; }
      }))).flat();
      const operationLists = await Promise.all((app.projects || []).map(async (p: any) => {
        try {
          const out = await api.get(`/api/v1/tenants/${t}/projects/${encodeURIComponent(projectRef(p))}/operations`);
          return out.items || [];
        } catch { return []; }
      }));
      app.operations = operationLists.flat().sort((a: any, b: any) => String(b.createdAt || "").localeCompare(String(a.createdAt || "")));
    },
    async applyLocation(overridePath?: string) {
      if (typeof window === "undefined" && !overridePath) return;
      const rawTarget = overridePath || (window.location.pathname + window.location.search);
      const qIndex = rawTarget.indexOf("?");
      let pathname = qIndex >= 0 ? rawTarget.slice(0, qIndex) : rawTarget;
      let search = qIndex >= 0 ? rawTarget.slice(qIndex) : "";
      const redirect = legacyRedirect(pathname, search);
      if (redirect) {
        replaceState(redirect, {});
        const [newPath, query] = redirect.split("?");
        pathname = newPath;
        search = query ? `?${query}` : "";
      }
      const nextRoute = parseLocation(pathname, search);
      const previousRoute = app.route;
      const routeChanged = previousRoute.name !== nextRoute.name
        || previousRoute.uid !== nextRoute.uid
        || previousRoute.clientId !== nextRoute.clientId
        || previousRoute.project !== nextRoute.project
        || previousRoute.select !== nextRoute.select
        || previousRoute.mode !== nextRoute.mode;
      if (routeChanged) { purgeSecrets(); clearError(); }
      app.route = nextRoute;
      if (app.route.name === "resources") {
        app.resourceQuery = app.route.q || "";
        app.resourceTypeFilter = app.route.type || "";
        app.globalQuery = app.resourceQuery;
        await actions.searchResources(app.resourceQuery, app.resourceTypeFilter);
      } else if (app.route.name === "resource" && app.route.uid) {
        await actions.loadResourceDetail(app.route.uid);
      } else if (app.route.name === "architecture") {
        app.architectureSelectedId = app.route.select || "";
        app.architectureMode = app.route.mode || "logical";
        await actions.loadArchitecture();
      } else if (app.route.name === "identityApplication" && app.route.clientId) {
        app.selectedApplication = null;
        await actions.loadApplication(app.route.clientId);
      } else if (app.route.name === "platformActivity") {
        if (!app.activityProject || !(app.projects || []).some((p: any) => p.name === app.activityProject)) {
          app.activityProject = app.projects?.[0]?.name || "";
        }
        if (app.activityProject) await actions.loadActivity(app.activityProject);
      }
    },
    async switchSubscription(uid: string) {
      const next = app.subscriptions.find((s: any) => s.uid === uid);
      if (!next || app.subscription?.uid === uid) return;
      app.subscription = next;
      app.resourceProjectFilter = ""; app.resourceGroupFilter = "";
      await actions.refreshAll();
    },
    submitGlobalSearch(query: string) {
      app.globalQuery = query;
      navigatePath(query.trim() ? `/resources?q=${encodeURIComponent(query.trim())}` : "/resources");
    },
    async copy(value: string, label: string) {
      try { await navigator.clipboard.writeText(value); app.notice = `${label} copié`; } catch { setError("Copie impossible dans ce navigateur"); }
    },
    async searchResources(query = app.resourceQuery, type = app.resourceTypeFilter) {
      app.resourceQuery = query;
      app.resourceTypeFilter = type;
      app.resourcesLoading = true;
      try {
        const params = new URLSearchParams();
        if (app.subscription) params.set("subscription", app.subscription.uid);
        if (query.trim()) params.set("q", query.trim());
        if (type.trim()) params.set("type", type.trim());
        const out = await api.get(`${base()}/resources${params.toString() ? `?${params}` : ""}`);
        app.resourceResults = out.items || [];
      } catch (e: any) { setError(e); }
      finally { app.resourcesLoading = false; }
    },
    async clearResourceFilters() {
      app.resourceStateFilter = ""; app.resourceProjectFilter = ""; app.resourceGroupFilter = "";
      setURL("/resources", true);
      await actions.searchResources("", "");
    },
    openResource(uid: string) {
      app.resourceDetailSeq = (app.resourceDetailSeq || 0) + 1;
      app.selectedResource = null;
      app.selectedResourceUid = uid;
      app.resourceTab = "overview";
      app.reveal = {};
      app.resourceActivity = { operations: [], audit: [] };
      app.resourceIdentity = null;
      app.identityNotice = null;
      app.resourceCredentials = [];
      app.issuedCredential = null;
      navigatePath(`/resources/${encodeURIComponent(uid)}`);
    },
    async loadResourceDetail(uid = app.selectedResourceUid) {
      if (!uid) return;
      app.resourceLoading = true; app.selectedResourceUid = uid;
      clearError();
      try {
        const res = await api.get(`${base()}/resources/${encodeURIComponent(uid)}`);
        app.selectedResource = res;
        try { app.resourceIdentity = await api.get(resourcePath(res) + "/identity"); } catch { app.resourceIdentity = null; }
        if (app.resourceTab === "activity") await actions.loadResourceActivity(uid);
        if (app.resourceTab === "credentials") await actions.loadResourceCredentials(res);
      } catch (e: any) { app.selectedResource = null; setError(e); }
      finally { app.resourceLoading = false; }
    },
    async loadResourceActivity(uid = app.selectedResourceUid) {
      if (!uid) return;
      app.activityLoading = true;
      try {
        const out = await api.get(`${base()}/resources/${encodeURIComponent(uid)}/activity`);
        app.resourceActivity = { operations: out.operations || [], audit: out.audit || [] };
      } catch (e: any) { setError(e); }
      finally { app.activityLoading = false; }
    },
    async setResourceTab(tab: string) {
      app.resourceTab = tab;
      if (tab === "activity" && app.selectedResourceUid) await actions.loadResourceActivity(app.selectedResourceUid);
      if (tab === "credentials" && app.selectedResource) await actions.loadResourceCredentials(app.selectedResource);
    },
    async loadResourceCredentials(r = app.selectedResource) {
      if (!r) return;
      try {
        const out = await api.get(resourcePath(r) + "/credentials");
        app.resourceCredentials = out?.items || [];
      } catch (e: any) { app.resourceCredentials = []; setError(e); }
    },
    async issueDatabaseCredential(r: any, user: string, ttlSeconds: number) {
      if (!r || !user.trim()) return null;
      app.busy = true; clearError(); app.notice = "";
      try {
        const out = await api.post(resourcePath(r) + "/credentials:issue", { user: user.trim(), ttlSeconds });
        app.issuedCredential = out;
        app.notice = `Credential court émis pour ${out?.lease?.username || user.trim()} (mot de passe affiché une seule fois)`;
        await actions.loadResourceCredentials(r);
        return out;
      } catch (e: any) { setError(e); return null; }
      finally { app.busy = false; }
    },
    async revokeDatabaseCredential(r: any, leaseUid: string) {
      if (!r || !leaseUid) return;
      app.busy = true; clearError(); app.notice = "";
      try {
        await api.del(resourcePath(r) + "/credentials/" + encodeURIComponent(leaseUid));
        if (app.issuedCredential?.lease?.uid === leaseUid) app.issuedCredential = null;
        app.notice = `Credential ${leaseUid} révoqué`;
        await actions.loadResourceCredentials(r);
      } catch (e: any) { setError(e); }
      finally { app.busy = false; }
    },
    confirmRevokeDatabaseCredential(r: any, lease: any) {
      actions.askConfirm("Révoquer le credential", `Révoquer le lease ${lease?.uid} (${lease?.username}) ? Le mot de passe ne sera plus valide.`, async () => { await actions.revokeDatabaseCredential(r, lease?.uid); }, "Révoquer");
    },
    resourcePath,
    async runOperation(op: any) {
      if (!op?.uid) return op;
      const accepted = await api.post(`/api/v1/operations/${encodeURIComponent(op.uid)}/run`);
      const finalOp = await waitForOperation(accepted?.uid ? accepted : op);
      const status = String(finalOp?.status || "");
      if (status === "Failed" || status === "Canceled" || status === "Cancelled") {
        const message = finalOp?.error ? `Opération ${finalOp.uid || op.uid} échouée : ${finalOp.error}` : `Opération ${finalOp.uid || op.uid} ${status.toLowerCase()}`;
        throw new Error(message);
      }
      return finalOp;
    },
    async createResource(draft: any) {
      app.busy = true; clearError(); app.notice = "";
      try {
        const spec = JSON.parse(draft.spec || "{}");
        const path = `${base()}/projects/${encodeURIComponent(draft.project)}/resourceGroups/${encodeURIComponent(draft.group)}/providers/${draft.provider}/${draft.type}/${encodeURIComponent(draft.name)}`;
        const out = await api.put(path, { plan: draft.plan, spec });
        await actions.runOperation(out.operation);
        app.notice = `Ressource ${draft.name} créée`;
        await actions.refreshCollections();
        return out.resource?.uid || "";
      } catch (e: any) { setError(e); return ""; }
      finally { app.busy = false; }
    },
    async resourceAction(r: any, action: string, params: any) {
      app.busy = true; clearError(); app.notice = "";
      try {
        await api.post(resourcePath(r) + `/actions/${encodeURIComponent(action)}`, params ?? undefined);
        app.notice = `${action} exécuté sur ${r.name}`;
        await actions.refreshCollections();
        await actions.loadResourceDetail(r.uid);
        return true;
      } catch (e: any) { setError(e); return false; }
      finally { app.busy = false; }
    },
    async revealSecret(r: any, secret: string) {
      clearError();
      try {
        const out = await api.post(resourcePath(r) + `/secrets/${encodeURIComponent(secret)}/reveal`);
        app.reveal = { ...app.reveal, [r.uid + ":" + secret]: out.value };
      } catch (e: any) { setError(e); }
    },
    hideSecret(key: string) {
      const next = { ...app.reveal };
      delete next[key];
      app.reveal = next;
    },
    async rotateSecret(r: any, secret: string) {
      app.busy = true; clearError(); app.notice = "";
      try {
        await api.post(resourcePath(r) + `/secrets/${encodeURIComponent(secret)}/rotate`);
        app.notice = `Secret ${secret} rotationné pour ${r.name}`;
        await actions.refreshCollections();
        await actions.loadResourceDetail(r.uid);
      } catch (e: any) { setError(e); }
      finally { app.busy = false; }
    },
    async enableResourceIdentity(r: any) {
      app.busy = true; clearError(); app.notice = ""; app.identityNotice = null;
      try {
        const out = await api.put(resourcePath(r) + "/identity");
        app.identityNotice = out;
        app.resourceIdentity = out;
        app.notice = `Identité managée active pour ${r.name}`;
        await actions.loadResourceDetail(r.uid);
      } catch (e: any) { setError(e); }
      finally { app.busy = false; }
    },
    async disableResourceIdentity(r: any) {
      app.busy = true; clearError(); app.notice = "";
      try {
        await api.del(resourcePath(r) + "/identity");
        app.resourceIdentity = null; app.identityNotice = null;
        app.notice = `Identité managée supprimée pour ${r.name}`;
        await actions.loadResourceDetail(r.uid);
      } catch (e: any) { setError(e); }
      finally { app.busy = false; }
    },
    confirmDisableResourceIdentity(r: any) {
      actions.askConfirm("Désactiver l'identité managée", `Supprimer l'identité managée de ${r.name} (${r.uid}) et ses jetons ?`, async () => { await actions.disableResourceIdentity(r); });
    },
    async downloadTerraform(path: string, filename: string) {
      clearError();
      try {
        const text = await api.text(path);
        const url = URL.createObjectURL(new Blob([text], { type: "text/plain" }));
        const link = document.createElement("a"); link.href = url; link.download = filename; link.click(); URL.revokeObjectURL(url);
        app.notice = `Export Terraform ${filename}`;
      } catch (e: any) { setError(e); }
    },
    askConfirm(title: string, message: string, onConfirm: () => Promise<void> | void, confirmLabel = "Supprimer") {
      confirmState = { open: true, title, message, confirmLabel };
      confirmCallback = onConfirm;
    },
    async confirmAccept() {
      const cb = confirmCallback;
      confirmCallback = null;
      confirmState = { ...confirmState, open: false };
      if (cb) await cb();
    },
    confirmCancel() {
      confirmCallback = null;
      confirmState = { ...confirmState, open: false };
    },
    confirmDeleteResource(r: any) {
      actions.askConfirm("Supprimer la ressource", `${r.name} (${r.uid}) sera supprimée définitivement.`, async () => {
        app.busy = true; clearError(); app.notice = "";
        try {
          const op = await api.del(resourcePath(r));
          await actions.runOperation(op);
          app.notice = `Ressource ${r.name} supprimée`;
          app.selectedResource = null;
          navigatePath("/resources");
          await actions.refreshAll();
        } catch (e: any) { setError(e); }
        finally { app.busy = false; }
      });
    },
    async loadArchitecture() {
      if (!app.tenant) return;
      app.architectureLoading = true;
      try {
        const params = new URLSearchParams();
        if (app.subscription) params.set("subscription", app.subscription.uid);
        app.architecture = await api.get(`${base()}/architecture${params.toString() ? `?${params}` : ""}`);
      } catch (e: any) { app.architecture = null; setError(e); }
      finally { app.architectureLoading = false; }
    },
    architecturePath(select = app.architectureSelectedId, mode = app.architectureMode) {
      return routeToPath({ name: "architecture", select, mode });
    },
    selectArchitectureNode(id: string) {
      app.architectureSelectedId = id;
      setURL(actions.architecturePath(id, app.architectureMode), true);
    },
    setArchitectureMode(mode: "logical" | "cloud") {
      app.architectureMode = mode;
      setURL(actions.architecturePath(app.architectureSelectedId, mode), true);
    },
    async createSubscription(name: string) {
      app.busy = true; clearError(); app.notice = "";
      try {
        const created = await api.post(`${base()}/subscriptions`, { name });
        app.notice = `Souscription ${created.name} créée`;
        app.subscription = created;
        await actions.refreshAll();
        return true;
      } catch (e: any) { setError(e); return false; }
      finally { app.busy = false; }
    },
    confirmDeleteSubscription(sub: any) {
      actions.askConfirm("Supprimer la souscription", `Supprimer la souscription ${sub.name} ?`, async () => {
        try {
          await api.del(`${base()}/subscriptions/${encodeURIComponent(sub.uid)}`);
          app.notice = `Souscription ${sub.name} supprimée`;
          await actions.refreshAll();
        } catch (e: any) { setError(e); }
      });
    },
    async createProject(name: string) {
      if (!app.subscription) return false;
      app.busy = true; clearError(); app.notice = "";
      try {
        await api.post(`${base()}/subscriptions/${encodeURIComponent(app.subscription.uid)}/projects`, { name });
        app.projects = (await api.get(`${base()}/subscriptions/${encodeURIComponent(app.subscription.uid)}/projects`)).items || [];
        app.notice = `Projet ${name} créé`;
        await actions.refreshCollections();
        return true;
      } catch (e: any) { setError(e); return false; }
      finally { app.busy = false; }
    },
    confirmDeleteProject(p: any) {
      actions.askConfirm("Supprimer le projet", `Supprimer le projet ${p.name} ?`, async () => {
        try {
          await api.del(`${base()}/projects/${encodeURIComponent(projectRef(p))}`);
          app.notice = `Projet ${p.name} supprimé`;
          app.projects = app.subscription ? (await api.get(`${base()}/subscriptions/${encodeURIComponent(app.subscription.uid)}/projects`)).items || [] : [];
          await actions.refreshCollections();
          if (app.route.name === "project" && (app.route.project === p.uid || app.route.project === p.name)) navigatePath("/organization/projects");
        } catch (e: any) { setError(e); }
      });
    },
    openProject(p: any) { navigatePath(`/organization/projects/${encodeURIComponent(projectRef(p))}`); },
    async createResourceGroup(project: any, name: string) {
      app.busy = true; clearError(); app.notice = "";
      try {
        await api.post(`${base()}/projects/${encodeURIComponent(projectRef(project))}/resourceGroups`, { name });
        app.notice = `Groupe ${name} créé`;
        await actions.refreshCollections();
        return true;
      } catch (e: any) { setError(e); return false; }
      finally { app.busy = false; }
    },
    confirmDeleteResourceGroup(project: any, group: any) {
      actions.askConfirm("Supprimer le groupe de ressources", `Supprimer le groupe ${group.name} ?`, async () => {
        try {
          await api.del(`${base()}/projects/${encodeURIComponent(projectRef(project))}/resourceGroups/${encodeURIComponent(group.name)}`);
          app.notice = `Groupe ${group.name} supprimé`;
          await actions.refreshCollections();
        } catch (e: any) { setError(e); }
      });
    },
    openResourcesFiltered(project: string, group: string) {
      app.resourceProjectFilter = project;
      app.resourceGroupFilter = group;
      navigatePath("/resources");
    },
    can(permission: string) {
      return !!(app.me?.permissions && app.me.permissions[permission]);
    },
    canManage() { return actions.can("rbacManage"); },
    dismissCreatedApplication() { app.createdApplication = null; },
    async createUser(user: any) {
      app.busy = true; clearError(); app.notice = "";
      try {
        await api.post(`${base()}/directory/users`, user);
        await reloadUsers();
        app.notice = `Utilisateur ${user.name} créé`;
        return true;
      } catch (e: any) { setError(e); return false; }
      finally { app.busy = false; }
    },
    async updateUser(uid: string, patch: any) {
      app.busy = true; clearError(); app.notice = "";
      try {
        await api.patch(`${base()}/directory/users/${encodeURIComponent(uid)}`, patch);
        await reloadUsers();
        app.notice = "Utilisateur mis à jour";
        return true;
      } catch (e: any) { setError(e); return false; }
      finally { app.busy = false; }
    },
    confirmResetUserMFA(user: any, onDone?: () => void) {
      actions.askConfirm("Réinitialiser la MFA", `Supprimer la MFA de ${user.name || user.email} et invalider ses sessions ?`, async () => {
        clearError(); app.notice = "";
        try {
          await api.post(`${base()}/directory/users/${encodeURIComponent(user.uid)}/mfa/reset`);
          await reloadUsers();
          app.notice = `MFA réinitialisée pour ${user.name || user.email}`;
          onDone?.();
        } catch (e: any) { setError(e); }
      }, "Réinitialiser");
    },
    async setUserPassword(uid: string, password: string) {
      app.busy = true; clearError(); app.notice = "";
      try {
        await api.post(`${base()}/directory/users/${encodeURIComponent(uid)}/password`, { password });
        app.notice = "Mot de passe mis à jour";
        return true;
      } catch (e: any) { setError(e); return false; }
      finally { app.busy = false; }
    },
    confirmDeleteUser(user: any, onDone?: () => void) {
      actions.askConfirm("Supprimer l'utilisateur", `Supprimer ${user.name || user.email || user.uid} ?`, async () => {
        clearError(); app.notice = "";
        try {
          await api.del(`${base()}/directory/users/${encodeURIComponent(user.uid)}`);
          await reloadUsers();
          app.notice = `Utilisateur ${user.name || user.email} supprimé`;
          onDone?.();
        } catch (e: any) { setError(e); }
      });
    },
    async createGroup(name: string) {
      app.busy = true; clearError(); app.notice = "";
      try {
        await api.post(`${base()}/groups`, { name });
        await reloadGroups();
        app.notice = `Groupe ${name} créé`;
        return true;
      } catch (e: any) { setError(e); return false; }
      finally { app.busy = false; }
    },
    confirmDeleteGroup(group: any, onDone?: () => void) {
      actions.askConfirm("Supprimer le groupe", `Supprimer le groupe ${group.name} ?`, async () => {
        clearError(); app.notice = "";
        try {
          await api.del(`${base()}/groups/${encodeURIComponent(group.uid)}`);
          await reloadGroups();
          app.notice = `Groupe ${group.name} supprimé`;
          onDone?.();
        } catch (e: any) { setError(e); }
      });
    },
    async addGroupMember(groupUid: string, principalUid: string) {
      app.busy = true; clearError(); app.notice = "";
      try {
        await api.post(`${base()}/groups/${encodeURIComponent(groupUid)}/members`, { principalUid });
        await reloadGroups();
        app.notice = "Membre ajouté au groupe";
        return true;
      } catch (e: any) { setError(e); return false; }
      finally { app.busy = false; }
    },
    async removeGroupMember(groupUid: string, principalUid: string) {
      clearError(); app.notice = "";
      try {
        await api.del(`${base()}/groups/${encodeURIComponent(groupUid)}/members/${encodeURIComponent(principalUid)}`);
        await reloadGroups();
        app.notice = "Membre retiré du groupe";
        return true;
      } catch (e: any) { setError(e); return false; }
    },
    async createApplication(data: any) {
      app.busy = true; clearError(); app.notice = ""; app.createdApplication = null;
      try {
        const out = await api.post(`${base()}/applications`, data);
        app.createdApplication = { ...out.application, clientSecret: out.clientSecret || "" };
        await reloadApplications();
        app.notice = `Application ${out.application.name} enregistrée`;
        return true;
      } catch (e: any) { setError(e); return false; }
      finally { app.busy = false; }
    },
    confirmDeleteApplication(client: any, onDone?: () => void) {
      actions.askConfirm("Supprimer l'application", `Supprimer l'application ${client.name} ?`, async () => {
        clearError(); app.notice = "";
        try {
          await api.del(`${base()}/applications/${encodeURIComponent(client.clientId)}`);
          await reloadApplications();
          app.createdApplication = null;
          app.notice = `Application ${client.name} supprimée`;
          if (app.route.name === "identityApplication") navigatePath("/identity/applications");
          onDone?.();
        } catch (e: any) { setError(e); }
      });
    },
    async rotateApplicationSecret(client: any) {
      app.busy = true; clearError(); app.notice = "";
      try {
        const out = await api.post(`${base()}/applications/${encodeURIComponent(client.clientId)}/secret`);
        app.createdApplication = { ...client, clientSecret: out.clientSecret };
        app.notice = `Nouveau secret généré pour ${client.name}`;
        if (app.selectedApplication) await actions.loadApplication(client.clientId);
        return true;
      } catch (e: any) { setError(e); return false; }
      finally { app.busy = false; }
    },
    openApplication(clientId: string) { navigatePath(`/identity/applications/${encodeURIComponent(clientId)}`); },
    async reloadVault() {
      const t = encodeURIComponent(app.tenant.name);
      app.vaultSets = (await api.get(`/api/v1/tenants/${t}/vault/sets`)).items || [];
    },
    async createVaultSet(data: any) {
      app.busy = true; clearError(); app.notice = "";
      try {
        const out = await api.post(`${base()}/vault/sets`, data);
        await actions.reloadVault();
        app.notice = `Coffre ${out.name} créé`;
        return true;
      } catch (e: any) { setError(e); return false; }
      finally { app.busy = false; }
    },
    async updateVaultSet(uid: string, data: any, version: number) {
      app.busy = true; clearError(); app.notice = "";
      try {
        const out = await api.putHeaders(`${base()}/vault/sets/${encodeURIComponent(uid)}`, data, { "If-Match": `"${version}"` });
        await actions.reloadVault();
        app.notice = `Coffre ${out.name} mis à jour`;
        return true;
      } catch (e: any) { setError(e); return false; }
      finally { app.busy = false; }
    },
    async revealVaultSet(uid: string) {
      clearError();
      try {
        return await api.post(`${base()}/vault/sets/${encodeURIComponent(uid)}/reveal`);
      } catch (e: any) { setError(e); return null; }
    },
    async rotateVaultSet(uid: string, version: number) {
      app.busy = true; clearError(); app.notice = "";
      try {
        const out = await api.postHeaders(`${base()}/vault/sets/${encodeURIComponent(uid)}/rotate`, null, { "If-Match": `"${version}"` });
        await actions.reloadVault();
        app.notice = `Clé du coffre ${out.name} rotationnée (v${out.keyVersion})`;
        return true;
      } catch (e: any) { setError(e); return false; }
      finally { app.busy = false; }
    },
    confirmRotateVaultSet(v: any) {
      actions.askConfirm("Rotationner la clé du coffre", `Rechiffrer ${v.name} avec une nouvelle version de clé ? L'historique est conservé.`, async () => { await actions.rotateVaultSet(v.uid, v.version); }, "Rotationner");
    },
    async vaultHistory(uid: string) {
      clearError();
      try { return (await api.get(`${base()}/vault/sets/${encodeURIComponent(uid)}/versions`)).items || []; }
      catch (e: any) { setError(e); return []; }
    },
    confirmDeleteVaultSet(v: any, onDone?: () => void) {
      actions.askConfirm("Supprimer le coffre", `Supprimer définitivement le coffre ${v.name} et son historique ?`, async () => {
        app.busy = true; clearError(); app.notice = "";
        try {
          await api.delHeaders(`${base()}/vault/sets/${encodeURIComponent(v.uid)}`, { "If-Match": `"${v.version}"` });
          await actions.reloadVault();
          app.notice = `Coffre ${v.name} supprimé`;
          onDone?.();
        } catch (e: any) { setError(e); }
        finally { app.busy = false; }
      });
    },
    async loadApplication(clientId: string) {
      clearError();
      app.applicationLoading = true;
      app.selectedApplication = null;
      try {
        const t = encodeURIComponent(app.tenant.name);
        const cid = encodeURIComponent(clientId);
        const [client, roles, mappings] = await Promise.all([
          api.get(`${base()}/applications/${cid}`),
          api.get(`${base()}/applications/${cid}/roles`),
          api.get(`${base()}/applications/${cid}/roleMappings`),
        ]);
        app.selectedApplication = client;
        app.applicationRoles = roles.items || [];
        app.applicationMappings = mappings.items || [];
        return true;
      } catch (e: any) { app.selectedApplication = null; setError(e); return false; }
      finally { app.applicationLoading = false; }
    },
    async addApplicationRole(clientId: string, role: string, description: string) {
      app.busy = true; clearError(); app.notice = "";
      try {
        await api.post(`${base()}/applications/${encodeURIComponent(clientId)}/roles`, { role, description });
        await actions.loadApplication(clientId);
        app.notice = `Rôle ${role} ajouté`;
        return true;
      } catch (e: any) { setError(e); return false; }
      finally { app.busy = false; }
    },
    async deleteApplicationRole(clientId: string, role: string) {
      clearError(); app.notice = "";
      try {
        await api.del(`${base()}/applications/${encodeURIComponent(clientId)}/roles/${encodeURIComponent(role)}`);
        await actions.loadApplication(clientId);
        app.notice = `Rôle ${role} supprimé`;
        return true;
      } catch (e: any) { setError(e); return false; }
    },
    confirmDeleteApplicationRole(clientId: string, role: string) {
      actions.askConfirm("Supprimer le rôle applicatif", `Supprimer le rôle ${role} et tous ses mappings ?`, async () => { await actions.deleteApplicationRole(clientId, role); });
    },
    async addApplicationMapping(clientId: string, group: string, role: string) {
      app.busy = true; clearError(); app.notice = "";
      try {
        await api.post(`${base()}/applications/${encodeURIComponent(clientId)}/roleMappings`, { group, role });
        await actions.loadApplication(clientId);
        app.notice = `Mapping ${group} → ${role} ajouté`;
        return true;
      } catch (e: any) { setError(e); return false; }
      finally { app.busy = false; }
    },
    async deleteApplicationMapping(clientId: string, group: string, role: string) {
      clearError(); app.notice = "";
      try {
        await api.del(`${base()}/applications/${encodeURIComponent(clientId)}/roleMappings/${encodeURIComponent(group)}/${encodeURIComponent(role)}`);
        await actions.loadApplication(clientId);
        app.notice = "Mapping supprimé";
        return true;
      } catch (e: any) { setError(e); return false; }
    },
    confirmDeleteApplicationMapping(clientId: string, group: string, role: string) {
      actions.askConfirm("Supprimer le mapping", `Supprimer le mapping ${group} → ${role} ?`, async () => { await actions.deleteApplicationMapping(clientId, group, role); });
    },
    async createCustomRole(name: string, permissions: string[]) {
      app.busy = true; clearError(); app.notice = "";
      try {
        await api.post("/api/v1/roles", { name, permissions });
        app.roles = (await api.get("/api/v1/roles")).items || [];
        app.notice = `Rôle ${name} créé`;
        return true;
      } catch (e: any) { setError(e); return false; }
      finally { app.busy = false; }
    },
    confirmDeleteRole(role: any) {
      actions.askConfirm("Supprimer le rôle", `Supprimer le rôle personnalisé ${role.name} ?`, async () => {
        clearError(); app.notice = "";
        try {
          await api.del(`/api/v1/roles/${encodeURIComponent(role.name)}`);
          app.roles = (await api.get("/api/v1/roles")).items || [];
          app.notice = `Rôle ${role.name} supprimé`;
        } catch (e: any) { setError(e); }
      });
    },
    async createAssignment(assign: any) {
      app.busy = true; clearError(); app.notice = "";
      try {
        const out = await api.post(`${base()}/roleAssignments`, assign);
        await reloadAssignments();
        app.notice = `Rôle ${out.role} attribué`;
        return true;
      } catch (e: any) { setError(e); return false; }
      finally { app.busy = false; }
    },
    confirmDeleteAssignment(a: any) {
      actions.askConfirm("Retirer l'attribution", `Retirer le rôle ${a.role} sur ${a.scopeType}:${a.scopeUid} ?`, async () => {
        clearError(); app.notice = "";
        try {
          await api.del(`${base()}/roleAssignments/${encodeURIComponent(a.uid)}`);
          await reloadAssignments();
          app.notice = "Attribution retirée";
        } catch (e: any) { setError(e); }
      });
    },
    async addManagedIdentityToGroup(principalId: string, groupUid: string) {
      app.busy = true; clearError(); app.notice = "";
      try {
        await api.post(`${base()}/groups/${encodeURIComponent(groupUid)}/members`, { principalUid: principalId });
        await reloadGroups();
        app.notice = "Identité managée ajoutée au groupe";
        return true;
      } catch (e: any) { setError(e); return false; }
      finally { app.busy = false; }
    },
    async addManagedIdentityRole(principalId: string, role: string, scopeType: string, scopeUid: string) {
      app.busy = true; clearError(); app.notice = "";
      try {
        await api.post(`${base()}/roleAssignments`, { principalUid: principalId, role, scopeType, scopeUid });
        await reloadAssignments();
        app.notice = `Rôle ${role} attribué à l'identité managée`;
        return true;
      } catch (e: any) { setError(e); return false; }
      finally { app.busy = false; }
    },
    async loadSettingsSection(section: string) {
      app.settingsSection = section;
      app.settingsLoading = true;
      clearError();
      try {
        app.settingsDoc = await api.get(`/api/v1/settings/${encodeURIComponent(section)}`);
      } catch (e: any) { app.settingsDoc = null; setError(e); }
      finally { app.settingsLoading = false; }
    },
    async saveSettingsSection(section: string, value: Record<string, any>, version: number) {
      app.busy = true; clearError(); app.notice = "";
      try {
        const meta = app.settings?.[section] || {};
        const payload: Record<string, any> = {};
        for (const [key, val] of Object.entries(value || {})) {
          if (meta.secretFields?.[key] && (val === "" || val === null || val === undefined)) continue;
          payload[key] = val;
        }
        const doc = await api.putHeaders(`/api/v1/settings/${encodeURIComponent(section)}`, payload, { "If-Match": `"${version}"` });
        app.settingsDoc = doc;
        app.notice = `Section ${section} enregistrée (v${doc.version})`;
        return true;
      } catch (e: any) { setError(e); return false; }
      finally { app.busy = false; }
    },
    async loadActivity(project = app.activityProject) {
      if (!project) return;
      app.activityLoading = true;
      try {
        const [ops, audit] = await Promise.all([
          api.get(`${base()}/projects/${encodeURIComponent(project)}/operations`),
          api.get(`${base()}/projects/${encodeURIComponent(project)}/audit`).catch(() => ({ items: [] })),
        ]);
        app.activityOperations = ops.items || [];
        app.activityAudit = audit.items || [];
      } catch (e: any) { setError(e); }
      finally { app.activityLoading = false; }
    },
    async setActivityProject(project: string) {
      app.activityProject = project;
      app.selectedOperation = null;
      await actions.loadActivity(project);
    },
    setActivityTab(tab: string) { app.activityTab = tab; },
    selectOperation(op: any) { app.selectedOperation = op; },
    async runFailedOperation(op: any) {
      if (!op?.uid) return;
      app.busy = true; clearError(); app.notice = "";
      try {
        await api.post(`/api/v1/operations/${encodeURIComponent(op.uid)}/run`);
        app.notice = `Opération ${op.uid} relancée`;
        await actions.loadActivity();
        app.selectedOperation = null;
      } catch (e: any) { setError(e); }
      finally { app.busy = false; }
    },
  };
  const ctrl = { app, actions, api };

  onMount(() => {
    app.bearer = sessionStorage.getItem("minicloud_token") || "";
    if (new URLSearchParams(window.location.search).get("auth") === "unconfigured") app.loginNote = "Aucun tenant n'est encore initialisé.";
    const onPop = () => { if (app.me) void actions.applyLocation().catch((e: any) => { setError(e); }); };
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
      <div class="brand"><span class="brand-dot"><img src="/favicon.svg" alt="" width="32" height="32" /></span><span>MiniCloud</span></div>
      <div>
        <p class="eyebrow">Control plane</p>
        <h1>Connexion</h1>
        <p class="muted small">Utilisez MiniCloud Identity, un fournisseur OIDC fédéré ou un service principal.</p>
      </div>
      {#if app.loginNote}<div class="alert">{app.loginNote}</div>{/if}
      {#if app.loginError}<div class="alert alert-error" role="alert">{app.loginError}</div>{/if}
      <a class="btn btn-primary" href="/auth/login" data-sveltekit-reload>Se connecter avec MiniCloud Identity</a>
      <button class="btn" onclick={actions.loginWithPasskey} disabled={app.busy}>Se connecter avec une passkey</button>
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
    <Sidebar active={sectionForRoute(app.route.name)} route={app.route.name} open={app.mobileNavOpen} onnavigate={(path) => actions.navigate(path)} onclose={() => (app.mobileNavOpen = false)} />
    <main class="main">
      <Topbar title={routeTitle(app.route.name)} query={app.globalQuery} tenantName={app.tenant?.name} subscriptions={app.subscriptions} subscriptionUid={app.subscription?.uid || ""} me={app.me}
        onsearch={(q) => actions.submitGlobalSearch(q)} onsubscription={(uid) => actions.switchSubscription(uid)} onaccount={() => actions.navigate("/account")} onlogout={actions.logout} onmenu={() => (app.mobileNavOpen = !app.mobileNavOpen)} />
      {#if app.error}
        <div class="alert alert-error" role="alert" style="margin-bottom:1rem">
          {#if app.errorStatus === 403}<strong>Accès refusé (403)</strong> · {app.error}{:else if app.errorStatus === 401}<strong>Session expirée (401)</strong> · {app.error}{:else}{app.error}{/if}
        </div>
      {/if}
      {#if app.notice}<div class="alert alert-ok" role="status" style="margin-bottom:1rem">{app.notice}</div>{/if}
      {#if app.loading}
        <div class="panel panel-pad">Chargement…</div>
      {:else if app.route.name === "overview"}
        <OverviewScreen {ctrl} />
      {:else if app.route.name === "resources"}
        <ResourcesScreen {ctrl} />
      {:else if app.route.name === "resourceCreate"}
        <ResourceCreateScreen {ctrl} />
      {:else if app.route.name === "resource"}
        <ResourceDetailScreen {ctrl} />
      {:else if app.route.name === "architecture"}
        <ArchitectureScreen {ctrl} />
      {:else if app.route.name === "subscriptions"}
        <OrganizationSubscriptionsScreen {ctrl} />
      {:else if app.route.name === "projects"}
        <OrganizationProjectsScreen {ctrl} />
      {:else if app.route.name === "project"}
        <OrganizationProjectScreen {ctrl} />
      {:else if app.route.name === "identityUsers"}
        <IdentityUsersScreen {ctrl} />
      {:else if app.route.name === "identityGroups"}
        <IdentityGroupsScreen {ctrl} />
      {:else if app.route.name === "identityApplications"}
        <IdentityApplicationsScreen {ctrl} />
      {:else if app.route.name === "identityApplication"}
        <IdentityApplicationScreen {ctrl} />
      {:else if app.route.name === "identityRoles"}
        <IdentityRolesScreen {ctrl} />
      {:else if app.route.name === "identityManagedIdentities"}
        <IdentityManagedIdentitiesScreen {ctrl} />
      {:else if app.route.name === "vault"}
        <VaultScreen {ctrl} />
      {:else if app.route.name === "platformServices"}
        <PlatformServicesScreen {ctrl} />
      {:else if app.route.name === "platformMessagingDNS"}
        <MessagingDNSScreen {ctrl} />
      {:else if app.route.name === "platformSettings"}
        <PlatformSettingsScreen {ctrl} />
      {:else if app.route.name === "platformActivity"}
        <PlatformActivityScreen {ctrl} />
      {:else if app.route.name === "account"}
        <AccountScreen {ctrl} />
      {:else}
        <PlaceholderScreen title={routeTitle(app.route.name)} description={`Écran ${routeToPath(app.route)} en cours de migration.`} />
      {/if}
    </main>
  </div>
{/if}

<ConfirmDialog open={confirmState.open} title={confirmState.title} message={confirmState.message} confirmLabel={confirmState.confirmLabel} onconfirm={actions.confirmAccept} oncancel={actions.confirmCancel} />
