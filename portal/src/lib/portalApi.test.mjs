import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { PortalApi, ApiError } from "./portalApi.ts";

function serviceDetailSources() {
  return [
    "./screens/PlatformServicesScreen.svelte",
    "./screens/PlatformServiceDetailScreen.svelte",
    "./components/service-detail/SharedAccountsPanel.svelte",
    "./components/service-detail/SharedServiceConfigPanel.svelte",
    "./components/service-detail/NotifyServicePanel.svelte",
    "./components/service-detail/ChatServicePanel.svelte",
    "./components/service-detail/MeetServicePanel.svelte",
    "./components/service-detail/DriveServicePanel.svelte",
    "./components/service-detail/VpnServicePanel.svelte",
    "./components/service-detail/WireGuardConfigPanel.svelte",
    "./components/service-detail/DbStudioPanel.svelte",
    "./components/service-detail/GitServicePanel.svelte",
    "./components/service-detail/MessageBrokerPanel.svelte",
  ].map((path) => readFileSync(new URL(path, import.meta.url), "utf8")).join("\n");
}

test("PortalApi attaches bearer, CSRF and JSON content-type", async () => {
  /** @type {Array<{ path: string, init: RequestInit }>} */
  const calls = [];
  const api = new PortalApi({
    getToken: () => "token-value",
    getCsrf: () => "csrf-value",
    fetchImpl: async (path, init) => {
      calls.push({ path: String(path), init: init || {} });
      return new Response(JSON.stringify({ ok: true }), {
        status: 200,
        headers: { "content-type": "application/json" },
      });
    },
  });
  const out = await api.post("/api/v1/test", { name: "demo" });
  assert.deepEqual(out, { ok: true });
  const headers = new Headers(calls[0].init.headers);
  assert.equal(headers.get("Authorization"), "Bearer token-value");
  assert.equal(headers.get("X-CSRF-Token"), "csrf-value");
  assert.equal(headers.get("Content-Type"), "application/json");
  assert.equal(calls[0].init.method, "POST");
});

test("PortalApi reports API error envelopes and unauthorized sessions", async () => {
  let revoked = false;
  const api = new PortalApi({
    onUnauthorized: () => { revoked = true; },
    fetchImpl: async () => new Response(
      JSON.stringify({ error: { code: "forbidden", message: "permission refusée" } }),
      { status: 403, headers: { "content-type": "application/json" } },
    ),
  });
  await assert.rejects(() => api.get("/denied"), (err) => {
    assert.ok(err instanceof ApiError);
    assert.equal(err.status, 403);
    assert.equal(err.code, "forbidden");
    assert.equal(err.message, "permission refusée");
    return true;
  });
  const unauthorized = new PortalApi({
    onUnauthorized: () => { revoked = true; },
    fetchImpl: async () => new Response("", { status: 401 }),
  });
  await assert.rejects(() => unauthorized.get("/me"), /Session expirée/);
  assert.equal(revoked, true);
});

test("Portal surfaces expose VPN self-service, DB credentials, health and PKI", () => {
  const portal = readFileSync(new URL("./Portal.svelte", import.meta.url), "utf8");
  const accessTargets = readFileSync(new URL("./serviceAccess.ts", import.meta.url), "utf8");
  const hub = readFileSync(new URL("./screens/PlatformServicesScreen.svelte", import.meta.url), "utf8");
  const services = serviceDetailSources();
  const detail = readFileSync(new URL("./screens/ResourceDetailScreen.svelte", import.meta.url), "utf8");
  for (const marker of [
    "/shared-services/vpn/peers",
    "/shared-services/vpn/peers/${encodeURIComponent(peerId)}/config",
    "/credentials:issue",
    "/credentials/\" + encodeURIComponent(leaseUid)",
    "/api/v1/health",
    "/api/v1/pki/status",
    "async function waitForOperation",
    "/api/v1/operations/${encodeURIComponent(uid)}",
  ]) {
    assert.ok(portal.includes(marker), `Portal.svelte missing ${marker}`);
  }
  for (const marker of [
    "Mes pairs personnels",
    "Configuration",
    "clé privée",
    "Télécharger .conf",
    "vpnQrSvg",
    "QR code",
    "Santé de la plateforme",
    "PKI interne",
    "trustBundle",
  ]) {
    assert.ok(services.includes(marker), `service screens missing ${marker}`);
  }
  for (const marker of ["Chat XMPP", "Réunions", "Notifications push", "MiniCloud Database Studio", "Mes pairs personnels", "Télécharger .conf"]) {
    assert.ok(!hub.includes(marker), `PlatformServicesScreen must stay a hub and not contain ${marker}`);
  }
  for (const marker of [
    "Credentials DB",
    "credentials/issue",
    "Émettre un credential court",
    "issuedCredential",
    "confirmRevokeDatabaseCredential",
  ]) {
    assert.ok(detail.includes(marker), `ResourceDetailScreen missing ${marker}`);
  }
});

