<script lang="ts">
  import { onMount } from "svelte";
  import { pushState, replaceState } from "$app/navigation";
  import { PortalApi } from "./portalApi";
  import { normalizeWireGuardConfig, validateWireGuardConfig, wireGuardConfigFilename } from "./wireguard";
  import { resolveLocation, routeTitle, routeToPath, sectionForRoute, type Route } from "./portalRoutes";
  import { createPageMeta, pageRequestParams, updatePageMeta } from "./portalPagination";
  import { createResourcePage, resourceFilterChanged, resourcePageFromResponse, resourceRequestParams } from "./portalResourceSearch";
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
  import VpnScreen from "./screens/VpnScreen.svelte";
  import PlatformServicesScreen from "./screens/PlatformServicesScreen.svelte";
  import PlatformServiceDetailScreen from "./screens/PlatformServiceDetailScreen.svelte";
  import MessagingDNSScreen from "./screens/MessagingDNSScreen.svelte";
  import PlatformSettingsScreen from "./screens/PlatformSettingsScreen.svelte";
  import PlatformActivityScreen from "./screens/PlatformActivityScreen.svelte";
  import AccountScreen from "./screens/AccountScreen.svelte";
  import { passkeysSupported, prepareRequestOptions, credentialToJSON } from "./webauthn";
  import { AsyncCache } from "./portalCache";
  import { copyText } from "./clipboard";
  import { currentPublicOrigin, isCopyableValue } from "./urlSafety";
  import { applyThemePreference, initThemePreference, type ThemePreference } from "./theme";
  import {
    buildMeetCreatePayload,
    buildMeetPatchPayload,
    describeChatCredentialError,
    describeBrokerCredentialError,
    describeNotifyError,
    notifyOneTimeSecret,
    extractNotifyTokenList,
    SecretRequestGuard,
  } from "./platformSurfaces";
  import { serviceAdminAllowed, serviceAdminTarget } from "./serviceAccess";
  import { keyVaultCollectionPath, keyVaultInventoryPath, keyVaultItemPath } from "./portalKeyVault";
  import { describeMeetLobbyError, filterActiveMeetings, isMeetingExpired, normalizeMeetLobbyResponse } from "./meetLobby";

  function initialAppState() {
    return {
      bearer: "", csrf: "", me: null, tenant: null,
      subscriptions: [], subscription: null, projects: [],
      catalog: [], platformServices: [], sharedAccess: [], sharedMeetings: [], sharedAccounts: {}, sharedConfigs: {}, sharedPrincipalUid: "", createdMeeting: null, selectedMeeting: null, meetLobby: { uid: "", available: false, lobbyModeration: false, capability: "lobbyModeration", requests: [], reason: "", error: "", loaded: false, loading: false }, resyncResult: null, jobs: [], jobRuns: [], settings: {}, roles: [],
      notifySelf: {} as Record<string, any>, notifyTokenSecret: null, notifyAppPassword: null, notifyInbox: null, notifyInboxLoading: false, notifyInboxError: "",
      chatCredential: null, chatCredentialError: "", chatCredentialLoading: false, chatMe: null, chatMeLoading: false, chatMeError: "",
      brokerMe: null, brokerMeLoading: false, brokerCredential: null, brokerCredentialError: "", brokerCredentialLoading: false,
      publicOrigin: "",
      messagingBrokerNamespace: "default", messagingBrokerQueues: [], messagingBrokerTopics: [], messagingBrokerSubscriptions: [], messagingBrokerMessages: [],
      dnsSubscription: "default", dnsGroup: "default", dnsZone: "", dnsZones: [], dnsRecords: [],
      platformHealth: null, pkiStatus: null, vpnPeers: [], vpnPeerConfig: null, vpnLoaded: false, dbstudio: null, dbstudioConnections: [],
      resourceCredentials: [], issuedCredential: null,
      servicePrincipals: [], localUsers: [], applications: [], principalGroups: [],
      principals: [], managedIdentities: [], assignments: [], vaultSets: [], keyVaults: [],
      vaultError: "", vaultErrorStatus: 0, selectedKeyVault: null, vaultReveal: null,
      tenantResources: [], allGroups: [], operations: [],
      sectionLoading: {} as Record<string, boolean>,
      resourcePage: createResourcePage(25),
      usersPage: createPageMeta(10),
      groupsPage: createPageMeta(10),
      applicationsPage: createPageMeta(10),
      assignmentsPage: createPageMeta(10),
      managedIdentitiesPage: createPageMeta(10),
      vaultPage: createPageMeta(10),
      sharedMeetingsPage: createPageMeta(10),
      jobsRunsPage: createPageMeta(10),
      sharedAccountsPages: {} as Record<string, any>,
      activityOpsPage: { limit: 25, offset: 0, total: 0, hasMore: false, nextCursor: "" },
      activityAuditPage: { limit: 25, offset: 0, total: 0, hasMore: false, nextCursor: "" },
      resourceActivityPages: { operations: { limit: 25, offset: 0, total: 0, hasMore: false, nextCursor: "" }, audit: { limit: 25, offset: 0, total: 0, hasMore: false, nextCursor: "" } },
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
      messagingTab: "messaging",
    };
  }
  let app = $state<any>(initialAppState());
  let themePreference: ThemePreference = $state(initThemePreference());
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
  function vaultErrorResult(e: any) {
    return {
      ok: false,
      status: typeof e?.status === "number" ? e.status : 0,
      message: e?.message || String(e),
    };
  }
  function changeTheme(pref: ThemePreference) {
    themePreference = pref;
    applyThemePreference(pref);
  }
  function resetConfirmState() {
    confirmCallback = null;
    confirmState = { open: false, title: "", message: "", confirmLabel: "Supprimer" };
  }
  let clipboardClearTimer: ReturnType<typeof setTimeout> | null = null;
  function cancelClipboardOverwrite() {
    if (clipboardClearTimer) { clearTimeout(clipboardClearTimer); clipboardClearTimer = null; }
  }
  function clearClipboardOverwrite() {
    if (clipboardClearTimer) {
      cancelClipboardOverwrite();
      if (typeof navigator !== "undefined") void navigator.clipboard?.writeText("").catch(() => {});
    }
  }
  function scheduleClipboardOverwrite() {
    cancelClipboardOverwrite();
    clipboardClearTimer = setTimeout(() => {
      clipboardClearTimer = null;
      if (typeof navigator !== "undefined") void navigator.clipboard?.writeText("").catch(() => {});
    }, 45000);
  }
  const secretRequestGuard = new SecretRequestGuard();
  function secretRequestScope(serviceId = "") {
    return {
      tenantUid: app.tenant?.uid || "",
      tenantName: app.tenant?.name || "",
      subscriptionUid: app.subscription?.uid || "",
      principalUid: app.me?.uid || app.me?.principalUid || app.me?.sub || "",
      routeName: app.route?.name || "",
      routeService: app.route?.service || "",
      routeUid: app.route?.uid || "",
      serviceId,
    };
  }
  function captureSecretRequest(serviceId = "") {
    return secretRequestGuard.capture(secretRequestScope(serviceId));
  }
  function secretRequestIsCurrent(captured: any, serviceId = "") {
    return secretRequestGuard.isCurrent(captured, secretRequestScope(serviceId));
  }
  function clearOneTimePlatformSecrets() {
    app.createdMeeting = null;
    app.notifyTokenSecret = null;
    app.notifyAppPassword = null;
    app.chatCredential = null;
    app.chatCredentialError = "";
    app.chatCredentialLoading = false;
    app.chatMe = null;
    app.chatMeError = "";
    app.chatMeLoading = false;
    app.brokerCredential = null;
    app.brokerCredentialError = "";
    app.brokerCredentialLoading = false;
    app.brokerMeLoading = false;
  }
  function invalidateOneTimePlatformSecrets() {
    secretRequestGuard.invalidate();
    clearOneTimePlatformSecrets();
  }
  function purgeSecrets() {
    clearClipboardOverwrite();
    invalidateOneTimePlatformSecrets();
    app.reveal = {};
    app.vaultReveal = null;
    app.selectedKeyVault = null;
    app.issuedCredential = null;
    app.resourceCredentials = [];
    app.identityNotice = null;
    app.resourceIdentity = null;
    app.selectedResource = null;
    app.createdApplication = null;
    app.selectedMeeting = null;
    app.vpnPeerConfig = null;
    app.selectedApplication = null;
    app.applicationRoles = [];
    app.applicationMappings = [];
    app.settingsDoc = null;
    app.chatMe = null;
    app.chatMeError = "";
    app.chatMeLoading = false;
    app.brokerMe = null;
    app.brokerMeLoading = false;
  }
  function resetSessionState(overrides: Record<string, any> = {}) {
    clearClipboardOverwrite();
    secretRequestGuard.invalidate();
    invalidateCache();
    const fresh = { ...initialAppState(), loading: false, ...overrides };
    for (const key of Object.keys(app)) {
      if (!(key in fresh)) delete app[key];
    }
    Object.assign(app, fresh);
    app.publicOrigin = currentPublicOrigin();
    resetConfirmState();
  }
  const api = new PortalApi({
    getToken: () => app.bearer,
    getCsrf: () => app.csrf,
    onUnauthorized: () => {
      resetSessionState({ loginNote: "Session expirée. Veuillez vous reconnecter." });
    },
  });
  const base = () => `/api/v1/tenants/${encodeURIComponent(app.tenant.name)}`;
  const sharedServiceIds = ["chat", "meet", "drive", "vpn", "git", "gotify", "ntfy", "dbstudio", "broker"];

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

  function resetRouteScroll() {
    if (typeof window === "undefined") return;
    if (typeof window.scrollTo === "function") {
      try { window.scrollTo({ top: 0, left: 0 }); } catch { /* ignore */ }
    }
  }

  function resourcePath(r: any) {
    return `${base()}/projects/${encodeURIComponent(r.project)}/resourceGroups/${encodeURIComponent(r.resourceGroup)}/providers/${r.provider}/${r.type}/${encodeURIComponent(r.name)}`;
  }

  function projectRef(p: any) { return p?.uid || p?.name || p; }
  const cache = new AsyncCache();
  function cachedGet(path: string, ttl = 15000) {
    return cache.get(path, () => api.get(path), ttl);
  }
  function invalidateCache(prefix = "") { cache.invalidate(prefix); }
  function setSectionLoading(key: string, value: boolean) {
    app.sectionLoading = { ...(app.sectionLoading || {}), [key]: value };
  }
  function jobsRunsPageFromResponse(out: any, previous: any, append: boolean) {
    const page = previous || createPageMeta(10);
    return updatePageMeta({
      page: {
        limit: out?.runsLimit ?? page.limit,
        offset: out?.runsOffset ?? (append ? (page.offset || 0) + (page.limit || 10) : 0),
        total: out?.runsTotal ?? 0,
        hasMore: !!out?.runsHasMore,
        nextCursor: out?.runsNextCursor || "",
      },
    }, page, append, 10);
  }
  let resourceSearchTimer: any = null;
  let resourceSearchAbort: AbortController | null = null;
  let resourceSearchSeq = 0;
  let activitySeq = 0;

  async function reloadUsers() {
    const t = encodeURIComponent(app.tenant.name);
    invalidateCache(`/api/v1/tenants/${t}/directory/users`);
    invalidateCache(`/api/v1/tenants/${t}/directory/principals`);
    invalidateCache(`/api/v1/tenants/${t}/groups`);
    invalidateCache(`/api/v1/tenants/${t}/managedIdentities`);
    invalidateCache(`/api/v1/tenants/${t}/roleAssignments`);
    const page = createPageMeta(app.usersPage?.limit || 10);
    const [users, principals] = await Promise.allSettled([
      cachedGet(`/api/v1/tenants/${t}/directory/users?${pageRequestParams(page).toString()}`),
      cachedGet(`/api/v1/tenants/${t}/directory/principals?limit=200`),
    ]);
    if (users.status === "fulfilled") {
      app.localUsers = users.value?.items || [];
      app.usersPage = updatePageMeta(users.value, page, false, 10);
    }
    if (principals.status === "fulfilled") app.principals = principals.value?.items || [];
  }
  async function reloadGroups() {
    const t = encodeURIComponent(app.tenant.name);
    invalidateCache(`/api/v1/tenants/${t}/groups`);
    invalidateCache(`/api/v1/tenants/${t}/directory/principals`);
    invalidateCache(`/api/v1/tenants/${t}/directory/users`);
    invalidateCache(`/api/v1/tenants/${t}/managedIdentities`);
    invalidateCache(`/api/v1/tenants/${t}/roleAssignments`);
    const groupsPage = createPageMeta(app.groupsPage?.limit || 10);
    const identitiesPage = createPageMeta(app.managedIdentitiesPage?.limit || 10);
    const assignmentsPage = createPageMeta(app.assignmentsPage?.limit || 10);
    const [groups, principals, identities, assignments] = await Promise.allSettled([
      cachedGet(`/api/v1/tenants/${t}/groups?${pageRequestParams(groupsPage).toString()}`),
      cachedGet(`/api/v1/tenants/${t}/directory/principals?limit=200`),
      cachedGet(`/api/v1/tenants/${t}/managedIdentities?${pageRequestParams(identitiesPage).toString()}`),
      cachedGet(`/api/v1/tenants/${t}/roleAssignments?${pageRequestParams(assignmentsPage).toString()}`),
    ]);
    if (groups.status === "fulfilled") {
      app.principalGroups = groups.value?.items || [];
      app.groupsPage = updatePageMeta(groups.value, groupsPage, false, 10);
    }
    if (principals.status === "fulfilled") app.principals = principals.value?.items || [];
    if (identities.status === "fulfilled") {
      app.managedIdentities = identities.value?.items || [];
      app.managedIdentitiesPage = updatePageMeta(identities.value, identitiesPage, false, 10);
    }
    if (assignments.status === "fulfilled") {
      app.assignments = assignments.value?.items || [];
      app.assignmentsPage = updatePageMeta(assignments.value, assignmentsPage, false, 10);
    }
  }
  async function loadSharedAccounts(encodedTenant: string) {
    const entries = await Promise.all(sharedServiceIds.map(async (serviceId) => {
      try {
        const page = createPageMeta(app.sharedAccountsPages?.[serviceId]?.limit || 10);
        const out = await cachedGet(`/api/v1/tenants/${encodedTenant}/shared-services/${encodeURIComponent(serviceId)}/accounts?${pageRequestParams(page).toString()}`);
        app.sharedAccountsPages = { ...(app.sharedAccountsPages || {}), [serviceId]: updatePageMeta(out, page, false, 10) };
        return [serviceId, out?.items || []] as const;
      } catch { return [serviceId, []] as const; }
    }));
    return Object.fromEntries(entries);
  }
  async function loadMoreSharedAccountsPage(serviceId: string) {
    if (!app.tenant || !serviceId) return;
    const t = encodeURIComponent(app.tenant.name);
    const page = app.sharedAccountsPages?.[serviceId];
    if (!page?.hasMore || app.sectionLoading?.platform) return;
    setSectionLoading("platform", true);
    try {
      const out = await cachedGet(`/api/v1/tenants/${t}/shared-services/${encodeURIComponent(serviceId)}/accounts?${pageRequestParams(page, true).toString()}`);
      const items = out?.items || [];
      app.sharedAccounts = { ...(app.sharedAccounts || {}), [serviceId]: [...((app.sharedAccounts || {})[serviceId] || []), ...items] };
      app.sharedAccountsPages = { ...(app.sharedAccountsPages || {}), [serviceId]: updatePageMeta(out, page, true, 10) };
    } catch (e: any) { setError(e); }
    finally { setSectionLoading("platform", false); }
  }
  async function reloadApplications() {
    const t = encodeURIComponent(app.tenant.name);
    invalidateCache(`/api/v1/tenants/${t}/applications`);
    const page = createPageMeta(app.applicationsPage?.limit || 10);
    const out = await cachedGet(`/api/v1/tenants/${t}/applications?${pageRequestParams(page).toString()}`).catch(() => ({ items: [] }));
    app.applications = out?.items || [];
    app.applicationsPage = updatePageMeta(out, page, false, 10);
  }
  async function reloadAssignments() {
    const t = encodeURIComponent(app.tenant.name);
    invalidateCache(`/api/v1/tenants/${t}/roleAssignments`);
    invalidateCache(`/api/v1/tenants/${t}/managedIdentities`);
    const assignmentsPage = createPageMeta(app.assignmentsPage?.limit || 10);
    const identitiesPage = createPageMeta(app.managedIdentitiesPage?.limit || 10);
    const [assignments, identities] = await Promise.allSettled([
      cachedGet(`/api/v1/tenants/${t}/roleAssignments?${pageRequestParams(assignmentsPage).toString()}`),
      cachedGet(`/api/v1/tenants/${t}/managedIdentities?${pageRequestParams(identitiesPage).toString()}`),
    ]);
    if (assignments.status === "fulfilled") {
      app.assignments = assignments.value?.items || [];
      app.assignmentsPage = updatePageMeta(assignments.value, assignmentsPage, false, 10);
    }
    if (identities.status === "fulfilled") {
      app.managedIdentities = identities.value?.items || [];
      app.managedIdentitiesPage = updatePageMeta(identities.value, identitiesPage, false, 10);
    }
  }

  function parseSharedConfigs(out: any) {
    const configs: Record<string, any> = {};
    for (const item of out?.items || []) {
      if (item?.service) configs[item.service] = item;
    }
    for (const [serviceId, value] of Object.entries(out?.services || {})) {
      if (!configs[serviceId]) {
        configs[serviceId] = { service: serviceId, config: value, version: out?.version || 0, ...(value as any) };
      }
    }
    return configs;
  }
  async function fetchAllGroups(t: string) {
    const lists = await Promise.all((app.projects || []).map(async (p: any) => {
      try {
        const out = await cachedGet(`/api/v1/tenants/${t}/projects/${encodeURIComponent(projectRef(p))}/resourceGroups`);
        return (out?.items || []).map((g: any) => ({ ...g, project: p.name, projectUid: p.uid }));
      } catch { return []; }
    }));
    return lists.flat();
  }
  async function fetchTenantResources(t: string) {
    const params = new URLSearchParams();
    if (app.subscription) params.set("subscription", app.subscription.uid);
    params.set("summary", "true");
    const out = await cachedGet(`/api/v1/tenants/${t}/resources?${params.toString()}`);
    return out?.items || [];
  }
  async function ensureOrgData() {
    if (!app.tenant) return;
    const t = encodeURIComponent(app.tenant.name);
    setSectionLoading("organization", true);
    try {
      const [groups, resources] = await Promise.allSettled([fetchAllGroups(t), fetchTenantResources(t)]);
      if (groups.status === "fulfilled") app.allGroups = groups.value;
      if (resources.status === "fulfilled") app.tenantResources = resources.value;
    } finally { setSectionLoading("organization", false); }
  }
  async function ensureUsersData(append = false) {
    if (!app.tenant) return;
    if (append && (!app.usersPage?.hasMore || app.sectionLoading?.identityUsers)) return;
    const t = encodeURIComponent(app.tenant.name);
    const limit = app.usersPage?.limit || 10;
    const page = append ? app.usersPage : createPageMeta(limit);
    if (!append) app.usersPage = page;
    setSectionLoading("identityUsers", true);
    try {
      const out = await cachedGet(`/api/v1/tenants/${t}/directory/users?${pageRequestParams(page, append).toString()}`);
      const items = out?.items || [];
      app.localUsers = append ? [...(app.localUsers || []), ...items] : items;
      app.usersPage = updatePageMeta(out, page, append, 10);
    } catch {
      if (!append) { app.localUsers = []; app.usersPage = createPageMeta(limit); }
    } finally { setSectionLoading("identityUsers", false); }
  }
  async function ensureGroupsData(append = false) {
    if (!app.tenant) return;
    if (append && (!app.groupsPage?.hasMore || app.sectionLoading?.identityGroups)) return;
    const t = encodeURIComponent(app.tenant.name);
    const limit = app.groupsPage?.limit || 10;
    const page = append ? app.groupsPage : createPageMeta(limit);
    if (!append) app.groupsPage = page;
    setSectionLoading("identityGroups", true);
    try {
      const [groups, principals] = await Promise.allSettled([
        cachedGet(`/api/v1/tenants/${t}/groups?${pageRequestParams(page, append).toString()}`),
        append ? Promise.resolve({ items: app.principals || [] }) : cachedGet(`/api/v1/tenants/${t}/directory/principals?limit=200`),
      ]);
      if (groups.status === "fulfilled") {
        const items = groups.value?.items || [];
        app.principalGroups = append ? [...(app.principalGroups || []), ...items] : items;
        app.groupsPage = updatePageMeta(groups.value, page, append, 10);
      } else if (!append) {
        app.principalGroups = []; app.groupsPage = createPageMeta(limit);
      }
      if (principals.status === "fulfilled") app.principals = principals.value?.items || [];
    } finally { setSectionLoading("identityGroups", false); }
  }
  async function ensureApplicationsData(append = false) {
    if (!app.tenant) return;
    if (append && (!app.applicationsPage?.hasMore || app.sectionLoading?.identityApplications)) return;
    const t = encodeURIComponent(app.tenant.name);
    const limit = app.applicationsPage?.limit || 10;
    const page = append ? app.applicationsPage : createPageMeta(limit);
    if (!append) app.applicationsPage = page;
    setSectionLoading("identityApplications", true);
    try {
      const out = await cachedGet(`/api/v1/tenants/${t}/applications?${pageRequestParams(page, append).toString()}`);
      const items = out?.items || [];
      app.applications = append ? [...(app.applications || []), ...items] : items;
      app.applicationsPage = updatePageMeta(out, page, append, 10);
    } catch {
      if (!append) { app.applications = []; app.applicationsPage = createPageMeta(limit); }
    } finally { setSectionLoading("identityApplications", false); }
  }
  async function ensureRolesData(append = false) {
    if (!app.tenant) return;
    if (append && (!app.assignmentsPage?.hasMore || app.sectionLoading?.identityRoles)) return;
    const t = encodeURIComponent(app.tenant.name);
    const limit = app.assignmentsPage?.limit || 10;
    const page = append ? app.assignmentsPage : createPageMeta(limit);
    if (!append) app.assignmentsPage = page;
    setSectionLoading("identityRoles", true);
    try {
      const [assignments, roles, principals, groups, resources] = await Promise.allSettled([
        cachedGet(`/api/v1/tenants/${t}/roleAssignments?${pageRequestParams(page, append).toString()}`),
        append ? Promise.resolve(null) : cachedGet("/api/v1/roles"),
        append ? Promise.resolve(null) : cachedGet(`/api/v1/tenants/${t}/directory/principals?limit=200`),
        append ? Promise.resolve(null) : fetchAllGroups(t),
        append ? Promise.resolve(null) : fetchTenantResources(t),
      ]);
      if (assignments.status === "fulfilled") {
        const items = assignments.value?.items || [];
        app.assignments = append ? [...(app.assignments || []), ...items] : items;
        app.assignmentsPage = updatePageMeta(assignments.value, page, append, 10);
      } else if (!append) {
        app.assignments = []; app.assignmentsPage = createPageMeta(limit);
      }
      if (roles.status === "fulfilled" && roles.value) app.roles = roles.value?.items || [];
      if (principals.status === "fulfilled" && principals.value) app.principals = principals.value?.items || [];
      if (groups.status === "fulfilled" && groups.value) app.allGroups = groups.value;
      if (resources.status === "fulfilled" && resources.value) app.tenantResources = resources.value;
    } finally { setSectionLoading("identityRoles", false); }
  }
  async function ensureManagedIdentitiesData(append = false) {
    if (!app.tenant) return;
    if (append && (!app.managedIdentitiesPage?.hasMore || app.sectionLoading?.identityManagedIdentities)) return;
    const t = encodeURIComponent(app.tenant.name);
    const limit = app.managedIdentitiesPage?.limit || 10;
    const page = append ? app.managedIdentitiesPage : createPageMeta(limit);
    if (!append) app.managedIdentitiesPage = page;
    setSectionLoading("identityManagedIdentities", true);
    try {
      const [ids, groups, roles, orgGroups, resources] = await Promise.allSettled([
        cachedGet(`/api/v1/tenants/${t}/managedIdentities?${pageRequestParams(page, append).toString()}`),
        append ? Promise.resolve(null) : cachedGet(`/api/v1/tenants/${t}/groups?limit=200`),
        append ? Promise.resolve(null) : cachedGet("/api/v1/roles"),
        append ? Promise.resolve(null) : fetchAllGroups(t),
        append ? Promise.resolve(null) : fetchTenantResources(t),
      ]);
      if (ids.status === "fulfilled") {
        const items = ids.value?.items || [];
        app.managedIdentities = append ? [...(app.managedIdentities || []), ...items] : items;
        app.managedIdentitiesPage = updatePageMeta(ids.value, page, append, 10);
      } else if (!append) {
        app.managedIdentities = []; app.managedIdentitiesPage = createPageMeta(limit);
      }
      if (groups.status === "fulfilled" && groups.value) app.principalGroups = groups.value?.items || [];
      if (roles.status === "fulfilled" && roles.value) app.roles = roles.value?.items || [];
      if (orgGroups.status === "fulfilled" && orgGroups.value) app.allGroups = orgGroups.value;
      if (resources.status === "fulfilled" && resources.value) app.tenantResources = resources.value;
    } finally { setSectionLoading("identityManagedIdentities", false); }
  }
  async function ensureVaultData(append = false) {
    if (!app.tenant) return;
    if (append && (!app.vaultPage?.hasMore || app.sectionLoading?.vault)) return;
    const limit = app.vaultPage?.limit || 10;
    const page = append ? app.vaultPage : createPageMeta(limit);
    if (!append) {
      app.vaultPage = page;
      app.vaultError = "";
      app.vaultErrorStatus = 0;
    }
    setSectionLoading("vault", true);
    try {
      const out = await api.get(keyVaultInventoryPath(app.tenant.name, `?${pageRequestParams(page, append).toString()}`));
      const items = out?.items || [];
      app.keyVaults = append ? [...(app.keyVaults || []), ...items] : items;
      app.vaultSets = app.keyVaults;
      app.vaultPage = updatePageMeta(out, page, append, 10);
      app.vaultError = "";
      app.vaultErrorStatus = 0;
    } catch (e: any) {
      if (!append) {
        app.keyVaults = [];
        app.vaultSets = [];
        app.vaultPage = createPageMeta(limit);
        app.vaultError = e?.message || String(e);
        app.vaultErrorStatus = typeof e?.status === "number" ? e.status : 0;
      }
    } finally { setSectionLoading("vault", false); }
  }
  async function ensureSettingsData() {
    setSectionLoading("platformSettings", true);
    try {
      const out = await cachedGet("/api/v1/settings");
      app.settings = out?.sections || {};
    } catch { app.settings = {}; }
    finally { setSectionLoading("platformSettings", false); }
  }
  async function ensurePlatformData() {
    if (!app.tenant) return;
    const t = encodeURIComponent(app.tenant.name);
    const meetingsPage = createPageMeta(app.sharedMeetingsPage?.limit || 10);
    app.sharedMeetingsPage = meetingsPage;
    setSectionLoading("platform", true);
    try {
      const [services, access, meetings, configs, accounts, health, pki, dbStatus] = await Promise.allSettled([
        cachedGet("/api/v1/platform/services"),
        cachedGet(`/api/v1/tenants/${t}/shared-services/access`),
        cachedGet(`/api/v1/tenants/${t}/shared-services/meet/meetings?${pageRequestParams(meetingsPage).toString()}`),
        cachedGet(`/api/v1/tenants/${t}/shared-services/config`),
        loadSharedAccounts(t),
        cachedGet("/api/v1/health"),
        cachedGet("/api/v1/pki/status"),
        cachedGet(`/api/v1/tenants/${t}/dbstudio/status`),
      ]);
      if (services.status === "fulfilled") app.platformServices = services.value?.items || [];
      if (access.status === "fulfilled") {
        app.sharedAccess = access.value?.items || [];
        app.sharedPrincipalUid = access.value?.principalUid || "";
      } else { app.sharedAccess = []; app.sharedPrincipalUid = ""; }
      if (meetings.status === "fulfilled") {
        app.sharedMeetings = meetings.value?.items || [];
        app.sharedMeetingsPage = updatePageMeta(meetings.value, meetingsPage, false, 10);
      } else {
        app.sharedMeetings = []; app.sharedMeetingsPage = createPageMeta(10);
      }
      if (configs.status === "fulfilled") app.sharedConfigs = parseSharedConfigs(configs.value);
      if (accounts.status === "fulfilled") app.sharedAccounts = accounts.value || {};
      if (health.status === "fulfilled") app.platformHealth = health.value || null;
      if (pki.status === "fulfilled") app.pkiStatus = pki.value || null;
      if (dbStatus.status === "fulfilled") app.dbstudio = dbStatus.value || null;
      app.dbstudioConnections = [];
      if (app.dbstudio?.config?.enabled && (app.sharedAccess || []).some((a: any) => a.serviceId === "dbstudio" && a.canUse)) {
        try {
          app.dbstudioConnections = (await cachedGet(`/api/v1/tenants/${t}/dbstudio/connections`))?.items || [];
        } catch { app.dbstudioConnections = []; }
      }
    } finally { setSectionLoading("platform", false); }
  }
  async function ensureVpnData() {
    if (!app.tenant) return;
    if (app.sectionLoading?.vpn) return;
    const t = encodeURIComponent(app.tenant.name);
    const accountsPage = createPageMeta(app.sharedAccountsPages?.vpn?.limit || 10);
    app.sharedAccountsPages = { ...(app.sharedAccountsPages || {}), vpn: accountsPage };
    setSectionLoading("vpn", true);
    try {
      const [services, access, accounts] = await Promise.allSettled([
        cachedGet("/api/v1/platform/services"),
        cachedGet(`/api/v1/tenants/${t}/shared-services/access`),
        cachedGet(`/api/v1/tenants/${t}/shared-services/vpn/accounts?${pageRequestParams(accountsPage).toString()}`),
      ]);
      if (services.status === "fulfilled") app.platformServices = services.value?.items || [];
      if (access.status === "fulfilled") {
        app.sharedAccess = access.value?.items || [];
        app.sharedPrincipalUid = access.value?.principalUid || "";
      } else { app.sharedAccess = []; app.sharedPrincipalUid = ""; }
      if (accounts.status === "fulfilled") {
        app.sharedAccounts = { ...(app.sharedAccounts || {}), vpn: accounts.value?.items || [] };
        app.sharedAccountsPages = { ...(app.sharedAccountsPages || {}), vpn: updatePageMeta(accounts.value, accountsPage, false, 10) };
      }
      const vpnAccess = (app.sharedAccess || []).find((a: any) => a.serviceId === "vpn");
      if (app.me?.kind === "user" && vpnAccess?.canConnect) {
        try { app.vpnPeers = (await cachedGet(`/api/v1/tenants/${t}/shared-services/vpn/peers`))?.items || []; }
        catch { app.vpnPeers = []; }
      } else {
        app.vpnPeers = [];
      }
      app.vpnLoaded = true;
    } finally { setSectionLoading("vpn", false); }
  }
  async function runResourceSearch(query = app.resourceQuery, type = app.resourceTypeFilter, append = false) {
    if (!app.tenant) return;
    const nextQuery = String(query ?? "");
    const nextType = String(type ?? "");
    if (append) {
      if (resourceSearchTimer || app.resourcesLoading) return;
      if ((app.resourcePage?.query ?? "") !== nextQuery || (app.resourcePage?.type ?? "") !== nextType) return;
    } else if (resourceSearchTimer) {
      clearTimeout(resourceSearchTimer);
      resourceSearchTimer = null;
    }
    const limit = app.resourcePage?.limit || 25;
    if (!append) app.resourcePage = createResourcePage(limit, nextQuery, nextType);
    const params = resourceRequestParams({
      page: app.resourcePage,
      append,
      query: nextQuery,
      type: nextType,
      subscriptionUid: app.subscription?.uid,
      limit,
    });
    if (!params) return;
    resourceSearchAbort?.abort();
    const controller = new AbortController();
    resourceSearchAbort = controller;
    const seq = ++resourceSearchSeq;
    app.resourceQuery = nextQuery;
    app.resourceTypeFilter = nextType;
    app.resourcesLoading = true;
    const previousPage = app.resourcePage;
    try {
      const out = await api.get(`${base()}/resources?${params.toString()}`, { signal: controller.signal });
      if (seq !== resourceSearchSeq) return;
      const items = out?.items || [];
      app.resourceResults = append ? [...(app.resourceResults || []), ...items] : items;
      app.resourcePage = resourcePageFromResponse(out, { previous: previousPage, append, query: nextQuery, type: nextType, limit });
    } catch (e: any) {
      if (e?.name === "AbortError") return;
      if (seq === resourceSearchSeq) setError(e);
    } finally {
      if (seq === resourceSearchSeq) app.resourcesLoading = false;
    }
  }
  async function loadRouteData() {
    const name = app.route.name;
    if (name === "overview") {
      await ensureOrgData();
      if (app.projects?.[0]) {
        try {
          const t = encodeURIComponent(app.tenant.name);
          const out = await cachedGet(`/api/v1/tenants/${t}/projects/${encodeURIComponent(projectRef(app.projects[0]))}/operations?limit=10`);
          app.operations = out?.items || [];
        } catch { app.operations = []; }
      }
    } else if (name === "resources") {
      app.resourceQuery = app.route.q || "";
      app.resourceTypeFilter = app.route.type || "";
      app.globalQuery = app.resourceQuery;
      await actions.searchResourcesNow(app.resourceQuery, app.resourceTypeFilter);
    } else if (name === "resource" && app.route.uid) {
      await actions.loadResourceDetail(app.route.uid);
    } else if (name === "resourceCreate" || name === "projects" || name === "project") {
      await ensureOrgData();
    } else if (name === "architecture") {
      app.architectureSelectedId = app.route.select || "";
      app.architectureMode = app.route.mode || "logical";
      await actions.loadArchitecture();
    } else if (name === "identityUsers") {
      await ensureUsersData();
    } else if (name === "identityGroups") {
      await ensureGroupsData();
    } else if (name === "identityApplications") {
      await ensureApplicationsData();
    } else if (name === "identityApplication" && app.route.clientId) {
      app.selectedApplication = null;
      await actions.loadApplication(app.route.clientId);
    } else if (name === "identityRoles") {
      await ensureRolesData();
    } else if (name === "identityManagedIdentities") {
      await ensureManagedIdentitiesData();
    } else if (name === "vault") {
      await ensureVaultData();
    } else if (name === "vpn") {
      await ensureVpnData();
    } else if (name === "platformServices") {
      await ensurePlatformData();
      if (app.route.service === "vpn") await ensureVpnData();
    } else if (name === "platformMessagingDNS") {
      // La messagerie et les zones DNS sont chargées à la demande depuis l'écran dédié.
    } else if (name === "platformSettings") {
      await ensureSettingsData();
    } else if (name === "platformActivity") {
      if (!app.activityProject || !(app.projects || []).some((p: any) => p.name === app.activityProject)) {
        app.activityProject = app.projects?.[0]?.name || "";
      }
      if (app.activityProject) await actions.loadActivity(app.activityProject);
    }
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
        await actions.refreshAll();
      } catch (e: any) { app.loginError = e.message || String(e); }
      finally { app.clientSecret = ""; app.busy = false; }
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
        const currentLocation = window.location.pathname + window.location.search;
        const begin = await fetch("/api/v1/auth/passkey/begin", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ returnTo: currentLocation }) });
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
        if (typeof finishData?.redirect === "string" && finishData.redirect && finishData.redirect !== currentLocation) {
          window.location.assign(finishData.redirect);
          return;
        }
        await actions.refreshAll();
      } catch (e: any) { app.loginError = e?.message || String(e); }
      finally { app.busy = false; }
    },
    async logout(note = "Déconnecté.") {
      clearError();
      app.notice = "";
      if (app.bearer) {
        try {
          await fetch("/api/v1/auth/token/revoke", { method: "POST", headers: { Authorization: `Bearer ${app.bearer}` } });
        } catch { /* le jeton reste effacé côté client */ }
      }
      if (app.csrf) {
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
      purgeSecrets();
      invalidateCache();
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
        const [subsRes, catalogRes] = await Promise.allSettled([
          api.get(`/api/v1/tenants/${t}/subscriptions`),
          api.get("/api/v1/catalog"),
        ]);
        app.subscriptions = subsRes.status === "fulfilled" ? (subsRes.value?.items || []) : [];
        app.catalog = catalogRes.status === "fulfilled" ? (catalogRes.value?.items || []) : [];
        if (!app.subscription || !app.subscriptions.some((s: any) => s.uid === app.subscription.uid)) {
          app.subscription = app.subscriptions.find((s: any) => s.name === "default") || app.subscriptions[0] || null;
        }
        if (app.subscription) {
          try {
            app.projects = (await api.get(`/api/v1/tenants/${t}/subscriptions/${encodeURIComponent(app.subscription.uid)}/projects`)).items || [];
          } catch { app.projects = []; }
        } else {
          app.projects = [];
        }
        app.loading = false;
        await actions.applyLocation();
      } catch (e: any) { setError(e); }
      finally { app.loading = false; }
    },
    async refreshSharedServices() {
      if (!app.tenant) return;
      const t = encodeURIComponent(app.tenant.name);
      invalidateCache(`/api/v1/tenants/${t}/shared-services`);
      invalidateCache("/api/v1/platform/services");
      const meetingsPage = createPageMeta(app.sharedMeetingsPage?.limit || 10);
      app.sharedMeetingsPage = meetingsPage;
      const [accessRes, meetingsRes, accountsRes, configsRes, peersRes] = await Promise.allSettled([
        cachedGet(`/api/v1/tenants/${t}/shared-services/access`),
        cachedGet(`/api/v1/tenants/${t}/shared-services/meet/meetings?${pageRequestParams(meetingsPage).toString()}`),
        loadSharedAccounts(t),
        cachedGet(`/api/v1/tenants/${t}/shared-services/config`),
        app.me?.kind === "user" ? cachedGet(`/api/v1/tenants/${t}/shared-services/vpn/peers`) : Promise.resolve({ items: [] }),
      ]);
      if (accessRes.status === "fulfilled") {
        app.sharedAccess = accessRes.value?.items || [];
        app.sharedPrincipalUid = accessRes.value?.principalUid || "";
      } else { app.sharedAccess = []; app.sharedPrincipalUid = ""; }
      if (meetingsRes.status === "fulfilled") {
        app.sharedMeetings = meetingsRes.value?.items || [];
        app.sharedMeetingsPage = updatePageMeta(meetingsRes.value, meetingsPage, false, 10);
      } else { app.sharedMeetings = []; app.sharedMeetingsPage = createPageMeta(10); }
      if (accountsRes.status === "fulfilled") app.sharedAccounts = accountsRes.value || {};
      app.sharedConfigs = configsRes.status === "fulfilled" ? parseSharedConfigs(configsRes.value) : {};
      if (app.me?.kind === "user" && (app.sharedAccess || []).some((a: any) => a.serviceId === "vpn" && a.canConnect)) {
        app.vpnPeers = peersRes.status === "fulfilled" ? (peersRes.value?.items || []) : [];
      } else {
        app.vpnPeers = [];
      }
      app.vpnLoaded = true;
    },
    async loadVpn() {
      if (!app.tenant) return;
      if (app.vpnLoaded && !app.sectionLoading?.vpn) return;
      await ensureVpnData();
    },
    async loadMoreSharedMeetings() {
      if (!app.tenant) return;
      const page = app.sharedMeetingsPage;
      if (!page?.hasMore || app.sectionLoading?.platform) return;
      const t = encodeURIComponent(app.tenant.name);
      setSectionLoading("platform", true);
      try {
        const out = await cachedGet(`/api/v1/tenants/${t}/shared-services/meet/meetings?${pageRequestParams(page, true).toString()}`);
        app.sharedMeetings = [...(app.sharedMeetings || []), ...(out?.items || [])];
        app.sharedMeetingsPage = updatePageMeta(out, page, true, 10);
      } catch (e: any) { setError(e); }
      finally { setSectionLoading("platform", false); }
    },
    async refreshVPNPeers() {
      if (!app.tenant) return;
      const t = encodeURIComponent(app.tenant.name);
      invalidateCache(`/api/v1/tenants/${t}/shared-services/vpn/peers`);
      try { app.vpnPeers = (await cachedGet(`/api/v1/tenants/${t}/shared-services/vpn/peers`)).items || []; app.vpnLoaded = true; }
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
        invalidateCache(`/api/v1/tenants/${t}/shared-services/vpn/peers`);
        invalidateCache(`/api/v1/tenants/${t}/shared-services/vpn/accounts`);
        await actions.refreshVPNPeers();
        return out;
      } catch (e: any) { setError(e); return null; }
      finally { app.busy = false; }
    },
    async loadVPNPeerConfig(peerId: string) {
      if (!app.tenant) return null;
      clearError();
      const scope = captureSecretRequest("vpn");
      try {
        const t = encodeURIComponent(app.tenant.name);
        const out = await api.get(`/api/v1/tenants/${t}/shared-services/vpn/peers/${encodeURIComponent(peerId)}/config`);
        if (!secretRequestIsCurrent(scope, "vpn")) return null;
        app.vpnPeerConfig = out;
        return out;
      } catch (e: any) {
        if (!secretRequestIsCurrent(scope, "vpn")) return null;
        app.vpnPeerConfig = null; setError(e); return null;
      }
    },
    async revokeVPNPeer(peerId: string) {
      if (!app.tenant) return;
      app.busy = true; clearError(); app.notice = "";
      try {
        const t = encodeURIComponent(app.tenant.name);
        await api.del(`/api/v1/tenants/${t}/shared-services/vpn/peers/${encodeURIComponent(peerId)}`);
        if (app.vpnPeerConfig?.id === peerId) app.vpnPeerConfig = null;
        app.notice = `Pair VPN ${peerId} révoqué`;
        invalidateCache(`/api/v1/tenants/${t}/shared-services/vpn/peers`);
        await actions.refreshVPNPeers();
      } catch (e: any) { setError(e); }
      finally { app.busy = false; }
    },
    confirmRevokeVPNPeer(peer: any) {
      const label = peer?.name ? `${peer.name} (${peer.id})` : peer?.id;
      actions.askConfirm("Révoquer le pair VPN", `Révoquer l'accès WireGuard ${label} ? La clé privée ne sera plus valide.`, async () => { await actions.revokeVPNPeer(peer.id); }, "Révoquer");
    },
    clearVPNPeerConfig() { app.vpnPeerConfig = null; },
    clearIssuedCredential() { app.issuedCredential = null; },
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
    async createSharedMeeting(input: any) {
      if (!app.tenant) return null;
      const draft = typeof input === "string" ? { title: input } : (input || {});
      const { payload, error } = buildMeetCreatePayload(draft);
      if (error) { setError(new Error(error)); return null; }
      app.busy = true; clearError(); app.notice = "";
      const scope = captureSecretRequest("meet");
      try {
        const t = encodeURIComponent(app.tenant.name);
        const meeting = await api.post(`/api/v1/tenants/${t}/shared-services/meet/meetings`, payload);
        const applied = secretRequestGuard.applyIfCurrent(scope, secretRequestScope("meet"), () => {
          app.createdMeeting = meeting;
          app.notice = "Réunion MiniCloud Meet créée";
        });
        if (!applied) return null;
        invalidateCache(`/api/v1/tenants/${t}/shared-services`);
        await actions.refreshSharedServices();
        return meeting;
      } catch (e: any) {
        if (secretRequestIsCurrent(scope, "meet")) setError(e);
        return null;
      }
      finally { app.busy = false; }
    },
    async loadSharedMeeting(uid: string) {
      if (!app.tenant || !uid) return null;
      clearError();
      const scope = captureSecretRequest("meet");
      try {
        const t = encodeURIComponent(app.tenant.name);
        const meeting = await api.get(`/api/v1/tenants/${t}/shared-services/meet/meetings/${encodeURIComponent(uid)}`);
        if (!secretRequestIsCurrent(scope, "meet")) return null;
        app.selectedMeeting = meeting;
        return meeting;
      } catch (e: any) {
        if (!secretRequestIsCurrent(scope, "meet")) return null;
        app.selectedMeeting = null; setError(e); return null;
      }
    },
    async updateSharedMeeting(uid: string, input: any) {
      if (!app.tenant || !uid) return null;
      const { payload, error } = buildMeetPatchPayload(input || {});
      if (error) { setError(new Error(error)); return null; }
      app.busy = true; clearError(); app.notice = "";
      try {
        const t = encodeURIComponent(app.tenant.name);
        const meeting = await api.patch(`/api/v1/tenants/${t}/shared-services/meet/meetings/${encodeURIComponent(uid)}`, payload);
        if (meeting) {
          app.selectedMeeting = meeting;
          app.sharedMeetings = (app.sharedMeetings || []).map((item: any) => item.uid === uid ? { ...item, ...meeting } : item);
          if (app.createdMeeting?.uid === uid) {
            app.createdMeeting = { ...app.createdMeeting, ...meeting, moderatorJwt: app.createdMeeting.moderatorJwt, moderatorUrl: app.createdMeeting.moderatorUrl };
          }
        }
        invalidateCache(`/api/v1/tenants/${t}/shared-services`);
        app.notice = "Réunion MiniCloud Meet mise à jour";
        return meeting;
      } catch (e: any) { setError(e); return null; }
      finally { app.busy = false; }
    },
    async revokeSharedMeeting(uid: string) {
      if (!app.tenant || !uid) return;
      app.busy = true; clearError(); app.notice = "";
      try {
        const t = encodeURIComponent(app.tenant.name);
        await api.del(`/api/v1/tenants/${t}/shared-services/meet/meetings/${encodeURIComponent(uid)}`);
        if (app.selectedMeeting?.uid === uid) app.selectedMeeting = null;
        if (app.createdMeeting?.uid === uid) app.createdMeeting = null;
        if (app.meetLobby?.uid === uid) actions.clearMeetLobby();
        invalidateCache(`/api/v1/tenants/${t}/shared-services`);
        app.notice = `Réunion ${uid} révoquée`;
        await actions.refreshSharedServices();
      } catch (e: any) { setError(e); }
      finally { app.busy = false; }
    },
    clearSelectedMeeting() { app.selectedMeeting = null; },
    clearCreatedMeeting() {
      secretRequestGuard.invalidate();
      app.createdMeeting = null;
    },
    clearMeetLobby() {
      app.meetLobby = { uid: "", available: false, lobbyModeration: false, capability: "lobbyModeration", requests: [], reason: "", error: "", loaded: false, loading: false };
    },
    async loadMeetLobby(uid: string, options: any = {}) {
      if (!app.tenant || !uid) return null;
      const previous = app.meetLobby;
      const same = previous?.uid === uid;
      app.meetLobby = {
        ...(same ? previous : { uid, available: false, lobbyModeration: false, capability: "lobbyModeration", requests: [], reason: "", error: "", loaded: false }),
        uid,
        loading: true,
        error: "",
      };
      try {
        const t = encodeURIComponent(app.tenant.name);
        const out = await api.get(`/api/v1/tenants/${t}/shared-services/meet/meetings/${encodeURIComponent(uid)}/lobby`);
        if (app.meetLobby?.uid !== uid) return null;
        app.meetLobby = { ...normalizeMeetLobbyResponse(out, uid), loading: false, error: "" };
        return app.meetLobby;
      } catch (e: any) {
        if (app.meetLobby?.uid !== uid) return null;
        app.meetLobby = {
          ...(same ? previous : { uid, available: false, lobbyModeration: false, capability: "lobbyModeration", requests: [], reason: "lobby_moderation_unavailable" }),
          uid,
          loading: false,
          loaded: true,
          error: describeMeetLobbyError(e),
        };
        if (!options.silent) setError(e);
        return null;
      }
    },
    async approveMeetLobby(uid: string, requestId: string) {
      if (!app.tenant || !uid || !requestId) return false;
      clearError();
      app.busy = true; app.notice = "";
      try {
        const t = encodeURIComponent(app.tenant.name);
        await api.post(`/api/v1/tenants/${t}/shared-services/meet/meetings/${encodeURIComponent(uid)}/lobby/${encodeURIComponent(requestId)}/approve`);
        if (app.meetLobby?.uid === uid) {
          app.meetLobby = {
            ...app.meetLobby,
            requests: (app.meetLobby.requests || []).filter((item: any) => item.id !== requestId),
            error: "",
          };
        }
        app.notice = "Invité admis dans la réunion";
        await actions.loadMeetLobby(uid, { silent: true });
        return true;
      } catch (e: any) {
        if (app.meetLobby?.uid === uid) {
          app.meetLobby = { ...app.meetLobby, error: describeMeetLobbyError(e) };
        } else { setError(e); }
        return false;
      } finally { app.busy = false; }
    },
    async denyMeetLobby(uid: string, requestId: string) {
      if (!app.tenant || !uid || !requestId) return false;
      clearError();
      app.busy = true; app.notice = "";
      try {
        const t = encodeURIComponent(app.tenant.name);
        await api.post(`/api/v1/tenants/${t}/shared-services/meet/meetings/${encodeURIComponent(uid)}/lobby/${encodeURIComponent(requestId)}/deny`);
        if (app.meetLobby?.uid === uid) {
          app.meetLobby = {
            ...app.meetLobby,
            requests: (app.meetLobby.requests || []).filter((item: any) => item.id !== requestId),
            error: "",
          };
        }
        app.notice = "Invité refusé";
        await actions.loadMeetLobby(uid, { silent: true });
        return true;
      } catch (e: any) {
        if (app.meetLobby?.uid === uid) {
          app.meetLobby = { ...app.meetLobby, error: describeMeetLobbyError(e) };
        } else { setError(e); }
        return false;
      } finally { app.busy = false; }
    },
    expireMeetArtifacts(nowMs = Date.now()) {
      let changed = false;
      if (app.createdMeeting && isMeetingExpired(app.createdMeeting, nowMs)) {
        secretRequestGuard.invalidate();
        app.createdMeeting = null;
        changed = true;
      }
      if (app.selectedMeeting && isMeetingExpired(app.selectedMeeting, nowMs)) {
        app.selectedMeeting = null;
        changed = true;
      }
      if (Array.isArray(app.sharedMeetings)) {
        const active = filterActiveMeetings(app.sharedMeetings, nowMs);
        if (active.length !== app.sharedMeetings.length) {
          app.sharedMeetings = active;
          changed = true;
        }
      }
      if (app.meetLobby?.uid && (app.createdMeeting?.uid !== app.meetLobby.uid) && (app.selectedMeeting?.uid !== app.meetLobby.uid)) {
        app.meetLobby = { uid: "", available: false, lobbyModeration: false, capability: "lobbyModeration", requests: [], reason: "", error: "", loaded: false, loading: false };
      }
      return changed;
    },
    confirmRevokeSharedMeeting(meeting: any) {
      const label = meeting?.title ? `${meeting.title} (${meeting.uid})` : meeting?.uid;
      actions.askConfirm("Révoquer la réunion", `Révoquer la réunion Meet ${label} ? Le lien invité et le JWT modérateur ne seront plus valides.`, async () => { await actions.revokeSharedMeeting(meeting?.uid); }, "Révoquer");
    },
    clearPlatformSecrets() {
      invalidateOneTimePlatformSecrets();
    },
    clearNotifyTokenSecret() {
      secretRequestGuard.invalidate();
      app.notifyTokenSecret = null;
    },
    clearNotifyAppPassword() {
      secretRequestGuard.invalidate();
      app.notifyAppPassword = null;
    },
    clearChatCredential() {
      secretRequestGuard.invalidate();
      app.chatCredential = null;
      app.chatCredentialError = "";
      app.chatCredentialLoading = false;
    },
    async loadChatMe(force = false) {
      if (!app.tenant || app.me?.kind !== "user") return null;
      if (app.chatMeLoading || (app.chatMe && !force)) return app.chatMe;
      app.chatMeLoading = true;
      app.chatMeError = "";
      const scope = captureSecretRequest("chat");
      try {
        const t = encodeURIComponent(app.tenant.name);
        const out = await api.get(`/api/v1/tenants/${t}/shared-services/chat/me`);
        const applied = secretRequestGuard.applyIfCurrent(scope, secretRequestScope("chat"), () => {
          app.chatMe = out || null;
        });
        return applied ? app.chatMe : null;
      } catch (e: any) {
        if (!secretRequestIsCurrent(scope, "chat")) return null;
        app.chatMe = null;
        app.chatMeError = describeChatCredentialError(e);
        return null;
      } finally {
        if (secretRequestGuard.epoch === scope.epoch) app.chatMeLoading = false;
      }
    },
    clearBrokerCredential() {
      secretRequestGuard.invalidate();
      app.brokerCredential = null;
      app.brokerCredentialError = "";
      app.brokerCredentialLoading = false;
      app.brokerMeLoading = false;
    },
    async loadBrokerMe(force = false) {
      if (!app.tenant || app.me?.kind !== "user") return null;
      if (app.brokerMeLoading || (app.brokerMe && !force)) return app.brokerMe;
      app.brokerMeLoading = true;
      const scope = captureSecretRequest("broker");
      try {
        const t = encodeURIComponent(app.tenant.name);
        const out = await api.get(`/api/v1/tenants/${t}/shared-services/broker/me`);
        const applied = secretRequestGuard.applyIfCurrent(scope, secretRequestScope("broker"), () => {
          app.brokerMe = out || null;
        });
        return applied ? app.brokerMe : null;
      } catch (e: any) {
        if (!secretRequestIsCurrent(scope, "broker")) return null;
        app.brokerMe = { available: false, error: describeBrokerCredentialError(e) };
        return app.brokerMe;
      } finally {
        if (secretRequestGuard.epoch === scope.epoch) app.brokerMeLoading = false;
      }
    },
    async revealBrokerCredential() {
      if (!app.tenant) return null;
      if (app.me?.kind !== "user") {
        app.brokerCredentialError = "L'accès Message Broker est réservé aux comptes utilisateur actifs.";
        return null;
      }
      app.brokerCredentialLoading = true;
      app.brokerCredentialError = "";
      app.brokerCredential = null;
      clearError(); app.notice = "";
      const scope = captureSecretRequest("broker");
      try {
        const t = encodeURIComponent(app.tenant.name);
        const out = await api.get(`/api/v1/tenants/${t}/shared-services/broker/credential`);
        const applied = secretRequestGuard.applyIfCurrent(scope, secretRequestScope("broker"), () => {
          app.brokerCredential = { ...(out || {}), operation: "revealed" };
          app.notice = "Mot de passe Message Broker affiché : ne le partagez pas";
          if (app.brokerMe) app.brokerMe = { ...app.brokerMe, hasPassword: true };
        });
        return applied ? out : null;
      } catch (e: any) {
        if (!secretRequestIsCurrent(scope, "broker")) return null;
        app.brokerCredential = null;
        app.brokerCredentialError = describeBrokerCredentialError(e);
        return null;
      } finally {
        if (secretRequestGuard.epoch === scope.epoch) app.brokerCredentialLoading = false;
      }
    },
    async rotateBrokerPassword() {
      if (!app.tenant) return null;
      if (app.me?.kind !== "user") {
        app.brokerCredentialError = "L'accès Message Broker est réservé aux comptes utilisateur actifs.";
        return null;
      }
      app.brokerCredentialLoading = true;
      app.brokerCredentialError = "";
      app.brokerCredential = null;
      clearError(); app.notice = "";
      const scope = captureSecretRequest("broker");
      try {
        const t = encodeURIComponent(app.tenant.name);
        const out = await api.post(`/api/v1/tenants/${t}/shared-services/broker/application-password`, {});
        const applied = secretRequestGuard.applyIfCurrent(scope, secretRequestScope("broker"), () => {
          app.brokerCredential = { ...(out || {}), operation: "rotated" };
          app.notice = "Mot de passe Message Broker rotationné : l'ancien mot de passe est invalidé";
          if (app.brokerMe) app.brokerMe = { ...app.brokerMe, hasPassword: true };
        });
        return applied ? out : null;
      } catch (e: any) {
        if (!secretRequestIsCurrent(scope, "broker")) return null;
        app.brokerCredential = null;
        app.brokerCredentialError = describeBrokerCredentialError(e);
        return null;
      } finally {
        if (secretRequestGuard.epoch === scope.epoch) app.brokerCredentialLoading = false;
      }
    },
    async ensureServiceAccess(serviceId = "") {
      if (!app.tenant) return;
      const t = encodeURIComponent(app.tenant.name);
      const pending: Promise<void>[] = [];
      if (!(app.platformServices || []).length) {
        pending.push(cachedGet("/api/v1/platform/services").then((out) => { app.platformServices = out?.items || []; }).catch(() => {}));
      }
      if (!(app.sharedAccess || []).length) {
        pending.push(cachedGet(`/api/v1/tenants/${t}/shared-services/access`).then((out) => {
          app.sharedAccess = out?.items || [];
          app.sharedPrincipalUid = out?.principalUid || "";
        }).catch(() => {}));
      }
      await Promise.all(pending);
      if (app.me?.kind !== "user") return;
      const notifyIds = serviceId ? [serviceId] : ["gotify", "ntfy"];
      for (const sid of notifyIds) {
        if (sid !== "gotify" && sid !== "ntfy") continue;
        const access = (app.sharedAccess || []).find((a: any) => a.serviceId === sid);
        if (access && (access.canUse || access.canCreate || access.canConnect || access.canManageOwn)) {
          await actions.loadNotifySelf(sid);
        }
      }
      if ((!serviceId || serviceId === "dbstudio") && !app.dbstudio) {
        try { app.dbstudio = await cachedGet(`/api/v1/tenants/${t}/dbstudio/status`); } catch { /* optionnel */ }
      }
    },
    async loadNotifySelf(serviceId: string, force = false) {
      if (!app.tenant || app.me?.kind !== "user") return;
      if (serviceId !== "gotify" && serviceId !== "ntfy") return;
      const current = app.notifySelf?.[serviceId];
      if (!force && (current?.loading || current?.loaded)) return;
      const t = encodeURIComponent(app.tenant.name);
      app.notifySelf = { ...(app.notifySelf || {}), [serviceId]: { ...(current || {}), loading: true, error: "" } };
      try {
        const [me, tokensOut] = await Promise.all([
          api.get(`/api/v1/tenants/${t}/shared-services/${serviceId}/me`),
          api.get(`/api/v1/tenants/${t}/shared-services/${serviceId}/tokens`),
        ]);
        const tokens = extractNotifyTokenList(tokensOut, me);
        app.notifySelf = { ...(app.notifySelf || {}), [serviceId]: { loading: false, loaded: true, error: "", me: me || null, tokens } };
      } catch (e: any) {
        const message = describeNotifyError(e);
        app.notifySelf = { ...(app.notifySelf || {}), [serviceId]: { ...(app.notifySelf?.[serviceId] || {}), loading: false, loaded: true, error: message } };
      }
    },
    async refreshNotifySelf(serviceId: string) {
      if (!app.tenant || (serviceId !== "gotify" && serviceId !== "ntfy")) return;
      const t = encodeURIComponent(app.tenant.name);
      invalidateCache(`/api/v1/tenants/${t}/shared-services`);
      await actions.loadNotifySelf(serviceId, true);
    },
    async createNotifyToken(serviceId: string, label = "") {
      if (!app.tenant || app.me?.kind !== "user") return null;
      if (serviceId !== "gotify" && serviceId !== "ntfy") return null;
      app.busy = true; clearError(); app.notice = "";
      app.notifyTokenSecret = null;
      const scope = captureSecretRequest(serviceId);
      const t = encodeURIComponent(app.tenant.name);
      try {
        const body: Record<string, any> = {};
        const trimmed = String(label || "").trim();
        if (trimmed) body.label = trimmed;
        const out = await api.post(`/api/v1/tenants/${t}/shared-services/${serviceId}/tokens`, body);
        if (!secretRequestIsCurrent(scope, serviceId)) return null;
        const oneTime = notifyOneTimeSecret(serviceId, out, "created");
        if (oneTime) app.notifyTokenSecret = oneTime;
        app.notice = oneTime ? "Jeton personnel créé : le secret est affiché une seule fois" : "Jeton personnel créé";
        invalidateCache(`/api/v1/tenants/${t}/shared-services`);
        await actions.loadNotifySelf(serviceId, true);
        return out;
      } catch (e: any) {
        if (!secretRequestIsCurrent(scope, serviceId)) return null;
        const message = describeNotifyError(e);
        app.notifySelf = { ...(app.notifySelf || {}), [serviceId]: { ...(app.notifySelf?.[serviceId] || {}), loading: false, loaded: true, error: message } };
        setError({ status: typeof e?.status === "number" ? e.status : 0, message });
        return null;
      } finally { app.busy = false; }
    },
    async createNotifyApplicationPassword(serviceId: string) {
      if (!app.tenant || app.me?.kind !== "user") return null;
      if (serviceId !== "ntfy" && serviceId !== "gotify") return null;
      app.busy = true; clearError(); app.notice = "";
      app.notifyAppPassword = null;
      const scope = captureSecretRequest(serviceId);
      const t = encodeURIComponent(app.tenant.name);
      try {
        const out = await api.post(`/api/v1/tenants/${t}/shared-services/${serviceId}/application-password`, {});
        if (!secretRequestIsCurrent(scope, serviceId)) return null;
        app.notifyAppPassword = { ...(out || {}), serviceId };
        app.notice = "Mot de passe applicatif généré : affiché une seule fois";
        invalidateCache(`/api/v1/tenants/${t}/shared-services`);
        await actions.loadNotifySelf(serviceId, true);
        return out;
      } catch (e: any) {
        if (!secretRequestIsCurrent(scope, serviceId)) return null;
        const message = describeNotifyError(e);
        app.notifySelf = { ...(app.notifySelf || {}), [serviceId]: { ...(app.notifySelf?.[serviceId] || {}), loading: false, loaded: true, error: message } };
        setError({ status: typeof e?.status === "number" ? e.status : 0, message });
        return null;
      } finally { app.busy = false; }
    },
    async rotateNotifyToken(serviceId: string, tokenId: string) {
      if (!app.tenant || app.me?.kind !== "user" || !tokenId) return null;
      if (serviceId !== "gotify" && serviceId !== "ntfy") return null;
      app.busy = true; clearError(); app.notice = "";
      app.notifyTokenSecret = null;
      const scope = captureSecretRequest(serviceId);
      const t = encodeURIComponent(app.tenant.name);
      try {
        const out = await api.post(`/api/v1/tenants/${t}/shared-services/${serviceId}/tokens/${encodeURIComponent(tokenId)}/rotate`, {});
        if (!secretRequestIsCurrent(scope, serviceId)) return null;
        const oneTime = notifyOneTimeSecret(serviceId, out, "rotated");
        if (oneTime) app.notifyTokenSecret = oneTime;
        app.notice = oneTime ? "Jeton personnel rotationné : le nouveau secret est affiché une seule fois" : "Jeton personnel rotationné";
        invalidateCache(`/api/v1/tenants/${t}/shared-services`);
        await actions.loadNotifySelf(serviceId, true);
        return out;
      } catch (e: any) {
        if (!secretRequestIsCurrent(scope, serviceId)) return null;
        const message = describeNotifyError(e);
        app.notifySelf = { ...(app.notifySelf || {}), [serviceId]: { ...(app.notifySelf?.[serviceId] || {}), loading: false, loaded: true, error: message } };
        setError({ status: typeof e?.status === "number" ? e.status : 0, message });
        return null;
      } finally { app.busy = false; }
    },
    confirmRotateNotifyToken(serviceId: string, token: any) {
      const label = token?.label ? `${token.label} (${token.id})` : token?.id;
      actions.askConfirm("Rotationner le jeton", `Rotationner le jeton personnel ${label} ? L'ancien jeton ne sera plus valide et le nouveau secret sera affiché une seule fois.`, async () => { await actions.rotateNotifyToken(serviceId, token?.id); }, "Rotationner");
    },
    async revokeNotifyToken(serviceId: string, tokenId: string) {
      if (!app.tenant || app.me?.kind !== "user" || !tokenId) return false;
      if (serviceId !== "gotify" && serviceId !== "ntfy") return false;
      app.busy = true; clearError(); app.notice = "";
      const t = encodeURIComponent(app.tenant.name);
      try {
        await api.del(`/api/v1/tenants/${t}/shared-services/${serviceId}/tokens/${encodeURIComponent(tokenId)}`);
        if (app.notifyTokenSecret?.tokenId === tokenId) app.notifyTokenSecret = null;
        app.notice = `Jeton personnel ${tokenId} révoqué`;
        invalidateCache(`/api/v1/tenants/${t}/shared-services`);
        await actions.loadNotifySelf(serviceId, true);
        return true;
      } catch (e: any) {
        const message = describeNotifyError(e);
        app.notifySelf = { ...(app.notifySelf || {}), [serviceId]: { ...(app.notifySelf?.[serviceId] || {}), loading: false, loaded: true, error: message } };
        setError({ status: typeof e?.status === "number" ? e.status : 0, message });
        return false;
      } finally { app.busy = false; }
    },
    confirmRevokeNotifyToken(serviceId: string, token: any) {
      const label = token?.label ? `${token.label} (${token.id})` : token?.id;
      actions.askConfirm("Révoquer le jeton", `Révoquer le jeton personnel ${label} ? Les applications qui l'utilisent ne pourront plus envoyer de notifications.`, async () => { await actions.revokeNotifyToken(serviceId, token?.id); }, "Révoquer");
    },
    async loadNotifyInbox(force = false) {
      if (!app.tenant || app.me?.kind !== "user") return;
      if (app.notifyInboxLoading) return;
      if (!force && app.notifyInbox?.loaded) return;
      const t = encodeURIComponent(app.tenant.name);
      app.notifyInboxLoading = true;
      app.notifyInboxError = "";
      try {
        if (force) invalidateCache(`/api/v1/tenants/${t}/notify/inbox`);
        const out = await cachedGet(`/api/v1/tenants/${t}/notify/inbox`);
        const items = Array.isArray(out?.items) ? out.items : [];
        app.notifyInbox = {
          loaded: true,
          tenantUid: out?.tenantUid || "",
          principalUid: out?.principalUid || "",
          items,
          messageCount: Number(out?.messageCount ?? items.length),
        };
      } catch (e: any) {
        app.notifyInbox = { loaded: true, tenantUid: "", principalUid: "", items: [], messageCount: 0 };
        app.notifyInboxError = e?.status === 403
          ? "Boîte de notifications réservée aux comptes utilisateur actifs."
          : (e?.message || "Impossible de charger la boîte de notifications.");
      } finally { app.notifyInboxLoading = false; }
    },
    async refreshNotifyInbox() {
      if (!app.tenant || app.me?.kind !== "user") return;
      await actions.loadNotifyInbox(true);
    },
    async requestChatCredential() {
      if (!app.tenant) return null;
      if (app.me?.kind !== "user") {
        app.chatCredentialError = "L'accès Chat est réservé aux comptes utilisateur actifs.";
        return null;
      }
      app.chatCredentialLoading = true;
      app.chatCredentialError = "";
      clearError(); app.notice = "";
      const scope = captureSecretRequest("chat");
      try {
        const t = encodeURIComponent(app.tenant.name);
        const out = await api.post(`/api/v1/tenants/${t}/shared-services/chat/credential`, {});
        const applied = secretRequestGuard.applyIfCurrent(scope, secretRequestScope("chat"), () => {
          app.chatCredential = out || null;
          app.notice = "Mot de passe applicatif Chat émis : affiché une seule fois";
        });
        return applied ? out : null;
      } catch (e: any) {
        if (!secretRequestIsCurrent(scope, "chat")) return null;
        app.chatCredential = null;
        app.chatCredentialError = describeChatCredentialError(e);
        return null;
      } finally {
        if (secretRequestGuard.epoch === scope.epoch) app.chatCredentialLoading = false;
      }
    },
    async loadSharedConfigs() {
      if (!app.tenant) return;
      const t = encodeURIComponent(app.tenant.name);
      try {
        const out = await cachedGet(`/api/v1/tenants/${t}/shared-services/config`);
        app.sharedConfigs = parseSharedConfigs(out);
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
        invalidateCache(`/api/v1/tenants/${t}/shared-services/config`);
        invalidateCache("/api/v1/platform/services");
        try { app.platformServices = (await cachedGet("/api/v1/platform/services"))?.items || app.platformServices; } catch { /* endpoints mis à jour au prochain chargement */ }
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
        invalidateCache(`/api/v1/tenants/${t}/shared-services`);
        await actions.refreshSharedServices();
        return out;
      } catch (e: any) { setError(e); return null; }
      finally { app.busy = false; }
    },
    async loadJobs() {
      const page = createPageMeta(app.jobsRunsPage?.limit || 10);
      app.jobsRunsPage = page;
      const params = new URLSearchParams();
      params.set("runsLimit", String(page.limit));
      try {
        const out = await cachedGet(`/api/v1/jobs?${params.toString()}`, 5000);
        app.jobs = out?.items || [];
        app.jobRuns = out?.runs || [];
        app.jobsRunsPage = jobsRunsPageFromResponse(out, page, false);
      } catch {
        app.jobs = [];
        app.jobRuns = [];
        app.jobsRunsPage = createPageMeta(10);
      }
    },
    async loadMoreJobRuns() {
      const page = app.jobsRunsPage;
      if (!page?.hasMore || app.sectionLoading?.platform) return;
      const params = new URLSearchParams();
      params.set("runsLimit", String(page.limit || 10));
      if (page.nextCursor) params.set("runsCursor", page.nextCursor);
      else params.set("runsOffset", String((page.offset || 0) + (page.limit || 10)));
      try {
        const out = await cachedGet(`/api/v1/jobs?${params.toString()}`, 5000);
        app.jobRuns = [...(app.jobRuns || []), ...(out?.runs || [])];
        app.jobsRunsPage = jobsRunsPageFromResponse(out, page, true);
      } catch (e: any) { setError(e); }
    },
    async triggerJob(jobName: string, scopeKey = "platform") {
      if (!jobName) return null;
      app.busy = true; clearError(); app.notice = "";
      try {
        const scope = scopeKey || "platform";
        const out = await api.post(`/api/v1/jobs/${encodeURIComponent(jobName)}/run`, { scopeKey: scope });
        app.notice = `Job ${jobName} déclenché (${out?.uid || "en file"})`;
        invalidateCache("/api/v1/jobs");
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
      invalidateCache(`/api/v1/tenants/${t}/resources`);
      invalidateCache(`/api/v1/tenants/${t}/projects`);
      const [resources, groups] = await Promise.allSettled([fetchTenantResources(t), fetchAllGroups(t)]);
      if (resources.status === "fulfilled") app.tenantResources = resources.value;
      else app.tenantResources = [];
      if (groups.status === "fulfilled") app.allGroups = groups.value;
    },
    async applyLocation(overridePath?: string) {
      if (typeof window === "undefined" && !overridePath) return;
      const rawTarget = overridePath || (window.location.pathname + window.location.search);
      const qIndex = rawTarget.indexOf("?");
      const pathname = qIndex >= 0 ? rawTarget.slice(0, qIndex) : rawTarget;
      const search = qIndex >= 0 ? rawTarget.slice(qIndex) : "";
      const resolved = resolveLocation(pathname, search);
      if (resolved.redirect) replaceState(resolved.redirect, {});
      const nextRoute = resolved.route;
      const previousRoute = app.route;
      const routeChanged = previousRoute.name !== nextRoute.name
        || previousRoute.uid !== nextRoute.uid
        || previousRoute.clientId !== nextRoute.clientId
        || previousRoute.project !== nextRoute.project
        || previousRoute.select !== nextRoute.select
        || previousRoute.mode !== nextRoute.mode
        || previousRoute.service !== nextRoute.service
        || previousRoute.tab !== nextRoute.tab;
      if (routeChanged) { purgeSecrets(); clearError(); }
      if (routeChanged) resetRouteScroll();
      app.route = nextRoute;
      if (nextRoute.name === "resource") {
        const allowedTabs = ["overview", "actions", "secrets", "credentials", "identity", "activity"];
        app.resourceTab = nextRoute.tab && allowedTabs.includes(nextRoute.tab) ? nextRoute.tab : (routeChanged ? "overview" : app.resourceTab);
      }
      if (nextRoute.name === "platformActivity") {
        app.activityTab = nextRoute.tab === "audit" ? "audit" : (nextRoute.tab === "operations" ? "operations" : (routeChanged ? "operations" : app.activityTab));
      }
      if (nextRoute.name === "platformMessagingDNS") {
        app.messagingTab = nextRoute.tab === "dns" ? "dns" : (nextRoute.tab === "messaging" ? "messaging" : (routeChanged ? "messaging" : app.messagingTab));
      }
      await loadRouteData();
    },
    async switchSubscription(uid: string) {
      const next = app.subscriptions.find((s: any) => s.uid === uid);
      if (!next || app.subscription?.uid === uid) return;
      app.subscription = next;
      app.resourceProjectFilter = ""; app.resourceGroupFilter = "";
      purgeSecrets();
      invalidateCache();
      await actions.refreshAll();
    },
    submitGlobalSearch(query: string) {
      app.globalQuery = query;
      navigatePath(query.trim() ? `/resources?q=${encodeURIComponent(query.trim())}` : "/resources");
    },
    async copy(value: string, label: string, secret = false) {
      if (!isCopyableValue(value)) { setError("Valeur relative ou modèle non résolu : copie désactivée"); return; }
      try {
        const ok = await copyText(value, { secret });
        if (!ok) {
          setError(secret ? "Copie sécurisée impossible : presse-papiers indisponible. Sélectionnez la valeur manuellement." : "Copie impossible dans ce navigateur");
          return;
        }
        app.notice = `${label} copié`;
        if (secret) scheduleClipboardOverwrite();
      } catch { setError("Copie impossible dans ce navigateur"); }
    },
    async searchResources(query = app.resourceQuery, type = app.resourceTypeFilter, options: { debounce?: boolean } = {}) {
      const nextQuery = String(query ?? "");
      const nextType = String(type ?? "");
      const changed = resourceFilterChanged(app.resourcePage, app.resourceQuery, app.resourceTypeFilter, nextQuery, nextType);
      if (resourceSearchTimer) { clearTimeout(resourceSearchTimer); resourceSearchTimer = null; }
      if (changed) {
        resourceSearchAbort?.abort();
        resourceSearchSeq++;
        app.resourceResults = [];
        app.resourcePage = createResourcePage(app.resourcePage?.limit || 25, nextQuery, nextType);
        app.resourcesLoading = true;
      }
      app.resourceQuery = nextQuery;
      app.resourceTypeFilter = nextType;
      if (app.route.name === "resources") {
        setURL(routeToPath({ name: "resources", q: nextQuery, type: nextType }), true);
      }
      if (options.debounce === false) {
        await runResourceSearch(nextQuery, nextType, false);
        return;
      }
      resourceSearchTimer = setTimeout(() => {
        resourceSearchTimer = null;
        void runResourceSearch(nextQuery, nextType, false);
      }, 250);
    },
    async searchResourcesNow(query = app.resourceQuery, type = app.resourceTypeFilter) {
      if (resourceSearchTimer) { clearTimeout(resourceSearchTimer); resourceSearchTimer = null; }
      await runResourceSearch(query, type, false);
    },
    async loadMoreResources() {
      if (resourceSearchTimer || app.resourcesLoading) return;
      const page = app.resourcePage;
      if (!page?.hasMore) return;
      const query = String(page.query ?? "");
      const type = String(page.type ?? "");
      if (query !== String(app.resourceQuery ?? "") || type !== String(app.resourceTypeFilter ?? "")) return;
      await runResourceSearch(query, type, true);
    },
    async clearResourceFilters() {
      app.resourceStateFilter = ""; app.resourceProjectFilter = ""; app.resourceGroupFilter = "";
      setURL("/resources", true);
      await actions.searchResourcesNow("", "");
    },
    selectPlatformService(serviceId: string) {
      if (!serviceId) return;
      navigatePath(routeToPath({ name: "platformServices", service: serviceId }));
    },
    openResource(uid: string) {
      app.resourceDetailSeq = (app.resourceDetailSeq || 0) + 1;
      app.selectedResource = null;
      app.selectedResourceUid = uid;
      app.resourceTab = "overview";
      app.reveal = {};
      app.resourceActivity = { operations: [], audit: [] };
      app.resourceActivityPages = { operations: { limit: 25, offset: 0, total: 0, hasMore: false, nextCursor: "" }, audit: { limit: 25, offset: 0, total: 0, hasMore: false, nextCursor: "" } };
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
        const out = await api.get(`${base()}/resources/${encodeURIComponent(uid)}/activity?operationsLimit=25&auditLimit=25`);
        app.resourceActivity = { operations: out.operations || [], audit: out.audit || [] };
        app.resourceActivityPages = {
          operations: { limit: out.operationsLimit ?? 25, offset: out.operationsOffset ?? 0, total: out.operationsTotal ?? (out.operations || []).length, hasMore: !!out.operationsHasMore, nextCursor: out.operationsNextCursor || "" },
          audit: { limit: out.auditLimit ?? 25, offset: out.auditOffset ?? 0, total: out.auditTotal ?? (out.audit || []).length, hasMore: !!out.auditHasMore, nextCursor: out.auditNextCursor || "" },
        };
      } catch (e: any) { setError(e); }
      finally { app.activityLoading = false; }
    },
    async loadMoreResourceActivity(kind: "operations" | "audit") {
      const uid = app.selectedResourceUid;
      if (!uid) return;
      const page = app.resourceActivityPages?.[kind];
      if (!page?.hasMore || app.activityLoading) return;
      app.activityLoading = true;
      try {
        const params = new URLSearchParams();
        const prefix = kind === "operations" ? "operations" : "audit";
        const other = kind === "operations" ? "audit" : "operations";
        params.set(`${prefix}Limit`, String(page.limit || 25));
        if (page.nextCursor) params.set(`${prefix}Cursor`, page.nextCursor);
        else params.set(`${prefix}Offset`, String((page.offset || 0) + (page.limit || 25)));
        params.set(`${other}Limit`, "1");
        const out = await api.get(`${base()}/resources/${encodeURIComponent(uid)}/activity?${params.toString()}`);
        const items = out?.[kind] || [];
        app.resourceActivity = {
          ...app.resourceActivity,
          [kind]: [...(app.resourceActivity?.[kind] || []), ...items],
        };
        const nextPage = {
          limit: out?.[`${prefix}Limit`] ?? page.limit,
          offset: out?.[`${prefix}Offset`] ?? ((page.offset || 0) + (page.limit || 25)),
          total: out?.[`${prefix}Total`] ?? page.total,
          hasMore: !!out?.[`${prefix}HasMore`],
          nextCursor: out?.[`${prefix}NextCursor`] || "",
        };
        app.resourceActivityPages = { ...app.resourceActivityPages, [kind]: nextPage };
      } catch (e: any) { setError(e); }
      finally { app.activityLoading = false; }
    },
    async setResourceTab(tab: string) {
      app.resourceTab = tab;
      if (app.route.name === "resource") {
        setURL(routeToPath({ ...app.route, tab: tab === "overview" ? "" : tab }), true);
      }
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
      const scope = captureSecretRequest();
      try {
        const out = await api.post(resourcePath(r) + "/credentials:issue", { user: user.trim(), ttlSeconds });
        if (!secretRequestIsCurrent(scope)) return null;
        app.issuedCredential = out;
        app.notice = `Credential court émis pour ${out?.lease?.username || user.trim()} (mot de passe affiché une seule fois)`;
        await actions.loadResourceCredentials(r);
        return out;
      } catch (e: any) {
        if (!secretRequestIsCurrent(scope)) return null;
        setError(e); return null;
      }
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
      const scope = captureSecretRequest();
      try {
        const out = await api.post(resourcePath(r) + `/secrets/${encodeURIComponent(secret)}/reveal`);
        if (!secretRequestIsCurrent(scope)) return;
        app.reveal = { ...app.reveal, [r.uid + ":" + secret]: out.value };
      } catch (e: any) {
        if (secretRequestIsCurrent(scope)) setError(e);
      }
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
        if (app.tenant) {
          const t = encodeURIComponent(app.tenant.name);
          invalidateCache(`/api/v1/tenants/${t}/managedIdentities`);
          invalidateCache(`/api/v1/tenants/${t}/directory/principals`);
          invalidateCache(`/api/v1/tenants/${t}/directory/users`);
          invalidateCache(`/api/v1/tenants/${t}/groups`);
        }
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
        if (app.tenant) {
          const t = encodeURIComponent(app.tenant.name);
          invalidateCache(`/api/v1/tenants/${t}/managedIdentities`);
          invalidateCache(`/api/v1/tenants/${t}/directory/principals`);
          invalidateCache(`/api/v1/tenants/${t}/directory/users`);
          invalidateCache(`/api/v1/tenants/${t}/groups`);
        }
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
    serviceAdminAllowed(serviceId: string) {
      return serviceAdminAllowed(app, serviceId);
    },
    serviceAdminTarget(serviceId: string) {
      return serviceAdminTarget(app, serviceId);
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
      const scope = captureSecretRequest();
      try {
        const out = await api.post(`${base()}/applications`, data);
        if (!secretRequestIsCurrent(scope)) return false;
        app.createdApplication = { ...out.application, clientSecret: out.clientSecret || "" };
        await reloadApplications();
        app.notice = `Application ${out.application.name} enregistrée`;
        return true;
      } catch (e: any) {
        if (!secretRequestIsCurrent(scope)) return false;
        setError(e); return false;
      }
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
      const scope = captureSecretRequest();
      try {
        const out = await api.post(`${base()}/applications/${encodeURIComponent(client.clientId)}/secret`);
        if (!secretRequestIsCurrent(scope)) return false;
        app.createdApplication = { ...client, clientSecret: out.clientSecret };
        app.notice = `Nouveau secret généré pour ${client.name}`;
        if (app.selectedApplication) await actions.loadApplication(client.clientId);
        return true;
      } catch (e: any) {
        if (!secretRequestIsCurrent(scope)) return false;
        setError(e); return false;
      }
      finally { app.busy = false; }
    },
    openApplication(clientId: string) { navigatePath(`/identity/applications/${encodeURIComponent(clientId)}`); },
    async reloadVault() {
      if (!app.tenant) return;
      const t = encodeURIComponent(app.tenant.name);
      invalidateCache(`/api/v1/tenants/${t}/vault`);
      invalidateCache(`/api/v1/tenants/${t}/keyvault`);
      await ensureVaultData(false);
    },
    loadMoreUsers() { return ensureUsersData(true); },
    loadMoreGroups() { return ensureGroupsData(true); },
    loadMoreApplications() { return ensureApplicationsData(true); },
    loadMoreAssignments() { return ensureRolesData(true); },
    loadMoreManagedIdentities() { return ensureManagedIdentitiesData(true); },
    loadMoreVault() { return ensureVaultData(true); },
    loadMoreSharedAccounts(serviceId: string) { return loadMoreSharedAccountsPage(serviceId); },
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
        if (app.selectedKeyVault?.uid === uid) await actions.loadKeyVaultDetail(uid);
        app.notice = `Clé du coffre ${out.name} rotationnée (v${out.keyVersion})`;
        return true;
      } catch (e: any) { setError(e); return false; }
      finally { app.busy = false; }
    },
    confirmRotateVaultSet(v: any, onDone?: () => void) {
      actions.askConfirm("Rotationner la clé du coffre", `Rechiffrer ${v.name} avec une nouvelle version de clé ? L'historique est conservé.`, async () => {
        const ok = await actions.rotateVaultSet(v.uid, v.version);
        if (ok) onDone?.();
      }, "Rotationner");
    },
    async loadKeyVaultDetail(uid: string) {
      try {
        const data = await api.get(`${base()}/keyvault/vaults/${encodeURIComponent(uid)}`);
        app.selectedKeyVault = data;
        return { ok: true, data };
      } catch (e: any) {
        app.selectedKeyVault = null;
        return vaultErrorResult(e);
      }
    },
    async listVaultSecrets(v: any) {
      try {
        const out = await api.get(keyVaultCollectionPath(v, "secrets"));
        return { ok: true, items: out?.value || [] };
      } catch (e: any) { return vaultErrorResult(e); }
    },
    async listVaultSecretVersions(v: any, name: string) {
      try {
        const out = await api.get(keyVaultItemPath(v, "secrets", name, { versions: true }));
        return { ok: true, items: out?.value || [] };
      } catch (e: any) { return vaultErrorResult(e); }
    },
    async listVaultKeys(v: any) {
      try {
        const out = await api.get(keyVaultCollectionPath(v, "keys"));
        return { ok: true, items: out?.value || [] };
      } catch (e: any) { return vaultErrorResult(e); }
    },
    async listVaultCertificates(v: any) {
      try {
        const out = await api.get(keyVaultCollectionPath(v, "certificates"));
        return { ok: true, items: out?.value || [] };
      } catch (e: any) { return vaultErrorResult(e); }
    },
    async loadVaultHistory(uid: string) {
      try {
        const out = await api.get(`${base()}/keyvault/vaults/${encodeURIComponent(uid)}/versions`);
        return { ok: true, items: out?.items || [] };
      } catch (e: any) { return vaultErrorResult(e); }
    },
    async loadVaultAssignments() {
      try {
        const out = await api.get(`${base()}/roleAssignments?limit=200`);
        return { ok: true, items: out?.items || [] };
      } catch (e: any) { return vaultErrorResult(e); }
    },
    async revealVaultSecret(v: any, name: string, version = "") {
      clearError();
      const scope = captureSecretRequest();
      try {
        const out = await api.get(keyVaultItemPath(v, "secrets", name, { version }));
        if (!secretRequestIsCurrent(scope)) return false;
        app.vaultReveal = {
          uid: v.uid, name, version: out?.id ? String(out.id).split("/").pop() : version,
          value: out?.value ?? "", contentType: out?.contentType || "",
        };
        return true;
      } catch (e: any) {
        if (!secretRequestIsCurrent(scope)) return false;
        setError(e);
        return false;
      }
    },
    clearVaultReveal() { app.vaultReveal = null; },
    async saveVaultSecret(v: any, name: string, value: string, contentType = "") {
      const secretName = String(name || "").trim();
      if (!secretName || !value) { setError({ message: "Nom et valeur requis" }); return false; }
      app.busy = true; clearError(); app.notice = "";
      try {
        const payload: any = { value };
        if (contentType.trim()) payload.contentType = contentType.trim();
        const out = await api.put(keyVaultItemPath(v, "secrets", secretName), payload);
        const version = out?.id ? String(out.id).split("/").pop() : "";
        await actions.reloadVault();
        if (app.selectedKeyVault?.uid === v.uid) await actions.loadKeyVaultDetail(v.uid);
        app.notice = `Secret ${secretName} enregistré${version ? ` (version ${version})` : ""}`;
        return true;
      } catch (e: any) { setError(e); return false; }
      finally { app.busy = false; }
    },
    confirmDeleteVaultSecret(v: any, name: string, onDone?: () => void) {
      actions.askConfirm("Supprimer le secret", `Supprimer définitivement le secret ${name} et toutes ses versions dans ${v.name} ?`, async () => {
        app.busy = true; clearError(); app.notice = "";
        try {
          await api.del(keyVaultItemPath(v, "secrets", name));
          if (app.vaultReveal?.uid === v.uid && app.vaultReveal?.name === name) app.vaultReveal = null;
          await actions.reloadVault();
          if (app.selectedKeyVault?.uid === v.uid) await actions.loadKeyVaultDetail(v.uid);
          app.notice = `Secret ${name} supprimé`;
          onDone?.();
        } catch (e: any) { setError(e); }
        finally { app.busy = false; }
      });
    },
    async createVaultKey(v: any, name: string) {
      const keyName = String(name || "").trim();
      if (!keyName) { setError({ message: "Nom de clé requis" }); return false; }
      app.busy = true; clearError(); app.notice = "";
      try {
        await api.put(keyVaultItemPath(v, "keys", keyName), {
          kty: "oct", key_size: 256, key_ops: ["encrypt", "decrypt", "wrapKey", "unwrapKey"],
        });
        await actions.reloadVault();
        if (app.selectedKeyVault?.uid === v.uid) await actions.loadKeyVaultDetail(v.uid);
        app.notice = `Clé ${keyName} enregistrée (nouvelle version)`;
        return true;
      } catch (e: any) { setError(e); return false; }
      finally { app.busy = false; }
    },
    confirmRotateVaultKey(v: any, name: string, onDone?: () => void) {
      actions.askConfirm("Rotationner la clé", `Générer une nouvelle version de la clé ${name} dans ${v.name} ? L'ancienne version reste dans l'historique.`, async () => {
        const ok = await actions.createVaultKey(v, name);
        if (ok) onDone?.();
      }, "Rotationner");
    },
    confirmDeleteVaultKey(v: any, name: string, onDone?: () => void) {
      actions.askConfirm("Supprimer la clé", `Supprimer définitivement la clé ${name} et toutes ses versions dans ${v.name} ?`, async () => {
        app.busy = true; clearError(); app.notice = "";
        try {
          await api.del(keyVaultItemPath(v, "keys", name));
          await actions.reloadVault();
          if (app.selectedKeyVault?.uid === v.uid) await actions.loadKeyVaultDetail(v.uid);
          app.notice = `Clé ${name} supprimée`;
          onDone?.();
        } catch (e: any) { setError(e); }
        finally { app.busy = false; }
      });
    },
    async createVaultCertificate(v: any, name: string, subject = "", dnsNames: string[] = []) {
      const certName = String(name || "").trim();
      if (!certName) { setError({ message: "Nom de certificat requis" }); return false; }
      const cn = subject.trim() || `CN=${certName}`;
      const names = Array.isArray(dnsNames) && dnsNames.length ? dnsNames : [certName];
      app.busy = true; clearError(); app.notice = "";
      try {
        await api.put(keyVaultItemPath(v, "certificates", certName), {
          policy: {
            key_props: { kty: "EC", key_size: 256, exportable: false },
            secret_props: { content_type: "application/x-x509-ca-cert" },
            x509_props: { subject: cn, dns_names: names, validity_in_months: 12 },
            issuer: { name: "self" },
          },
        });
        await actions.reloadVault();
        if (app.selectedKeyVault?.uid === v.uid) await actions.loadKeyVaultDetail(v.uid);
        app.notice = `Certificat ${certName} enregistré (nouvelle version)`;
        return true;
      } catch (e: any) { setError(e); return false; }
      finally { app.busy = false; }
    },
    confirmRotateVaultCertificate(v: any, name: string, onDone?: () => void) {
      actions.askConfirm("Rotationner le certificat", `Émettre une nouvelle version du certificat ${name} dans ${v.name} ?`, async () => {
        const ok = await actions.createVaultCertificate(v, name);
        if (ok) onDone?.();
      }, "Rotationner");
    },
    confirmDeleteVaultCertificate(v: any, name: string, onDone?: () => void) {
      actions.askConfirm("Supprimer le certificat", `Supprimer définitivement le certificat ${name} et toutes ses versions dans ${v.name} ?`, async () => {
        app.busy = true; clearError(); app.notice = "";
        try {
          await api.del(keyVaultItemPath(v, "certificates", name));
          await actions.reloadVault();
          if (app.selectedKeyVault?.uid === v.uid) await actions.loadKeyVaultDetail(v.uid);
          app.notice = `Certificat ${name} supprimé`;
          onDone?.();
        } catch (e: any) { setError(e); }
        finally { app.busy = false; }
      });
    },
    async vaultHistory(uid: string) {
      const result: any = await actions.loadVaultHistory(uid);
      if (!result.ok) { setError({ status: result.status, message: result.message }); return []; }
      return result.items || [];
    },
    confirmDeleteVaultSet(v: any, onDone?: () => void) {
      actions.askConfirm("Supprimer le coffre", `Supprimer définitivement le coffre ${v.name} et son historique ?`, async () => {
        app.busy = true; clearError(); app.notice = "";
        try {
          await api.delHeaders(`${base()}/vault/sets/${encodeURIComponent(v.uid)}`, { "If-Match": `"${v.version}"` });
          if (app.selectedKeyVault?.uid === v.uid) app.selectedKeyVault = null;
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
        const [client, roles, mappings, groups, users] = await Promise.allSettled([
          api.get(`${base()}/applications/${cid}`),
          api.get(`${base()}/applications/${cid}/roles`),
          api.get(`${base()}/applications/${cid}/roleMappings`),
          cachedGet(`/api/v1/tenants/${t}/groups?limit=200`),
          cachedGet(`/api/v1/tenants/${t}/directory/users?limit=200`),
        ]);
        if (client.status === "rejected") throw client.reason;
        if (roles.status === "rejected") throw roles.reason;
        if (mappings.status === "rejected") throw mappings.reason;
        app.selectedApplication = client.value;
        app.applicationRoles = roles.value?.items || [];
        app.applicationMappings = mappings.value?.items || [];
        if (groups.status === "fulfilled") app.principalGroups = groups.value?.items || [];
        if (users.status === "fulfilled") app.localUsers = users.value?.items || [];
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
        invalidateCache("/api/v1/roles");
        app.roles = (await cachedGet("/api/v1/roles")).items || [];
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
          invalidateCache("/api/v1/roles");
          app.roles = (await cachedGet("/api/v1/roles")).items || [];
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
      const seq = ++activitySeq;
      app.activityLoading = true;
      try {
        const projectPath = `${base()}/projects/${encodeURIComponent(project)}`;
        const [opsRes, auditRes] = await Promise.allSettled([
          api.get(`${projectPath}/operations?limit=25`),
          api.get(`${projectPath}/audit?limit=25`),
        ]);
        if (seq !== activitySeq) return;
        if (opsRes.status === "fulfilled") {
          const ops = opsRes.value || {};
          app.activityOperations = ops.items || [];
          app.activityOpsPage = { limit: ops.limit ?? 25, offset: ops.offset ?? 0, total: ops.total ?? (ops.items || []).length, hasMore: !!ops.hasMore, nextCursor: ops.nextCursor || "" };
        } else {
          app.activityOperations = [];
          app.activityOpsPage = { limit: 25, offset: 0, total: 0, hasMore: false, nextCursor: "" };
        }
        if (auditRes.status === "fulfilled") {
          const audit = auditRes.value || {};
          app.activityAudit = audit.items || [];
          app.activityAuditPage = { limit: audit.limit ?? 25, offset: audit.offset ?? 0, total: audit.total ?? (audit.items || []).length, hasMore: !!audit.hasMore, nextCursor: audit.nextCursor || "" };
        } else {
          app.activityAudit = [];
          app.activityAuditPage = { limit: 25, offset: 0, total: 0, hasMore: false, nextCursor: "" };
        }
      } catch (e: any) {
        if (seq === activitySeq) setError(e);
      } finally {
        if (seq === activitySeq) app.activityLoading = false;
      }
    },
    async loadMoreActivity(kind: "operations" | "audit") {
      const project = app.activityProject;
      if (!project || app.activityLoading) return;
      const page = kind === "operations" ? app.activityOpsPage : app.activityAuditPage;
      if (!page?.hasMore) return;
      const seq = ++activitySeq;
      app.activityLoading = true;
      try {
        const basePath = kind === "operations" ? "operations" : "audit";
        const params = new URLSearchParams();
        params.set("limit", String(page.limit || 25));
        if (page.nextCursor) params.set("cursor", page.nextCursor);
        else params.set("offset", String((page.offset || 0) + (page.limit || 25)));
        const out = await api.get(`${base()}/projects/${encodeURIComponent(project)}/${basePath}?${params.toString()}`);
        if (seq !== activitySeq || project !== app.activityProject) return;
        const items = out?.items || [];
        if (kind === "operations") app.activityOperations = [...(app.activityOperations || []), ...items];
        else app.activityAudit = [...(app.activityAudit || []), ...items];
        const nextPage = {
          limit: out?.limit ?? page.limit,
          offset: out?.offset ?? ((page.offset || 0) + (page.limit || 25)),
          total: out?.total ?? page.total,
          hasMore: !!out?.hasMore,
          nextCursor: out?.nextCursor || "",
        };
        if (kind === "operations") app.activityOpsPage = nextPage;
        else app.activityAuditPage = nextPage;
      } catch (e: any) {
        if (seq === activitySeq) setError(e);
      } finally {
        if (seq === activitySeq) app.activityLoading = false;
      }
    },
    async setActivityProject(project: string) {
      app.activityProject = project;
      app.selectedOperation = null;
      app.activityOperations = [];
      app.activityAudit = [];
      app.activityOpsPage = createPageMeta(25);
      app.activityAuditPage = createPageMeta(25);
      await actions.loadActivity(project);
    },
    setActivityTab(tab: string) {
      app.activityTab = tab;
      if (app.route.name === "platformActivity") {
        setURL(routeToPath({ ...app.route, tab }), true);
      }
    },
    setMessagingTab(tab: string) {
      app.messagingTab = tab === "dns" ? "dns" : "messaging";
      if (app.route.name === "platformMessagingDNS") {
        setURL(routeToPath({ ...app.route, tab: app.messagingTab }), true);
      }
    },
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
    app.publicOrigin = currentPublicOrigin();
    if (new URLSearchParams(window.location.search).get("auth") === "unconfigured") app.loginNote = "Aucun tenant n'est encore initialisé.";
    const onPop = () => { if (app.me) void actions.applyLocation().catch((e: any) => { setError(e); }); };
    window.addEventListener("popstate", onPop);
    fetch("/api/v1/me").then(async (res) => { if (res.ok) await actions.refreshAll(); else app.loading = false; }).catch(() => { app.loading = false; });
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
        <div class="form-grid mt-1">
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
      <Topbar title={routeTitle(app.route.name)} query={app.globalQuery} tenantName={app.tenant?.name} subscriptions={app.subscriptions} subscriptionUid={app.subscription?.uid || ""} me={app.me} navOpen={app.mobileNavOpen} themePreference={themePreference}
        onsearch={(q) => actions.submitGlobalSearch(q)} onsubscription={(uid) => actions.switchSubscription(uid)} onaccount={() => actions.navigate("/account")} onlogout={actions.logout} onmenu={() => (app.mobileNavOpen = !app.mobileNavOpen)} onThemeChange={changeTheme} />
      {#if app.error}
        <div class="alert alert-error mb-2" role="alert">
          {#if app.errorStatus === 403}<strong>Accès refusé (403)</strong> · {app.error}{:else if app.errorStatus === 401}<strong>Session expirée (401)</strong> · {app.error}{:else}{app.error}{/if}
        </div>
      {/if}
      {#if app.notice}<div class="alert alert-ok mb-2" role="status" aria-live="polite">{app.notice}</div>{/if}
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
      {:else if app.route.name === "vpn"}
        <VpnScreen {ctrl} />
      {:else if app.route.name === "platformServices"}
        {#if app.route.service}
          <PlatformServiceDetailScreen {ctrl} />
        {:else}
          <PlatformServicesScreen {ctrl} />
        {/if}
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
