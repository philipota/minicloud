import { test } from "node:test";
import assert from "node:assert/strict";
import { sharedServiceForResource, serviceAccessAllowed, serviceAccessTarget, resourceEndpoint, isResolvedEndpoint, serviceAccessLabel, SHARED_SERVICE_ORDER, SHARED_SERVICE_SHORT_LABELS } from "./serviceAccess.ts";

test("service access labels use uniform public service names", () => {
  const expected = [
    ["chat", "MiniCloud Chat"],
    ["meet", "MiniCloud Meet"],
    ["drive", "MiniCloud Drive"],
    ["vpn", "MiniCloud VPN"],
    ["git", "MiniCloud Git"],
    ["gotify", "MiniCloud Notify Gotify"],
    ["ntfy", "MiniCloud Notify Ntfy"],
    ["dbstudio", "MiniCloud Database Studio"],
    ["broker", "MiniCloud Message Broker"],
  ];
  for (const [id, publicName] of expected) {
    assert.equal(SHARED_SERVICE_SHORT_LABELS[id], publicName);
    assert.equal(serviceAccessLabel(id), `Ouvrir ${publicName}`);
  }
  for (const id of SHARED_SERVICE_ORDER) {
    const label = serviceAccessLabel(id);
    assert.ok(!label.includes("(SSO)"), `${id} label must not contain (SSO)`);
    assert.ok(!label.startsWith("SSO "), `${id} label must not start with SSO`);
  }
});

test("shared service resources map to consistent service access entries", () => {
  assert.equal(sharedServiceForResource({ name: "ntfy", type: "container-app", provider: "compute", tags: { engine: "ntfy" } }), "ntfy");
  assert.equal(sharedServiceForResource({ name: "gotify", type: "container-app", provider: "compute" }), "gotify");
  assert.equal(sharedServiceForResource({ name: "drive", type: "drive", provider: "storage" }), "drive");
  assert.equal(sharedServiceForResource({ name: "eurooffice", type: "eurooffice", provider: "office", tags: { engine: "eurooffice" } }), "drive");
  assert.equal(sharedServiceForResource({ name: "git", type: "git", provider: "dev" }), "git");
  assert.equal(sharedServiceForResource({ name: "broker", type: "broker", provider: "messaging" }), "broker");
  assert.equal(sharedServiceForResource({ name: "unrelated", type: "notify", provider: "notify" }), "");
  assert.deepEqual(SHARED_SERVICE_ORDER, ["chat", "meet", "drive", "vpn", "git", "gotify", "ntfy", "dbstudio", "broker"]);
});

test("service access targets cover all shared services including ntfy SSO", () => {
  assert.equal(serviceAccessAllowed({ canUse: true }), true);
  assert.equal(serviceAccessAllowed({ canUse: false }), false);
  const ntfy = serviceAccessTarget({ id: "ntfy", endpoints: ["https://ntfy.homelab.ar-philipot.fr"] }, { tenant: { name: "homelab" }, notifySelf: {} });
  assert.equal(ntfy.kind, "link");
  assert.equal(ntfy.href, "/api/v1/tenants/homelab/shared-services/ntfy/sso");
  assert.equal(ntfy.label, serviceAccessLabel("ntfy"));
  const gotify = serviceAccessTarget({ id: "gotify", endpoints: ["https://gotify.homelab.ar-philipot.fr"] }, { notifySelf: {} });
  assert.equal(gotify.href, "https://gotify.homelab.ar-philipot.fr/auth/oidc/login?name=MiniCloud");
  assert.equal(gotify.label, serviceAccessLabel("gotify"));
  const ssoLoaded = serviceAccessTarget({ id: "gotify" }, { notifySelf: { gotify: { me: { ssoUrl: "/custom/sso" } } } });
  assert.equal(ssoLoaded.href, "/custom/sso");
  assert.equal(ssoLoaded.label, serviceAccessLabel("gotify"));
  const vpn = serviceAccessTarget({ id: "vpn" }, {});
  assert.equal(vpn.kind, "route");
  assert.equal(vpn.route, "/vpn");
  assert.equal(vpn.label, serviceAccessLabel("vpn"));
  for (const [id, href] of [["chat", "https://chat.example"], ["drive", "https://drive.example"], ["git", "https://git.example"]]) {
    const target = serviceAccessTarget({ id, endpoints: [href] }, {});
    assert.equal(target.kind, "link");
    assert.equal(target.href, href);
    assert.equal(target.label, serviceAccessLabel(id));
  }
  const db = serviceAccessTarget({ id: "dbstudio", endpoints: ["https://db.example"] }, { dbstudio: { effectiveUrl: "https://db.effective.example" } });
  assert.equal(db.href, "https://db.effective.example");
  assert.equal(db.label, serviceAccessLabel("dbstudio"));
  const missingNotify = serviceAccessTarget({ id: "gotify" }, { notifySelf: {} });
  assert.equal(missingNotify.kind, "none");
  assert.equal(missingNotify.label, "MiniCloud Notify Gotify indisponible");
});