test("PlatformServiceDetailScreen dispatches each service-specific panel", () => {
  const detail = readFileSync(new URL("./screens/PlatformServiceDetailScreen.svelte", import.meta.url), "utf8");
  for (const marker of [
    "SharedAccountsPanel",
    "SharedServiceConfigPanel",
    "NotifyServicePanel",
    "ChatServicePanel",
    "MeetServicePanel",
    "DriveServicePanel",
    "VpnServicePanel",
    "DbStudioPanel",
    "GitServicePanel",
    "MessageBrokerPanel",
    "ServiceAccessPanel",
    "Retour aux services",
    "app.route?.service",
  ]) {
    assert.ok(detail.includes(marker), `PlatformServiceDetailScreen missing ${marker}`);
  }
  const routes = readFileSync(new URL("./portalRoutes.ts", import.meta.url), "utf8");
  assert.ok(routes.includes('path.startsWith("/platform/services/")'), "portalRoutes must parse /platform/services/:id");
});

test("Portal exposes jobs status and manual trigger APIs", async () => {
  const portal = readFileSync(new URL("./Portal.svelte", import.meta.url), "utf8");
  const services = readFileSync(new URL("./screens/PlatformServicesScreen.svelte", import.meta.url), "utf8");
  for (const marker of [
    "/api/v1/jobs",
    "/api/v1/jobs/${encodeURIComponent(jobName)}/run",
    "async loadJobs",
    "async triggerJob",
    "jobs: []",
  ]) {
    assert.ok(portal.includes(marker), `Portal.svelte missing ${marker}`);
  }
  for (const marker of [
    "Jobs récurrents",
    "Lancer",
    "job.lastError",
    "actions.triggerJob",
    "actions.loadJobs",
    "app.jobs || []",
    "Runs récents",
    "app.jobRuns?.length",
    "run.error",
  ]) {
    assert.ok(services.includes(marker), `PlatformServicesScreen missing ${marker}`);
  }

  /** @type {Array<{ path: string, init: RequestInit }>} */
  const calls = [];
  const api = new PortalApi({
    getToken: () => "token-value",
    getCsrf: () => "csrf-value",
    fetchImpl: async (path, init) => {
      calls.push({ path: String(path), init: init || {} });
      if (String(path) === "/api/v1/jobs") {
        return new Response(JSON.stringify({
          items: [{ jobName: "directory-sync-shared", scopeKey: "platform", status: "succeeded" }],
          runs: [],
        }), { status: 200, headers: { "content-type": "application/json" } });
      }
      const runPath = `/api/v1/jobs/${encodeURIComponent("directory-sync-shared")}/run`;
      if (String(path) === runPath && init?.method === "POST") {
        return new Response(JSON.stringify({
          uid: "run-1", jobName: "directory-sync-shared", scopeKey: "platform",
          trigger: "manual", status: "queued",
        }), { status: 202, headers: { "content-type": "application/json" } });
      }
      return new Response(JSON.stringify({ error: { code: "not_found", message: "not found" } }), {
        status: 404, headers: { "content-type": "application/json" },
      });
    },
  });
  const listed = await api.get("/api/v1/jobs");
  assert.equal(listed.items[0].jobName, "directory-sync-shared");
  const runPath = `/api/v1/jobs/${encodeURIComponent("directory-sync-shared")}/run`;
  const queued = await api.post(runPath, { scopeKey: "platform" });
  assert.equal(queued.uid, "run-1");
  assert.equal(queued.status, "queued");
  assert.equal(calls[1].path, runPath);
  assert.equal(calls[1].init.method, "POST");
  assert.deepEqual(JSON.parse(String(calls[1].init.body)), { scopeKey: "platform" });
  const headers = new Headers(calls[1].init.headers);
  assert.equal(headers.get("X-CSRF-Token"), "csrf-value");
});

test("Portal exposes Meet detail/revoke, shared-service config/resync and messaging/DNS management", () => {
  const portal = readFileSync(new URL("./Portal.svelte", import.meta.url), "utf8");
  const services = serviceDetailSources();
  const messagingDns = readFileSync(new URL("./screens/MessagingDNSScreen.svelte", import.meta.url), "utf8");
  const routes = readFileSync(new URL("./portalRoutes.ts", import.meta.url), "utf8");
  for (const marker of [
    "/shared-services/meet/meetings/${encodeURIComponent(uid)}",
    "/shared-services/config",
    "/shared-services/${encodeURIComponent(service)}/config",
    "/shared-services/${encodeURIComponent(service)}/accounts/resync",
    "/shared-services/resync",
    "/api/v1/messaging/",
    "/api/v1/dns/zones/subscriptions/",
  ]) {
    assert.ok(portal.includes(marker), `Portal.svelte missing ${marker}`);
  }
  for (const marker of [
    "Détails",
    "Révoquer",
    "Configuration persistée",
    "Resynchroniser les comptes",
    "Resynchroniser tous",
    "Les champs de configuration sensibles",
  ]) {
    assert.ok(services.includes(marker), `service detail panels missing ${marker}`);
  }
  for (const marker of [
    "Messagerie",
    "DNS",
    "Files et topics",
    "Zones et enregistrements",
    "AMQP 1.0/CBS wire",
    "backend injecté",
  ]) {
    assert.ok(messagingDns.includes(marker), `MessagingDNSScreen missing ${marker}`);
  }
  assert.ok(routes.includes('"platformMessagingDNS"') && routes.includes('"/platform/messaging-dns"'), "portalRoutes missing messaging/DNS route");
});

