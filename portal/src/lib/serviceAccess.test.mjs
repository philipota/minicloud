import { test } from "node:test";
import assert from "node:assert/strict";
import { sharedServiceForResource, serviceAccessAllowed, serviceAccessTarget, serviceAdminAllowed, serviceAdminTarget, resourceEndpoint, isResolvedEndpoint, serviceAccessLabel, SHARED_SERVICE_ORDER, SHARED_SERVICE_SHORT_LABELS } from "./serviceAccess.ts";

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
  for (const [id, href] of [["drive", "https://drive.example"], ["git", "https://git.example"]]) {
    const target = serviceAccessTarget({ id, endpoints: [href] }, {});
    assert.equal(target.kind, "link");
    assert.equal(target.href, href);
    assert.equal(target.label, serviceAccessLabel(id));
  }
  const chatTarget = serviceAccessTarget({ id: "chat", endpoints: ["https://chat.example"] }, {});
  assert.equal(chatTarget.kind, "route");
  assert.equal(chatTarget.route, "/platform/services?service=chat");
  assert.equal(chatTarget.label, serviceAccessLabel("chat"));
  const brokerTarget = serviceAccessTarget({ id: "broker", endpoints: ["https://broker.example"] }, {});
  assert.equal(brokerTarget.kind, "route");
  assert.equal(brokerTarget.route, "/platform/services?service=broker");
  assert.equal(brokerTarget.label, serviceAccessLabel("broker"));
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

test("MiniCloud Message Broker access opens the simple MiniCloud panel", () => {
  const target = serviceAccessTarget({ id: "broker", endpoints: ["https://broker.acme.example.test"] }, {});
  assert.equal(target.kind, "route");
  assert.equal(target.route, "/platform/services?service=broker");
  assert.equal(target.href, undefined);
  assert.equal(target.label, "Ouvrir MiniCloud Message Broker");
  const withTenant = serviceAccessTarget({ id: "broker", endpoints: ["https://broker.acme.example.test"] }, { tenant: { name: "acme" }, me: { brokerAdmin: true } });
  assert.equal(withTenant.kind, "route");
  assert.equal(withTenant.route, "/platform/services?service=broker");
  assert.equal(withTenant.label, "Ouvrir MiniCloud Message Broker");
  const placeholder = serviceAccessTarget({ id: "broker", endpoints: ["https://broker.{tenantUid}.{internalDomain}"] }, {});
  assert.equal(placeholder.kind, "route");
  assert.equal(placeholder.route, "/platform/services?service=broker");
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
  assert.equal(chat.kind, "route");
  assert.equal(chat.route, "/platform/services?service=chat");
  assert.equal(chat.href, undefined);
  assert.equal(chat.label, "Ouvrir MiniCloud Chat");
});

test("service admin links are gated by server-provided canAdmin/adminUrl metadata", () => {
  const standard = {
    tenant: { name: "acme" },
    sharedAccess: [
      { serviceId: "broker", canUse: true, canAdmin: false, adminUrl: "/api/v1/tenants/acme/shared-services/broker/sso" },
      { serviceId: "chat", canUse: true, canAdmin: false },
    ],
  };
  assert.equal(serviceAdminAllowed(standard, "broker"), false);
  assert.equal(serviceAdminAllowed(standard, "chat"), false);
  assert.equal(serviceAdminTarget(standard, "broker").kind, "none");
  assert.equal(serviceAdminTarget(standard, "chat").kind, "none");

  // A per-service canAdmin=false is authoritative even if /me has a stale role flag.
  const explicitDenied = {
    tenant: { name: "acme" },
    me: { brokerAdmin: true, chatAdmin: true },
    sharedAccess: [{ serviceId: "broker", canUse: true, canAdmin: false }, { serviceId: "chat", canUse: true, canAdmin: false }],
  };
  assert.equal(serviceAdminAllowed(explicitDenied, "broker"), false);
  assert.equal(serviceAdminAllowed(explicitDenied, "chat"), false);
  assert.equal(serviceAdminTarget(explicitDenied, "broker").kind, "none");

  const admin = {
    tenant: { name: "team a/b" },
    sharedAccess: [
      { serviceId: "broker", canUse: true, canAdmin: true, adminUrl: "/api/v1/tenants/team%20a%2Fb/shared-services/broker/sso" },
      { serviceId: "chat", canUse: true, canAdmin: true, adminUrl: "/api/v1/tenants/team%20a%2Fb/shared-services/chat/admin" },
    ],
  };
  assert.equal(serviceAdminAllowed(admin, "broker"), true);
  assert.equal(serviceAdminAllowed(admin, "chat"), true);
  const broker = serviceAdminTarget(admin, "broker");
  assert.equal(broker.kind, "link");
  assert.equal(broker.href, "/api/v1/tenants/team%20a%2Fb/shared-services/broker/sso");
  assert.equal(broker.label, "Administration Artemis");
  const chat = serviceAdminTarget(admin, "chat");
  assert.equal(chat.kind, "link");
  assert.equal(chat.href, "/api/v1/tenants/team%20a%2Fb/shared-services/chat/admin");
  assert.equal(chat.label, "Administration Snikket");

  // Missing adminUrl falls back only to known relative endpoints; unsafe URLs are ignored.
  const noUrl = {
    tenant: { name: "acme" },
    sharedAccess: [
      { serviceId: "broker", canAdmin: true },
      { serviceId: "chat", canAdmin: true, adminUrl: "https://evil.example/admin" },
    ],
  };
  assert.equal(serviceAdminTarget(noUrl, "broker").href, "/api/v1/tenants/acme/shared-services/broker/sso");
  assert.equal(serviceAdminTarget(noUrl, "chat").href, "/api/v1/tenants/acme/shared-services/chat/admin");
  const protocolRelative = { tenant: { name: "acme" }, sharedAccess: [{ serviceId: "broker", canAdmin: true, adminUrl: "//evil.example/x" }] };
  assert.equal(serviceAdminTarget(protocolRelative, "broker").href, "/api/v1/tenants/acme/shared-services/broker/sso");

  // Fallback /me flags only apply when no per-service access object is present.
  assert.equal(serviceAdminAllowed({ me: { brokerAdmin: true } }, "broker"), true);
  assert.equal(serviceAdminAllowed({ me: { chatAdmin: true } }, "chat"), true);
  assert.equal(serviceAdminAllowed({ me: { brokerAdmin: false } }, "broker"), false);
  // The admin link stays the only Artemis console entry; Ouvrir opens the panel route.
  const legacy = serviceAccessTarget({ id: "broker", endpoints: ["https://broker.acme.example.test"] }, { tenant: { name: "acme" }, me: { brokerAdmin: true } });
  assert.equal(legacy.kind, "route");
  assert.equal(legacy.route, "/platform/services?service=broker");
  assert.equal(serviceAdminTarget({ tenant: { name: "acme" }, sharedAccess: [{ serviceId: "broker", canAdmin: true, adminUrl: "/api/v1/tenants/acme/shared-services/broker/sso" }] }, "broker").href, "/api/v1/tenants/acme/shared-services/broker/sso");
});