test("Drive and Git access links use MiniCloud SSO relays when a tenant exists", () => {
  for (const id of ["drive", "git"]) {
    const target = serviceAccessTarget({ id, endpoints: [`https://${id}.acme.example.test`] }, { tenant: { name: "acme" } });
    assert.equal(target.kind, "link");
    assert.equal(target.href, `/api/v1/tenants/acme/shared-services/${id}/sso`);
    assert.equal(target.label, serviceAccessLabel(id));
  }
  const encoded = serviceAccessTarget({ id: "drive", endpoints: ["https://drive.acme.example.test"] }, { tenant: { name: "team a/b" } });
  assert.equal(encoded.kind, "link");
  assert.equal(encoded.href, "/api/v1/tenants/team%20a%2Fb/shared-services/drive/sso");
  // Without a tenant the resource/platform endpoint fallback stays available.
  const driveResource = { name: "drive", type: "drive", provider: "storage", spec: { host: "drive.homelab.example.test" } };
  const driveFallback = serviceAccessTarget({ id: "drive", endpoints: ["https://drive.minicloud.example.test"] }, {}, driveResource);
  assert.equal(driveFallback.href, "https://drive.homelab.example.test");
  const gitFallback = serviceAccessTarget({ id: "git", endpoints: ["https://git.minicloud.example.test"] }, {});
  assert.equal(gitFallback.href, "https://git.minicloud.example.test");
});

test("MiniCloud Meet access routes to the meetings screen instead of the raw endpoint", () => {
  const target = serviceAccessTarget({ id: "meet", endpoints: ["https://meet.example.test"] }, { tenant: { name: "acme" } });
  assert.equal(target.kind, "route");
  assert.equal(target.route, "/platform/services?service=meet");
  assert.equal(target.label, "Ouvrir MiniCloud Meet");
  assert.notEqual(target.href, "https://meet.example.test/");
  assert.equal(target.href, undefined);
});

test("MiniCloud Message Broker access links to the resolved console endpoint", () => {
  const target = serviceAccessTarget({ id: "broker", endpoints: ["https://broker.acme.example.test"] }, {});
  assert.equal(target.kind, "link");
  assert.equal(target.href, "https://broker.acme.example.test");
  assert.equal(target.label, "Ouvrir MiniCloud Message Broker");
  const withTenant = serviceAccessTarget({ id: "broker", endpoints: ["https://broker.acme.example.test"] }, { tenant: { name: "acme" } });
  assert.equal(withTenant.kind, "link");
  assert.equal(withTenant.href, "/api/v1/tenants/acme/shared-services/broker/sso");
  assert.equal(withTenant.label, "Ouvrir MiniCloud Message Broker");
  const unavailable = serviceAccessTarget({ id: "broker", endpoints: ["https://broker.{tenantUid}.{internalDomain}"] }, {});
  assert.equal(unavailable.kind, "none");
  assert.equal(unavailable.label, "MiniCloud Message Broker indisponible");
});

test("service links reject unresolved placeholders and use concrete Drive resources", () => {
  assert.equal(isResolvedEndpoint("https://db.{tenantUid}.{internalDomain}"), false);
  assert.equal(isResolvedEndpoint("https://drive.homelab.example.test"), true);
  const placeholderDb = serviceAccessTarget({ id: "dbstudio", endpoints: ["https://db.{tenantUid}.{internalDomain}"] }, { dbstudio: null });
  assert.equal(placeholderDb.kind, "none");
  assert.equal(placeholderDb.label, "MiniCloud Database Studio indisponible");
  const driveResource = { name: "drive", type: "drive", provider: "storage", spec: { host: "drive.homelab.example.test" } };
  assert.equal(resourceEndpoint(driveResource), "https://drive.homelab.example.test");
  const drive = serviceAccessTarget({ id: "drive", endpoints: ["https://drive.minicloud.example.test"] }, {}, driveResource);
  assert.equal(drive.href, "https://drive.homelab.example.test");
  const chat = serviceAccessTarget({ id: "chat", endpoints: ["https://chat.minicloud.example.test"] }, { tenant: { name: "homelab" } });
  assert.equal(chat.href, "/api/v1/tenants/homelab/shared-services/chat/sso");
  assert.equal(chat.label, "Ouvrir MiniCloud Chat");
});