test("Portal exposes TOTP QR code, recovery codes and VPN runtime usage telemetry", () => {
  const account = readFileSync(new URL("./screens/AccountScreen.svelte", import.meta.url), "utf8");
  const vpn = readFileSync(new URL("./screens/VpnScreen.svelte", import.meta.url), "utf8");
  const peerList = readFileSync(new URL("./components/VpnPeerList.svelte", import.meta.url), "utf8");
  const services = serviceDetailSources();
  for (const marker of [
    "totpQrSvg",
    "QR code TOTP",
    "Codes de secours à usage unique",
    "recoveryCodes.join",
    "setup.otpauthUri",
  ]) {
    assert.ok(account.includes(marker), `AccountScreen missing ${marker}`);
  }
  for (const marker of [
    "VpnPeerList",
    "refreshVPNPeers",
  ]) {
    assert.ok(vpn.includes(marker), `VpnScreen missing ${marker}`);
  }
  for (const marker of [
    "formatHandshakeAge",
    "formatBytes",
    "formatBitrate",
    "formatPing",
    "vpnPeerStatus",
    "Montant ↑ client → serveur",
    "Descendant ↓ serveur → client",
    "Latence ICMP",
    "remoteEndpoint",
    "hasUsage",
  ]) {
    assert.ok(peerList.includes(marker), `VpnPeerList missing ${marker}`);
  }
  assert.ok(services.includes("VpnPeerList"), "service detail must reuse VpnPeerList");
});

test("Shared services quick access is available from resources and resource detail", () => {
  const resources = readFileSync(new URL("./screens/ResourcesScreen.svelte", import.meta.url), "utf8");
  const detail = readFileSync(new URL("./screens/ResourceDetailScreen.svelte", import.meta.url), "utf8");
  const overview = readFileSync(new URL("./screens/OverviewScreen.svelte", import.meta.url), "utf8");
  const access = readFileSync(new URL("./components/ServiceAccessPanel.svelte", import.meta.url), "utf8");
  const portal = readFileSync(new URL("./Portal.svelte", import.meta.url), "utf8");
  const accessTargets = readFileSync(new URL("./serviceAccess.ts", import.meta.url), "utf8");
  for (const source of [resources, detail, overview]) {
    assert.ok(source.includes("ServiceAccessPanel"), "screen missing ServiceAccessPanel");
  }
  for (const marker of ["ensureServiceAccess", "/shared-services/access", "/api/v1/platform/services", "loadNotifySelf"]) {
    assert.ok(portal.includes(marker), `Portal.svelte missing ${marker}`);
  }
  for (const marker of ["serviceAccessTarget", "Accès autorisé", "target.label"]) {
    assert.ok(access.includes(marker), `ServiceAccessPanel missing ${marker}`);
  }
  for (const marker of ["notifySelf", "serviceAccessLabel", "Ouvrir", "shared-services/ntfy/sso", "auth/oidc/login"]) {
    assert.ok(accessTargets.includes(marker), `serviceAccess missing ${marker}`);
  }
  assert.ok(detail.includes("sharedServiceForResource"), "ResourceDetail must map shared service resources");
});

test("Overview exposes triage summary counts and attention block", () => {
  const overview = readFileSync(new URL("./screens/OverviewScreen.svelte", import.meta.url), "utf8");
  for (const marker of ["Résumé de la souscription", "Ressources suivies", "À traiter", "Opérations en échec", "resourceFailedCount"]) {
    assert.ok(overview.includes(marker), `OverviewScreen missing ${marker}`);
  }
});

test("Resources screens expose result counts and corrected breadcrumb", () => {
  const resources = readFileSync(new URL("./screens/ResourcesScreen.svelte", import.meta.url), "utf8");
  const detail = readFileSync(new URL("./screens/ResourceDetailScreen.svelte", import.meta.url), "utf8");
  assert.ok(resources.includes("resource-count") && resources.includes("Aucune ressource dans cette souscription"), "ResourcesScreen missing count/empty distinction");
  assert.ok(detail.includes("actions.navigate(\"/resources\")}>Ressources</button>"), "ResourceDetail breadcrumb must start at Ressources");
});
