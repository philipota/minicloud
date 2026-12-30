import { test } from "node:test";
import assert from "node:assert/strict";
import { sharedServiceForResource, serviceAccessAllowed, serviceAccessTarget, resourceEndpoint, isResolvedEndpoint, SHARED_SERVICE_ORDER } from "./serviceAccess.ts";

test("shared service resources map to consistent service access entries", () => {
  assert.equal(sharedServiceForResource({ name: "ntfy", type: "container-app", provider: "compute", tags: { engine: "ntfy" } }), "ntfy");
  assert.equal(sharedServiceForResource({ name: "gotify", type: "container-app", provider: "compute" }), "gotify");
  assert.equal(sharedServiceForResource({ name: "files", type: "drive", provider: "storage" }), "drive");
  assert.equal(sharedServiceForResource({ name: "eurooffice", type: "eurooffice", provider: "office", tags: { engine: "eurooffice" } }), "drive");
  assert.equal(sharedServiceForResource({ name: "git", type: "git", provider: "dev" }), "git");
  assert.equal(sharedServiceForResource({ name: "unrelated", type: "notify", provider: "notify" }), "");
  assert.deepEqual(SHARED_SERVICE_ORDER, ["chat", "meet", "drive", "vpn", "git", "gotify", "ntfy", "dbstudio"]);
});

test("service access targets cover all shared services including ntfy SSO", () => {
  assert.equal(serviceAccessAllowed({ canUse: true }), true);
  assert.equal(serviceAccessAllowed({ canUse: false }), false);
  const ntfy = serviceAccessTarget({ id: "ntfy", endpoints: ["https://ntfy.homelab.ar-philipot.fr"] }, { tenant: { name: "homelab" }, notifySelf: {} });
  assert.equal(ntfy.kind, "link");
  assert.equal(ntfy.href, "/api/v1/tenants/homelab/shared-services/ntfy/sso");
  const gotify = serviceAccessTarget({ id: "gotify", endpoints: ["https://gotify.homelab.ar-philipot.fr"] }, { notifySelf: {} });
  assert.equal(gotify.href, "https://gotify.homelab.ar-philipot.fr/auth/oidc/login?name=MiniCloud");
  const ssoLoaded = serviceAccessTarget({ id: "gotify" }, { notifySelf: { gotify: { me: { ssoUrl: "/custom/sso" } } } });
  assert.equal(ssoLoaded.href, "/custom/sso");
  const vpn = serviceAccessTarget({ id: "vpn" }, {});
  assert.equal(vpn.kind, "route");
  assert.equal(vpn.route, "/vpn");
  for (const [id, href] of [["chat", "https://chat.example"], ["meet", "https://meet.example"], ["drive", "https://files.example"], ["git", "https://git.example"]]) {
    const target = serviceAccessTarget({ id, endpoints: [href] }, {});
    assert.equal(target.kind, "link");
    assert.equal(target.href, href);
  }
  const db = serviceAccessTarget({ id: "dbstudio", endpoints: ["https://db.example"] }, { dbstudio: { effectiveUrl: "https://db.effective.example" } });
  assert.equal(db.href, "https://db.effective.example");
});

test("service links reject unresolved placeholders and use concrete Drive resources", () => {
  assert.equal(isResolvedEndpoint("https://db.{tenantUid}.{internalDomain}"), false);
  assert.equal(isResolvedEndpoint("https://files.homelab.example.test"), true);
  const placeholderDb = serviceAccessTarget({ id: "dbstudio", endpoints: ["https://db.{tenantUid}.{internalDomain}"] }, { dbstudio: null });
  assert.equal(placeholderDb.kind, "none");
  const files = { name: "files", type: "drive", provider: "storage", spec: { host: "files.homelab.example.test" } };
  assert.equal(resourceEndpoint(files), "https://files.homelab.example.test");
  const drive = serviceAccessTarget({ id: "drive", endpoints: ["https://drive.minicloud.example.test"] }, {}, files);
  assert.equal(drive.href, "https://files.homelab.example.test");
  const chat = serviceAccessTarget({ id: "chat", endpoints: ["https://chat.minicloud.example.test"] }, { tenant: { name: "homelab" } });
  assert.equal(chat.href, "/api/v1/tenants/homelab/shared-services/chat/sso");
});
