# MiniCloud Security, KeyVault and Secret Projection Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Harden MiniCloud's secret lifecycle, make KeyVault the single source of truth, project file secrets atomically without restart when the application reloads them, keep Podman secrets only for env-only workloads, and finish with a final env-secret reduction pass.

**Architecture:** KeyVault management actions and the data plane share one DB-backed encrypted store with versioned secrets, persisted keys/certificates and scoped RBAC. A per-pod `secret-sync` sidecar pulls file bindings from KeyVault and writes them atomically into a shared read-only-mounted directory; env-only secrets remain Podman `type=env` secrets with container restart. MSI/PKI identities separate capacities and portal secret display is memory-only and purged by scope/epoch.

**Tech Stack:** Go 1.27, Svelte 5/SvelteKit, systemd + Podman rootless runtime, OpenTofu provider, internal PKI/Identity/MSI, SQL store, `minicloud-sidecar` Go binary.

**Spec:** `docs/superpowers/specs/2026-12-30-security-secrets-projection-design.md`

## Global Constraints

- Never print, log, commit, return in errors or store in audit any secret value; tests use synthetic values only.
- Preserve public URLs, existing API/CLI/OpenTofu response shapes unless explicitly versions; keep dark theme and existing UI navigation.
- Do not commit `.env`, `terraform.tfvars`, `AGENTS.md`, `.opencode/agents/`, `.agents/`, `opencode.json`, `skills-lock.json`, or untracked lock files.
- File secrets are delivered only through `secret-sync` projection; env-only secrets stay Podman secrets `type=env` with container restart. No derived env image/wrapper.
- Never write progressively into a projected secret file; use temp file in same directory, `fsync`, atomic `rename`, directory `fsync` (or versioned directory + `current` symlink swap).
- Secret files never appear in `Resource.Spec`, `resource.json`, systemd unit args, logs, audit metadata or backups.
- Keep `SecretEnv`/Podman env path working during migration; remove only Podman file-secret usage.
- Bootstrap roots (`secrets.key`, OIDC/MSI signing key, PKI keys, setup token) never live only in KeyVault.
- Every task runs its focused tests before commit; final validation runs `./scripts/ci_local.sh`, portal tests/check/build, graphify update and homelab E2E.

## Review Focus

- Stale in-flight secret response arriving after route/scope/logout change must not repopulate portal secret state; pinned by Task 3 tests.
- Projection writer must never expose a partially written file, follow a symlink outside the projection root, or leave a mixed multi-file bundle; pinned by Task 13 tests.
- Master-key rotation with old and new ciphertexts must keep multi-instance reads working and reject AAD swapping; pinned by Task 9 tests.
- A file secret must not leave a Podman file secret behind, and an env-only secret must not silently move to file projection; pinned by Task 15 and Task 21 tests.
- Legacy Meet/ntfy links must remain compatible while new URLs never expose long-lived secrets; pinned by Task 6 tests.

## Security Audit Coverage

This plan covers the complete audit, not only secret projection:

- **Portail/API F1–F13**: Task 1 (no-store/ETag), Task 2 (bearer/logout), Task 3 (scope purge/epoch/portal cache), Task 4 (SecretReveal/clipboard), Task 5 (form cleanup), Task 6 (ntfy/Meet URLs + meeting passwords), Task 7 (root secrets/errors/VPN/settings), Task 8 (Forgejo/DB Studio/MFA).
- **Backend/KeyVault/MSI audit 1–19**: Task 9 (AAD/master key), Task 10 (unified KeyVault + migration + multi-instance), Task 11 (keys/certs persistence + scoped RBAC), Task 12–15 (file projection, atomic sync, platform/provider migration), Task 16 (rotation/restart policy), Task 17 (platform identities/MSI), Task 18 (shared adapters refs, managed OIDC, host/static secrets), Task 19 (leases/gateways).
- **Additional audit notes**: Task 1 (OIDC token no-store), Task 3 (portal cache deny-list), Task 7 (OIDC issuance audit metadata), Task 8 (MFA pending setup expiry/recovery policy), Task 20 (compatibility docs + semgrep qualification), Task 21–23 (final env-secret reduction and verification).

---

## Lot 0 — Pre-audit unfinished delivery actions (must be completed before this plan)

> **Statut 2026-12-30 : terminé.** Déploiement initial 0.7.54 effectué, régressions Chat/Meet/Euro-Office corrigées via les releases 0.7.55 à 0.7.57. Dernier déploiement : **0.7.57** ; E2E homelab final : **40 PASS / 0 FAIL** ; self-test OK ; artefacts de test nettoyés. Le correctif Meet interdit désormais toute création de salle non authentifiée (404 sur salle inconnue, plus de domaine invité anonyme, JWT invité non-modérateur uniquement pour une salle existante).

These actions were still open when the security audit started. They are
prerequisites and are not part of the new security architecture work.

### Task 0.1: Deploy published MiniCloud 0.7.54 to the homelab

**Files:**
- Verify/modify: `/home/app/github/homelab/bootstrap/terraform.tfvars` (`minicloud_version = "0.7.54"` already set)
- Use: `/home/app/github/homelab/scripts/deploy.sh`

**Interfaces:**
- Release `minicloud-v0.7.54` assets and provider installed at `~/.local/opt/minicloud/current` and `~/.local/share/opentofu/plugins/.../minicloud/0.7.54`.
- Deployment leaves `minicloudd.service` and platform pods healthy at version 0.7.54.

- [x] **Step 1: Confirm current deployed version is 0.7.53 and release 0.7.54 is published**

Run: `readlink -f ~/.local/opt/minicloud/current && ~/.local/opt/minicloud/current/bin/minicloudctl --version && gh release view minicloud-v0.7.54`  
Expected: current is 0.7.53 and release exists before deploy.

- [x] **Step 2: Deploy 0.7.54 with existing script**

Run: `cd /home/app/github/homelab && ./scripts/deploy.sh --yes`  
Expected: bootstrap and platform apply succeed, deployment finishes without errors.

- [x] **Step 3: Verify deployed version and health**

Run: `readlink -f ~/.local/opt/minicloud/current && ~/.local/opt/minicloud/current/bin/minicloudctl --version && ~/.local/opt/minicloud/current/bin/minicloudctl system status --prefix ~/.local/opt/minicloud --json | head -80`  
Expected: version 0.7.54; minicloudd and platform services active/healthy.

- [x] **Step 4: Commit any homelab deployment config change if needed**

Do not commit `.env`, `terraform.tfvars`, or `.terraform.lock.hcl`. Push homelab commits only if requested; keep working tree clean of tracked changes.

### Task 0.2: Run the complete live E2E suite on 0.7.54

**Files:**
- Use: `/home/app/github/homelab/scripts/e2e-platform.py`
- Use build helper: `/home/app/github/arp-homelab/scripts/e2e-helper` (built to `/tmp/opencode/e2e-helper` as in previous runs)

**Interfaces:**
- Full E2E exercises public/private surfaces, OIDC flows (Forgejo/Drive/DB Studio/Gotify/Chat/Meet), ntfy app password, VPN, Drive editors, TURN/XMPP, passkey lifecycle and cleanup.
- No secret printed; test accounts/artifacts cleaned at start and end.

- [x] **Step 1: Ensure E2E helper matches current product source**

Run: `cd /home/app/github/arp-homelab && go build -o /tmp/opencode/e2e-helper ./scripts/e2e-helper` (or use existing documented helper build command from homelab README)  
Expected: helper binary built without error.

- [x] **Step 2: Run full live E2E suite against 0.7.54**

Run: `cd /home/app/github/homelab && python3 scripts/e2e-platform.py`  
Expected: all checks PASS, 0 FAIL; cleanup completes without leaving `e2e-*`/`test-*` accounts or artifacts.

- [x] **Step 3: Record results and fix any live regression before starting Lot 1**

If any check fails, reproduce, fix in product/homelab, rebuild/re-release if needed, redeploy and rerun until all pass. Do not start security architecture implementation with failing pre-audit validation.

- [x] **Step 4: Verify passkey on a real OIDC external flow where browser automation permits**

Run the E2E passkey checks and, if a real WebAuthn browser session is available, test login from an OIDC service through `/identity` passkey button; record evidence. If no real authenticator is available, document the limitation and rely on E2E passkey lifecycle checks; do not claim hardware WebAuthn validation.

### Task 0.3: Final pre-audit cleanup and baseline capture

**Files:**
- Use: `/home/app/github/homelab/scripts/e2e-platform.py` cleanup paths
- Check: `/home/app/github/homelab` git status/log

**Interfaces:**
- No leftover test users/meetings/tokens/resources/notification topics from E2E.
- Working tree contains no secrets/untracked agent files staged; baseline 0.7.54 deployed.

- [x] **Step 1: Verify test cleanup**

Run: `cd /home/app/github/homelab && python3 scripts/e2e-platform.py --self-test` and inspect E2E cleanup output (no `e2e-`/`test-` residual principals/resources).  
Expected: self-test OK and no test artifacts left.

- [x] **Step 2: Capture baseline state for security work**

Run: `git -C /home/app/github/arp-homelab log --oneline -3 && git -C /home/app/github/homelab status -sb`  
Expected: product on committed docs/plan baseline; homelab tracked files clean (only expected ignored/untracked lock files if any).

- [x] **Step 3: Report baseline before Lot 1**

Report deployed version, E2E pass/fail counts, any limitation (e.g. real WebAuthn), and confirm Lot 0 complete before executing Lot 1.

---

## Lot 1 — Portal/API security

### Task 1: Global no-store headers and reveal ETag removal

**Files:**
- Modify: `internal/server/server.go`
- Modify: `internal/server/vault_handlers.go`
- Create: `internal/server/cache_headers_test.go`

**Interfaces:**
- Consumes: existing `Server.security(next http.Handler) http.Handler`.
- Produces: `func isNoStorePath(path string) bool` returning true for `/api`, `/api/`, `/auth/`, `/identity/` dynamic routes; `security` sets `Cache-Control: no-store`, `Pragma: no-cache`, `Expires: 0` on those paths.

- [ ] **Step 1: Write failing test**

```go
func TestSecurityMiddlewareNoStoreDynamicPaths(t *testing.T) {
    // GET /api/v1/me, POST /auth/login, POST /identity/acme/v1/token
    // assert Cache-Control contains no-store, Pragma == no-cache, Expires == 0
}
func TestVaultRevealDoesNotSetETag(t *testing.T) {
    // authenticated reveal response has no ETag header and has no-store
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/server -run 'TestSecurityMiddlewareNoStoreDynamicPaths|TestVaultRevealDoesNotSetETag' -v`  
Expected: FAIL for `/auth/`/`/identity/` headers and ETag.

- [ ] **Step 3: Implement `isNoStorePath` and wire headers in `security`; remove `.Header().Set("ETag", ...)` from `vault_handlers.go` reveal response**

Do not set no-store on static assets or discovery/JWKS paths; keep `Pragma` alongside `Cache-Control`.

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/server -run 'TestSecurityMiddlewareNoStoreDynamicPaths|TestVaultRevealDoesNotSetETag' -v`  
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/server/server.go internal/server/vault_handlers.go internal/server/cache_headers_test.go
git commit -m "fix(security): mark dynamic auth/api responses no-store and drop reveal ETag"
```

### Task 2: Portal bearer memory-only, server revocation and logout cleanup

**Files:**
- Modify: `internal/server/handlers.go`
- Modify: `internal/server/server.go`
- Create: `internal/server/auth_revoke_test.go`
- Modify: `portal/src/lib/Portal.svelte`
- Modify: `portal/src/lib/uiSystem.test.mjs`

**Interfaces:**
- Produces: `func (s *Server) handleAuthTokenRevoke(w http.ResponseWriter, r *http.Request)` on `POST /api/v1/auth/token/revoke`; reads bearer token with `auth.BearerToken(r)`, calls `s.deps.Tokens.RevokeRaw(ctx, token)`, returns 204 even for already-invalid tokens.
- Portal `actions.logout` awaits revoke when bearer exists, then always attempts `/auth/logout` when `csurf` exists; `login` clears `clientSecret` on error too.

- [ ] **Step 1: Write failing Go and portal tests**

```go
func TestAuthTokenRevokeInvalidatesBearer(t *testing.T) {
    // issue service principal token, POST /api/v1/auth/token/revoke with bearer,
    // then GET /api/v1/me with same bearer must be 401
}
```
In `uiSystem.test.mjs`, assert `Portal.svelte` contains no `sessionStorage.setItem("minicloud_token"` and calls `/api/v1/auth/token/revoke`.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/server -run TestAuthTokenRevokeInvalidatesBearer -v && cd portal && npm test`  
Expected: FAIL (404 route, portal test fails).

- [ ] **Step 3: Implement route, handler and portal changes**

Register `POST /api/v1/auth/token/revoke` near `/api/v1/auth/token`; in portal remove token persistence/restore, clear `clientSecret` in `finally` on login failure, revoke bearer before cookie logout, always try cookie logout if CSRF present.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/server -run TestAuthTokenRevokeInvalidatesBearer -v && cd portal && npm test`  
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/server/handlers.go internal/server/server.go internal/server/auth_revoke_test.go portal/src/lib/Portal.svelte portal/src/lib/uiSystem.test.mjs
git commit -m "fix(auth): revoke bearer on logout and keep portal token in memory"
```

### Task 3: Purge all secret state on scope changes and guard every secret response

**Files:**
- Modify: `portal/src/lib/Portal.svelte`
- Modify: `portal/src/lib/platformSurfaces.ts`
- Modify: `portal/src/lib/portalApi.ts`
- Modify: `portal/src/lib/portalCache.ts`
- Modify: `portal/src/lib/uiSystem.test.mjs`

**Interfaces:**
- `secretRequestScope(serviceId)` includes tenant, subscription UID, principal UID, route name/service/uid and serviceId.
- `actions.refreshAll` and `actions.switchSubscription` call `purgeSecrets()` and `invalidateCache()` before re-fetching; `resetSessionState` clears cache.
- All secret fetchers (`loadVPNPeerConfig`, `revealSecret`, `issueDatabaseCredential`, `createApplication`, `rotateApplicationSecret`, `loadSharedMeeting`) use `captureSecretRequest`/`secretRequestIsCurrent` before assigning secret result.
- `PortalApi` request initialization sets `cache: "no-store"` on API calls; `AsyncCache` has a path denylist excluding `secret`, `credential`, `mfa`, `vault`, `config`, `tokens`, `me`, `sso`, `peers` (case-insensitive).

- [ ] **Step 1: Write failing portal tests**

Add tests asserting:
- `refreshAll` and `switchSubscription` include `purgeSecrets(` and `invalidateCache(`;
- each named secret handler contains `captureSecretRequest` and `secretRequestIsCurrent`;
- `secretRequestScope` includes `subscriptionUid`;
- `portalApi.ts` sets `cache: "no-store"` and `AsyncCache` refuses a sensitive path from the denylist.

- [ ] **Step 2: Run test to verify it fails**

Run: `cd portal && npm test`  
Expected: FAIL on source assertions.

- [ ] **Step 3: Implement scope purge, guarded responses and portal cache hardening**

In `switchSubscription`, set subscription then `purgeSecrets()` before `refreshAll`; in `refreshAll` invalidate cache and purge secrets before `me` fetch; ensure a response failing `secretRequestIsCurrent` returns without assigning secret fields; set fetch `cache: "no-store"` and deny sensitive paths in `AsyncCache`.

- [ ] **Step 4: Run test to verify it passes**

Run: `cd portal && npm test && npm run check`  
Expected: PASS, 0 errors.

- [ ] **Step 5: Commit**

```bash
git add portal/src/lib/Portal.svelte portal/src/lib/platformSurfaces.ts portal/src/lib/portalApi.ts portal/src/lib/portalCache.ts portal/src/lib/uiSystem.test.mjs
git commit -m "fix(portal): purge secrets on scope changes and guard stale secret responses"
```

### Task 4: Shared `SecretReveal` display with auto-hide and clipboard clearing

**Files:**
- Create: `portal/src/lib/components/SecretReveal.svelte`
- Modify: `portal/src/lib/Portal.svelte`
- Modify: `portal/src/lib/screens/AccountScreen.svelte`
- Modify: `portal/src/lib/components/service-detail/ChatServicePanel.svelte`
- Modify: `portal/src/lib/components/service-detail/NotifyServicePanel.svelte`
- Modify: `portal/src/lib/components/service-detail/MeetServicePanel.svelte`
- Modify: `portal/src/lib/screens/VpnScreen.svelte`
- Modify: `portal/src/lib/components/WireGuardConfigPanel.svelte`
- Modify: `portal/src/lib/screens/ResourceDetailScreen.svelte`
- Modify: `portal/src/lib/screens/VaultScreen.svelte`
- Modify: `portal/src/lib/screens/IdentityApplicationScreen.svelte`
- Modify: `portal/src/lib/uiSystem.test.mjs`

**Interfaces:**
- Create `SecretReveal.svelte` props `{ value, label, copyValue, autoHideMs = 120000, onhide }`; exposes `Masquer` button, calls `onhide`, clears copied pending timeout on destroy.
- Portal `actions.copy(value, label, secret = false)` schedules clipboard overwrite `""` after 45s for secret copies and clears timer on logout/route change.

- [ ] **Step 1: Write failing portal source/behavior tests**

Assert `SecretReveal.svelte` exists, includes `setTimeout` auto-hide and `onDestroy`, all selected panels use `SecretReveal` or `Secret` prop for secret values, and `actions.copy` clears clipboard for secret values.

- [ ] **Step 2: Run test to verify it fails**

Run: `cd portal && npm test`  
Expected: FAIL missing component.

- [ ] **Step 3: Implement component and integrate panels**

Replace raw `<pre>`/recovery code/JWT displays with `SecretReveal`; wire `onhide` to existing clear actions (`clearChatCredential`, `clearNotifySecret`, `clearSelectedMeeting`, `app.vpnPeerConfig = null`, reveal hide); ensure route purge clears timers.

- [ ] **Step 4: Run Svelte autofixer/check/tests**

Use `svelte-autofixer` on every changed `.svelte`, then run `cd portal && npm test && npm run check && npm run build`  
Expected: PASS, 0 errors/warnings.

- [ ] **Step 5: Commit**

```bash
git add portal/src
git commit -m "feat(portal): add SecretReveal with auto-hide and clipboard clearing"
```

### Task 5: Clear local secret form state on close/cancel and mask KeyVault inputs

**Files:**
- Modify: `portal/src/lib/screens/IdentityUsersScreen.svelte`
- Modify: `portal/src/lib/screens/ResourceDetailScreen.svelte`
- Modify: `portal/src/lib/screens/VaultScreen.svelte`
- Modify: `portal/src/lib/screens/PlatformSettingsScreen.svelte`
- Modify: `portal/src/lib/components/service-detail/MeetServicePanel.svelte`
- Modify: `portal/src/lib/uiSystem.test.mjs`

**Interfaces:**
- Each drawer/panel close/cancel handler clears all secret-bearing local variables (`newUser.password`, `resetPassword`, `actionParams`, `editEntries`, `editEntriesOriginal`, `meetingPassword`, `meetingEditPassword`, settings `draft` secret fields/`advancedJson`).
- KeyVault `put-secret` action uses a password input for `value` and never renders previous value after close/success.

- [ ] **Step 1: Write failing tests**

Assert each screen has clearing in close/cancel and that `ResourceDetailScreen.svelte` uses `type="password"`/masked secret input for `put-secret`.

- [ ] **Step 2: Run test to verify it fails**

Run: `cd portal && npm test`  
Expected: FAIL.

- [ ] **Step 3: Implement cleanup and masked inputs**

Clear state immediately when closing drawers and after successful actions; ensure settings reset refreshes from server without retaining secret strings.

- [ ] **Step 4: Run tests/check**

Run: `cd portal && npm test && npm run check`  
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add portal/src
git commit -m "fix(portal): clear secret form state and mask KeyVault secret inputs"
```

### Task 6: ntfy one-time SSO ticket, Meet fragment moderator URL and meeting secret cleanup

**Files:**
- Modify: `internal/server/shared_notify.go`
- Modify: `internal/sharedservices/ntfy.go`
- Modify: `internal/server/shared_meet.go`
- Modify: `internal/sharedservices/meet.go`
- Modify: `internal/meetbackend/backend.go`, `internal/chatbackend/backend.go`
- Modify: `portal/src/lib/serviceAccess.ts`
- Modify: `portal/src/lib/components/service-detail/MeetServicePanel.svelte`
- Create/modify tests: `internal/server/security_secret_urls_test.go`, `internal/meetbackend/backend_test.go`, `portal/src/lib/uiSystem.test.mjs`

**Interfaces:**
- ntfy SSO route creates a short-lived (60s) single-use ticket stored encrypted/DB with `{tenantUID, principalUID, ntfyTokenRef, expiresAt, usedAt}`; redirect fragment carries `ticket=<opaque>` only. Existing legacy `#token=` handling stays read-compatible for already-issued tokens until next SSO/revocation; next SSO revokes/replaces the old web token.
- `sharedservices.Meet` builds moderator URL with `#jwt=`; server still accepts old `?jwt=` links until JWT expiry at Jitsi side.
- `handleSharedMeetRevoke` deletes `sharedMeetingPasswordRef` and metadata; `meetbackend.revokeRoom` scrubs `RoomPolicy.Password` while keeping revocation tombstone; internal meet/chat backend JSON responses set `Cache-Control: no-store` and `Pragma: no-cache`.

- [ ] **Step 1: Write failing tests**

Go tests assert ntfy SSO redirect contains `#ticket=` and not the long-lived token; second ticket use fails; Meet moderator URL contains `#jwt=` and not `?jwt=`; revoked/expired meet backend state has empty password; internal meet/chat backend JSON has no-store/Pragma; portal source test asserts Meet link uses fragment.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/server ./internal/meetbackend -run 'SecretURL|Moderator|RevokeRoom' -v && cd portal && npm test`  
Expected: FAIL.

- [ ] **Step 3: Implement ticket store/endpoint, fragment URL, revocation cleanup**

Ensure `Cache-Control: no-store` + `Pragma: no-cache`; audit metadata only reference/ticket ID; never log token/password.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/server ./internal/meetbackend ./internal/sharedservices -run 'SecretURL|Moderator|RevokeRoom|Ntfy' -v && cd portal && npm test`  
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/server internal/sharedservices internal/meetbackend portal/src
git commit -m "fix(security): replace long-lived URL secrets with short-lived fragments/tickets"
```

### Task 7: Root secrets cleanup, error sanitization and atomic settings secrets

**Files:**
- Modify: `internal/bootstrap/bootstrap.go`
- Modify: `internal/server/server.go`
- Modify: `internal/server/shared_vpn.go`, `shared_notify.go`, `shared_meet.go`, `vault_handlers.go`, `credentials_handlers.go`, `resource_handlers.go`, `handlers.go`, `identity_provider_handlers.go` (token issuance audit)
- Modify: `internal/audit/audit.go`
- Modify: `internal/settings/service.go`
- Modify: `internal/server/shared_vpn_admin.go`
- Create: `internal/server/error_redaction_test.go`, `internal/settings/atomic_secret_test.go`
- Modify: `internal/bootstrap/bootstrap_test.go`

**Interfaces:**
- `bootstrap` removes `identity_signing_key.pem` and `setup.token` after successful seal/consumption; server fallback does not create persistent plaintext key.
- `handleIdentityToken` records audit metadata for token issuance/refresh (`clientId`, token UID/type, result) without access/refresh/ID token values, and keeps `Cache-Control: no-store`, `Pragma: no-cache` on token/revoke/introspect/logout responses.
- Add `func sanitizePublicError(err error) string` in `internal/server/errors.go` used by public shared/vault/credential/resource/settings error writers; never interpolate request bodies/params/secret values.
- Audit `redactMap` covers `jwt`, `pass`, `authorization`, `cookie`, `apiKey`, `encryptionKey`, `privateKey`, `secretRef`.
- Settings `Apply` writes secrets before committing the Setting JSON path; on failure no dangling ref remains.
- VPN peer config: stop duplicating `privateKey` (return canonical `config`; deprecated compatibility alias only if existing client test requires), decrypt on demand with rate limit/step-up policy hook, no long-lived process plaintext cache.
- Action body decoding uses `http.MaxBytesReader` / `decodeJSON` size cap.

- [ ] **Step 1: Write failing tests**

Test bootstrap file removal, audit redaction of new keys, sanitizer hides sentinel secret string from error, settings failure leaves old setting unchanged, action body over limit returns 413, VPN config response has no duplicate privateKey field and re-fetch requires allowed policy, and OIDC token exchange writes an audit event without any issued token value.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/bootstrap ./internal/server ./internal/audit ./internal/settings -run 'RootSecret|Redact|Sanitize|Atomic|BodyLimit|VPN' -v`  
Expected: FAIL.

- [ ] **Step 3: Implement changes**

Use `os.Remove` only after DB seal confirmed; keep backward read compatibility for settings refs; re-encrypt VPN config from secret store per authorized request.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/bootstrap ./internal/server ./internal/audit ./internal/settings -v`  
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/bootstrap internal/server internal/audit internal/settings
git commit -m "fix(security): remove root secret files, sanitize errors and make settings secrets atomic"
```

### Task 8: Forgejo argv, DB Studio rotation and MFA fixes

**Files:**
- Modify: `internal/providers/git.go`
- Modify: `internal/server/dbstudio_handlers.go`
- Modify: `internal/providers/dbstudio.go`
- Modify: `internal/mfa/mfa.go`
- Modify: `internal/server/mfa_handlers.go`
- Modify: `portal/src/lib/screens/AccountScreen.svelte`
- Modify tests: `internal/providers/git_test.go`, `internal/server/dbstudio_test.go` (create if absent), `internal/mfa/mfa_test.go`, `portal/src/lib/uiSystem.test.mjs`

**Interfaces:**
- Forgejo admin commands never receive secrets in argv; pass via env/stdin/file matching messaging provider pattern.
- `POST /dbstudio/client-secret` rotates `secretRefs["oidcClientSecret"]`, persists new OAuth hash and updates resource reconcile/apply atomically.
- MFA disable accepts `{password}` or `{code}`; Account screen sends `code` when input is TOTP/recovery code; `SetupTOTP` does not reset `verify` rate limit.
- Pending TOTP setup stores `expiresAt` (10 minutes) and confirmation rejects expired setup; recovery-code regeneration/rotation is audited and supported without forced expiry of active TOTP secrets.

- [ ] **Step 1: Write failing tests**

Assert generated Forgejo exec argv contains no password/secret values; DB Studio rotation updates both hash and secretRef; MFA disable with code works and setup keeps verify counters; expired pending TOTP setup cannot be confirmed; recovery-code regeneration invalidates old hashes and records audit metadata.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/providers ./internal/mfa ./internal/server -run 'Forgejo|DBStudio|MFA' -v && cd portal && npm test`  
Expected: FAIL.

- [ ] **Step 3: Implement fixes**

Use `execInResource` env/stdin; update secret ref before/with OAuth hash using same helper; adjust MFA payload and tests.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/providers ./internal/mfa ./internal/server -run 'Forgejo|DBStudio|MFA' -v && cd portal && npm test`  
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/providers internal/server internal/mfa portal/src
git commit -m "fix(security): remove argv secrets, fix DB Studio rotation and MFA disable"
```

---

## Lot 2 — Unified KeyVault

### Task 9: Versioned master-key keyring and AAD-bound secret encryption

**Files:**
- Create: `internal/secrets/keyring.go`
- Modify: `internal/secrets/secrets.go`
- Modify: `internal/domain/model.go`
- Modify: `internal/store/secrets.go`
- Create/modify store schema migration files under `internal/store/ent/schema` / migration package
- Create: `internal/secrets/keyring_test.go`, `internal/secrets/secrets_test.go`

**Interfaces:**
- `type Keyring struct { ActiveKeyID string; Keys map[string][]byte }`
- `func LoadOrCreateKeyring(path string) (*Keyring, error)`; existing 32-byte file path is treated as key version `"v1"`.
- `func NewServiceWithKeyring(st *store.Store, kr *Keyring) (*Service, error)`
- `domain.Secret` gains `KeyID string`; `secrets.Service` seals with active key and AAD `[]byte(tenantUID+"|"+ref+"|"+strconv.Itoa(version))`, opens with row's `KeyID`/version, reads legacy rows without AAD and lazily rewrites them on next Rotate.
- `func (s *Service) RotateMasterKey(ctx context.Context, newKeyID string, newKey []byte) (int, error)` adds key to keyring, re-encrypts rows in batches under a DB advisory lock, updates `ActiveKeyID` at end; `Reveal` works across old/new versions while rotation runs.

- [ ] **Step 1: Write failing tests**

```go
func TestSecretsKeyringRotationKeepsOldRowsReadable(t *testing.T) {
    // Put secret with v1, add v2 rotate master key, Reveal old row and new row
}
func TestSecretsAADRejectsRecordSwap(t *testing.T) {
    // copy ciphertext/nonce from tenantA/refA into tenantB/refB row; Reveal must fail
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/secrets -run 'KeyringRotation|AADRejects' -v`  
Expected: FAIL (no keyring/AAD).

- [ ] **Step 3: Implement keyring, AAD versioned encryption and schema migration**

Keep `NewService` as single-key wrapper for callers; persist `KeyID` with secret; update store rotate/insert methods; never log key bytes.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/secrets ./internal/store -v`  
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/secrets internal/domain internal/store
git commit -m "feat(secrets): add versioned keyring, AAD binding and online master-key rotation"
```

### Task 10: Canonical KeyVault repository, secret versions and migration

**Files:**
- Create: `internal/keyvault/repository.go`
- Create: `internal/keyvault/repository_test.go`
- Modify: `internal/keyvault/api.go`
- Modify: `internal/server/compat_middleware.go`
- Modify: `internal/server/keyvault_handlers.go`
- Modify: `internal/providers/keyvault.go`
- Create: `internal/server/keyvault_unified_test.go`

**Interfaces:**
- `type VaultStore interface` in `internal/keyvault/repository.go` with methods:
  `EnsureVault(ctx, tenantUID, vault, baseURL string) (VaultRecord, error)`,
  `ListSecrets/GetSecretVersion/PutSecretVersion/DeleteSecretVersion` using existing `SecretItem`/`SecretBundle`/`SecretSetParameters` shapes,
  `ListKeys/GetKeyVersion/PutKeyVersion/DeleteKeyVersion`,
  `ListCertificates/GetCertificateVersion/PutCertificateVersion/DeleteCertificateVersion`.
- `func NewDBRepository(st *store.Store, sec *secrets.Service) *DBRepository` implements `VaultStore`; metadata tables keyed by `(tenantUID, vault, name, version)` and encrypted payloads stored through `secrets.Service` with ref `secret://<vaultUID>/<name>@<version>` while current-version ref remains `secret://<vaultUID>/<name>` for compatibility.
- `func MigrateKeyVaultSnapshots(ctx context.Context, repo *DBRepository, stateDir string) (MigrationReport, error)` imports encrypted snapshot secrets and central refs idempotently; conflicts return names only (no values) and do not overwrite.
- `keyVaultProvider` constructor accepts `repo *keyvault.DBRepository` (or `VaultStore`) and `ActionWithParams` uses `repo.PutSecretVersion/DeleteSecretVersion`; `Server` data-plane `persistentKeyVaultService` uses DB repository instead of `stateDir/keyvault` snapshot; startup runs migration before serving.

- [ ] **Step 1: Write failing tests**

Tests assert provider `put-secret` is visible through `/api/v1/keyvault/{vault}/secrets/{name}` and vice versa; versions list and ETag update; conflicting snapshot/central values fail without overwrite; two repository instances see each other's updates; no snapshot file written after migration.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/server ./internal/keyvault -run 'Unified|Migrate|Repository' -v`  
Expected: FAIL.

- [ ] **Step 3: Implement DB repository and wire provider/data plane**

Persist metadata transactionally; keep snapshot migration report non-secret; retire `keyvault.key` use after migration verified; update `cleanupDeletedResource` to delete repository rows and central refs.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/keyvault ./internal/server ./internal/providers -run 'KeyVault|Vault|Unified|Migrate' -v`  
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/keyvault internal/server internal/providers
git commit -m "feat(keyvault): unify provider and data plane on canonical DB repository"
```

### Task 11: Persist keys/certificates, scope RBAC by vault and verify multi-instance behavior

**Files:**
- Modify: `internal/keyvault/api.go` (or `canonical_service.go` created if split)
- Modify: `internal/keyvault/repository.go`
- Modify: `internal/server/keyvault_handlers.go`, `internal/server/compat_middleware.go`
- Modify: `internal/rbac/rbac.go`
- Modify: `internal/server/managed_identity_handlers.go` if scope wiring needed
- Create: `internal/server/keyvault_rbac_test.go`, `internal/keyvault/persistence_test.go`

**Interfaces:**
- KeyVault service persists key/certificate metadata and encrypted material; wraps key operations through existing `transit` service/backend where configured, certificate issuance/renewal through `pki.Manager`; unsupported RSA/EC sign/verify returns explicit `Unsupported` error (no silent success).
- Add `KeyVaultScopeAllows(principal, action, vault, secretName string) bool` / RBAC constraint fields `Vault`/`Secret` enforced in `keyVaultAllowed` and data-plane handler; identities/projection identities only receive explicit `vault/read` per allowed vault/name patterns.
- Repository operations use transactions/row locks and reload across two `Server` instances; no full snapshot rewrite.

- [ ] **Step 1: Write failing tests**

Tests: key/cert survives repository reload (new service instance); second instance sees updates immediately; principal allowed on vault A gets 403 on vault B; MI with explicit secret binding can read only that secret; unsupported key operation returns 400/501 explicit error, not empty success.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/keyvault ./internal/server ./internal/rbac -run 'Persist|RBAC|Scope|KeyVault' -v`  
Expected: FAIL.

- [ ] **Step 3: Implement persistence, scoped RBAC and backends**

Use existing internal PKI/transit packages; do not add external KMS/HSM; record audit metadata for key/cert operations; keep API response shapes.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/keyvault ./internal/server ./internal/rbac -v`  
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/keyvault internal/server internal/rbac
git commit -m "feat(keyvault): persist keys/certs and enforce vault-scoped RBAC"
```

---

## Lot 3 — Secret projection runtime

### Task 12: `SecretBinding` contract, validation and runtime rendering

**Files:**
- Modify: `internal/runtime/runtime.go`
- Modify: `internal/runtime/validate.go`
- Modify: `internal/runtime/local/naming.go`
- Modify: `internal/runtime/local/unit.go`
- Create/modify tests: `internal/runtime/validate_test.go`, `internal/runtime/local/naming_test.go`, `internal/runtime/local/unit_test.go`

**Interfaces:**
- Add to `cloudruntime`:

```go
type SecretBinding struct {
    Name string `json:"name"`
    Ref string `json:"ref"`
    Version string `json:"version,omitempty"`
    Mode uint32 `json:"mode,omitempty"`
    Path string `json:"path"`
    ReloadMode string `json:"reloadMode,omitempty"` // "file-reload" | "container-restart"
}
```

- `ServiceSpec.SecretBindings []SecretBinding` for app bindings and `Sidecar.SecretBindings []SecretBinding` for sidecar file secrets; `Files[].Secret` for file secrets is rejected after migration (Task 15), while `SecretEnv` remains valid for env-only.
- `func validateSecretBindings(bindings []SecretBinding) error` rejects empty/duplicate names, absolute/`..` paths, mode outside `0600`/`0640`/`0440`, invalid reload mode, empty refs.
- `buildSecretPlan` returns only env secrets (Podman `type=env`); file bindings are rendered as a read-only volume mount `/run/minicloud/secrets` plus a `secret-sync` sidecar per pod when non-empty.

- [ ] **Step 1: Write failing tests**

Tests validate valid binding passes, traversal/absolute path/duplicate name/world-readable mode fail, unit render includes read-only `/run/minicloud/secrets` in app and `secret-sync` sidecar only when bindings exist, and no `--secret ...type=mount` for bindings.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/runtime ./internal/runtime/local -run 'SecretBinding|SecretSync' -v`  
Expected: FAIL.

- [ ] **Step 3: Implement types/validation/render contract**

Keep `SecretEnv`/Podman env plan unchanged; update `unitConfig` to pass bindings/volume paths; ensure app mount is `ro` and sidecar mount is `rw`.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/runtime ./internal/runtime/local -v`  
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/runtime
git commit -m "feat(runtime): add SecretBinding contract and read-only secret projection mount"
```

### Task 13: `secret-sync` sidecar with atomic writer and scoped KeyVault client

**Files:**
- Create: `internal/secretsync/sync.go`
- Create: `internal/secretsync/atomic.go`
- Create: `internal/secretsync/client.go`
- Create: `internal/secretsync/sync_test.go`, `atomic_test.go`
- Modify: `cmd/minicloud-sidecar/main.go`
- Create: `internal/msi` assertion reuse if needed (no new duplicate; import existing)

**Interfaces:**
- `type Binding struct { Name, Ref, Version, Path, Mode, ReloadMode string }` (shared JSON with runtime).
- `type Fetcher interface { GetSecret(ctx context.Context, ref, version string) (value []byte, resolvedVersion, etag string, err error) }`
- `func SyncOnce(ctx context.Context, root string, bindings []Binding, fetcher Fetcher) (SyncReport, error)`
- `func Run(ctx context.Context, root string, cfg Config, fetcher Fetcher, interval time.Duration) error`
- Atomic writer: `func WriteAtomic(root, relPath string, value []byte, mode os.FileMode) error` rejects symlink/path escape, creates temp in same dir, chmod/chown, fsync file, rename, fsync dir; for multi-file bundles use `releases/<digest>/...` and atomic symlink swap of `current`, keeping previous release.
- Sidecar identity: `minicloud-sidecar secret-sync --once|--watch` reads config file mounted read-only (contains refs/paths/token URL, no secret values), uses existing `internal/msi` client assertion/cert files mounted only into this sidecar, fetches via KeyVault data plane with scoped bearer token, writes `.ready` marker after successful `--once`, logs only ref/version/digest prefix.

- [ ] **Step 1: Write failing tests**

Tests: WriteAtomic writes final content only after rename (observe no partial read), preserves mode, rejects symlink escape; SyncOnce writes all bindings and `.ready`; version change replaces atomically; fetcher error keeps previous release and returns error on startup; multi-file swap keeps bundle consistent; digest unchanged skips rewrite; logs contain no secret sentinel.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/secretsync -v`  
Expected: FAIL (package missing).

- [ ] **Step 3: Implement atomic writer, fetcher, sync loop and sidecar subcommand**

Use `os.OpenFile` temp with `O_EXCL`, `fsync`, `os.Rename`, directory `fsync`; never log value; validate binding paths before any write; poll with jitter/backoff and ETag/Version compare.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/secretsync ./cmd/minicloud-sidecar -v`  
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/secretsync cmd/minicloud-sidecar
git commit -m "feat(secretsync): add atomic file projection sidecar with scoped KeyVault reads"
```

### Task 14: Runtime init/watch ordering, cleanup and projection pilot

**Files:**
- Modify: `internal/runtime/local/driver.go`
- Modify: `internal/runtime/local/unit.go`
- Modify: `internal/runtime/local/secrets.go`
- Modify: `internal/runtime/local/naming.go`
- Create/modify: `internal/runtime/local/projection_test.go`, `internal/runtime/local/driver_test.go`
- Modify: `internal/providers/containerapp.go`
- Create: `internal/providers/containerapp_projection_test.go`

**Interfaces:**
- Runtime unit for a pod with `SecretBindings`:
  - writes `secret-sync` config JSON in state dir (refs/paths/modes only, `0600`);
  - creates dedicated volume dir `stateDir/runtime/<uid>/secret-projection` mode `0700`;
  - starts `secret-sync --once` in `ExecStartPre` foreground before app and aborts unit if it fails; starts watcher sidecar `--watch` in pod; starts app only after marker;
  - mounts projection dir `ro` in app; starts sidecar with identity cert dir mounted read-only only into sidecar (not app);
  - deletes projection dir and stops sidecar on resource delete.
- `containerapp` provider translates `secrets: [{name, path, mode}]` into `SecretBindings` and keeps `secrets: [{name, env}]` on `SecretEnv`/Podman env path.

- [ ] **Step 1: Write failing tests**

Tests inspect generated systemd unit order (`ExecStartPre` once sync before app), app has `--volume ...:/run/minicloud/secrets:ro`, sidecar has rw and identity mount only, app has no identity cert mount, init failure prevents app start, cleanup removes dir; containerapp path secret emits binding and env secret emits `SecretEnv` only.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/runtime/local ./internal/providers -run 'Projection|SecretBinding|ContainerApp' -v`  
Expected: FAIL.

- [ ] **Step 3: Implement runtime ordering/cleanup and pilot provider**

Ensure existing sidecar startup pattern is only changed for projection sidecar; keep MSI/TLS sidecars behavior; config contains no secret values.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/runtime/local ./internal/providers -run 'Projection|SecretBinding|ContainerApp' -v`  
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/runtime internal/providers/containerapp.go internal/providers/containerapp_projection_test.go
git commit -m "feat(runtime): wire secret projection init/watch sidecar and pilot container-app"
```

### Task 15: Migrate file secrets from providers/platforms to projection, keep env Podman path

**Files:**
- Modify: `internal/providers/common.go`, `drive.go`, `dbstudio.go`, `messaging_artemis_runtime.go`, `notify.go`, `git.go`, `sql.go`, `storage.go`, `office.go`, `vpn.go`
- Modify: `internal/chatbackend/platform.go`, `internal/meetbackend/platform.go`, `internal/vpnbackend/platform.go`
- Modify: `internal/runtime/local/naming.go` (reject `FileMount.Secret`), `internal/runtime/validate.go`
- Modify: `internal/resources/service.go` (legacy literal secret migration scan)
- Create: `internal/providers/secret_projection_test.go`, `internal/chatbackend/projection_test.go`, `internal/meetbackend/projection_test.go`

**Interfaces:**
- File mounts that previously used `FileMount{Secret: true}` are converted to `SecretBinding` refs (TLS keys from PKI/KeyVault? bootstrap file mounts remain host-mounted non-secret-plan; secrets such as Artemis users, DB Studio keyring, `secrets path` from KeyVault become bindings).
- All `SecretEnv` paths remain unchanged (Podman `type=env`), explicitly tagged `reloadMode: container-restart` metadata where tracked.
- Runtime rejects new `FileMount{Secret: true}` for KeyVault/projected secrets; file secrets no longer go through `buildSecretPlan`/`applySecrets`.
- Remove Podman file-secret cleanup only for migrated resources; keep env secret cleanup.
- Persisted provider specs containing legacy literal secret values are scanned once: values are imported into canonical KeyVault and removed from the spec; failures return the field name without value and fail the apply. New literal `value`/`secretValue` fields in provider specs are rejected at plan/apply.

- [ ] **Step 1: Write failing tests**

Tests assert generated specs for Artemis/DB Studio/container-app path secrets contain `SecretBindings` with correct paths/modes and do not create file-mode Podman secrets; env-only secrets still populate `SecretEnv`; provider spec with literal secret value rejected; persisted legacy literal specs are imported into KeyVault then scrubbed, with failure exposing only field name; no regression for existing env/API responses.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/providers ./internal/chatbackend ./internal/meetbackend ./internal/vpnbackend ./internal/runtime/local -v`  
Expected: FAIL.

- [ ] **Step 3: Migrate providers/platforms file secrets; keep env path**

For platform-generated secrets used by files/config (e.g. keyring, users file, TLS keys), create KeyVault refs and bindings; where an app only reads env, keep `SecretEnv` and `restartRequired: true`; do not add derived images.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/providers ./internal/chatbackend ./internal/meetbackend ./internal/vpnbackend ./internal/runtime/local -v`  
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/providers internal/chatbackend internal/meetbackend internal/vpnbackend internal/runtime
git commit -m "refactor(secrets): project file secrets and retain Podman env secrets for env-only"
```

---

## Lot 4 — Rotation, MSI and service integration

### Task 16: Binding version/rotation contract and container-restart scheduling

**Files:**
- Create: `internal/server/secret_rotation.go`
- Modify: `internal/server/resource_handlers.go` / provider rotate actions
- Modify: `internal/runtime/local/driver.go`
- Create: `internal/server/secret_rotation_test.go`
- Modify: `internal/providers/common.go` (`rotate-secret`)

**Interfaces:**
- Binding with empty `Version` resolves current KeyVault version on each sync; pinned `Version` stays fixed until provider updates binding.
- `reloadMode == "file-reload"` never restarts; `reloadMode == "container-restart"` or env-only resource triggers unit restart after rotation confirmed, with grace/rollback state.
- Provider rotation action coordinates server-side rotation before updating KeyVault version/binding; no restart if only file bindings and app reloads.

- [ ] **Step 1: Write failing tests**

Tests: unpinned binding picks new version; pinned binding does not; file-reload rotation produces no restart call; container-restart/env rotation produces exactly one restart after projection confirmation; rotation failure keeps old version and no restart.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/server ./internal/runtime/local ./internal/providers -run 'Rotation|BindingVersion|Restart' -v`  
Expected: FAIL.

- [ ] **Step 3: Implement rotation policy and graceful restart scheduling**

Record last projected version; avoid restart loops; preserve previous file release until new projection confirmed.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/server ./internal/runtime/local ./internal/providers -run 'Rotation|BindingVersion|Restart' -v`  
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/server internal/runtime/local internal/providers
git commit -m "feat(secrets): implement binding version rotation and restart policy"
```

### Task 17: Platform identities, secret migration and dormant MSI sidecar cleanup

**Files:**
- Modify: `internal/chatbackend/platform.go`, `internal/meetbackend/platform.go`, `internal/vpnbackend/platform.go`
- Modify: `internal/bootstrap/shared_vpn.go`
- Modify: `internal/server/msi.go`, `internal/server/managed_identity_handlers.go`, `internal/server/identity_handlers.go`, `internal/runtime/local/driver.go`
- Create: `internal/bootstrap/platform_projection_test.go`, `internal/server/platform_identity_test.go`
- Modify `cmd/minicloud-sidecar/main.go` secret-sync identity mode

**Interfaces:**
- Each platform pod gets a dedicated system-assigned identity/resource UID registered for its `secret-sync` sidecar (or uses explicit platform resource identity path); cert/key mounted only in secret-sync sidecar; app gets no identity material.
- Identity leaf renewal is performed by existing PKI maintenance; secret-sync reads the updated cert files on the next assertion (cache invalidated by cert stamp/date) without restarting the pod; revocation via maintenance/identity disable updates next assertion failure.
- Platform static tokens used by MiniCloud-owned Go components migrate to mTLS/short-lived token where feasible; bootstrap fallback remains stored in KeyVault and file-projected/env-only as appropriate.
- Platform pods with no identity and no projection have `DisableIdentitySidecar: true`; no dormant MSI sidecar; if identity exists, sidecar token endpoint trust scoped to pod and documented.
- `identityResponse.identityHeader` matches `msipkg.SidecarIdentityHeader` (or the documented actual header), eliminating the `"none"` mismatch.

- [ ] **Step 1: Write failing tests**

Tests: platform specs have secret-sync identity config and cert mount only on sidecar; app spec lacks cert mount; no-identity pods have DisableIdentitySidecar; cleanup removes identity bundle; KeyVault refs for platform secrets used; no secret values in spec/logs; rotating cert files on disk makes the next secret-sync assertion use the new cert without restarting the pod; identity response advertises the actual MSI header value.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/bootstrap ./internal/chatbackend ./internal/meetbackend ./internal/vpnbackend ./internal/server -run 'Platform|Identity|Sidecar|Projection' -v`  
Expected: FAIL.

- [ ] **Step 3: Implement identity/binding wiring and disabled dormant sidecar**

Keep third-party container secrets bootstrap files/env as required by each image; migrate only supported files to projection; do not expose MSI socket to unrelated sidecars beyond existing pod boundary without explicit scoping.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/bootstrap ./internal/chatbackend ./internal/meetbackend ./internal/vpnbackend ./internal/server -v`  
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/bootstrap internal/chatbackend internal/meetbackend internal/vpnbackend internal/server internal/runtime cmd/minicloud-sidecar
git commit -m "feat(platform): wire scoped projection identities and clean dormant MSI sidecars"
```

### Task 18: Shared-service secret refs, managed OIDC clients and adapter rotation

**Files:**
- Modify: `internal/sharedservices/env.go`, `internal/sharedservices/http.go`, `internal/sharedservices/runtime.go`
- Modify: `internal/bootstrap/shared_notify.go`, `internal/bootstrap/bootstrap.go` (DB DSN resolution)
- Modify: `internal/providers/git.go`, `internal/providers/drive.go`, `internal/providers/dbstudio.go`
- Modify: `internal/server/blob_handlers.go` (S3/Blob credentials)
- Modify: `internal/ddns/provider.go`
- Modify: `internal/store/oauth.go`
- Create/modify tests in `internal/sharedservices`, `internal/bootstrap`, `internal/providers`, `internal/server`, `internal/ddns`

**Interfaces:**
- `RuntimeConfigFromEnv` supports `_FILE` and KeyVault refs for all bearer/JWT tokens (`MINICLOUD_*_TOKEN`, `MINICLOUD_MEET_JWT_SECRET`, admin passwords) with explicit refs; no cross-tenant name scan ambiguity.
- S3/Blob (`MINICLOUD_S3_*`), DDNS/OVH and DB DSN secrets accept `_FILE` and/or explicit KeyVault refs; never written to `bootstrap.json` or logs; rotated/reloaded according to operation docs.
- Git/Drive providers use managed OIDC client helpers (`EnsureGitClient`/new `EnsureDriveClient` pattern) when requested; legacy `passwordSecret`/`clientSecretSecret` spec remains accepted.
- DB Studio rotation updates resource `secretRefs["oidcClientSecret"]` and reconciles Studio consistently (coordinate with Task 8).
- Platform secret rotation action exists for `secret://platform/*` refs and updates runtime bindings atomically; no unauthenticated mutation.

- [ ] **Step 1: Write failing tests**

Tests: `_FILE` and KeyVault ref resolution for each token; explicit ref preferred over scan; Git/Drive managed OIDC client created/rotated; DB Studio rotation persists new ref and hash; platform secret rotation redeploys/projects new version once; S3/DDNS/DB DSN `_FILE` and KeyVault ref resolve without secret in bootstrap JSON or error/log output.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/sharedservices ./internal/bootstrap ./internal/providers ./internal/server -run 'SecretRef|OIDC|Rotation|Platform' -v`  
Expected: FAIL.

- [ ] **Step 3: Implement ref resolution, managed clients and rotation actions**

Never echo secret values in errors; audit metadata only; keep existing config names/API.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/sharedservices ./internal/bootstrap ./internal/providers ./internal/server -v`  
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/sharedservices internal/bootstrap internal/providers internal/store internal/server
git commit -m "feat(services): unify secret refs, managed OIDC clients and rotation"
```

### Task 19: Short-lived credential paths for SQL, cache and messaging

**Files:**
- Modify: `internal/providers/common.go`, `sql.go`, `storage.go`, `messaging.go`
- Modify: `internal/providers/credentials_admin.go`, `internal/credentials/broker.go`
- Modify docs `docs/operations/database-credentials.md`, `docs/reference/resource-conformance-matrix.md`
- Create/modify tests: `internal/providers/credentials_broker_test.go`, `internal/credentials/broker_test.go`

**Interfaces:**
- Where supported, generated admin passwords remain bootstrap/projected; application credentials use existing `credentials` broker leases (max 24h) or MSI token gateways for SQL/cache/messaging instead of new long-lived app passwords.
- Provider specs keep backward-compatible password secret refs; new optional policy `credentialMode: "lease" | "static"` defaults to existing behavior for compatibility, lease supported where provider can reconcile.
- Rotation/revocation deletes old secret material and refreshes projected bindings.

- [ ] **Step 1: Write failing tests**

Tests: lease mode returns short-TTL credential through broker, revoke deletes/forbids rotation; static mode remains unchanged; cache/messaging gateway token path tested with MSI JWT; no secret in logs/audit.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/providers ./internal/credentials ./internal/server -run 'Lease|TokenGateway|CredentialMode' -v`  
Expected: FAIL.

- [ ] **Step 3: Implement lease/gateway integration and docs**

Do not break existing resources; mark deprecated password fields only in docs; rotate through existing provider actions.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/providers ./internal/credentials ./internal/server -v`  
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/providers internal/credentials docs
git commit -m "feat(credentials): prefer short-lived leases and gateways for new workloads"
```

---

## Lot 5 — Documentation and validation

### Task 20: Compatibility docs, semgrep qualification and full validation for Lots 1–5

**Files:**
- Modify: `docs/operations/shared-services.md`, `docs/operations/database-credentials.md`, `docs/administration.md`, `docs/architecture-msi.md`, `docs/architecture.md`, `docs/compatibility/cloud-sdk-matrix.md`, `docs/compatibility/msal-cloud-identity.md`
- Create: `docs/operations/secret-projection.md`
- Modify/annotate semgrep findings: `internal/cloudcompat/blob.go`, `internal/ddns/ddns.go`, `internal/ingress/ingress.go`, `internal/server/identity_provider_handlers.go`, `internal/server/meet_oidc.go`, `internal/server/oidc_handlers.go`
- Create/modify tests: `internal/server/redirect_validation_test.go`, `internal/server/cookie_secure_test.go`
- Generate graph: `graphify update .`

**Interfaces:**
- Docs cover canonical KeyVault, migration, secret projection, identity bootstrap, restart policies, env-only exceptions (to be finalized in Lot 6), backup/rotation, and compatibility matrix reflects federated workload identity + identity header.
- Semgrep findings are resolved or explicitly annotated with narrow inline suppressions + tests: MD5 used only for non-cryptographic S3 ETag compatibility, SHA1 only if DDNS protocol requires it, redirects restricted to validated relative/allowlisted URLs, session cookies set `Secure` when public URL is HTTPS.
- Redirect validation helper `func safeRedirectTarget(r *http.Request, target string) (string, bool)` used by authorize/callback/meet handlers; tests reject absolute external targets and accept internal relative/configured URLs.

- [ ] **Step 1: Write failing tests for redirects/cookies and doc checks**

Add tests that external redirect targets are rejected, internal callbacks still work, HTTPS requests receive `Secure` cookies, and docs compatibility matrix no longer says federated credentials are unimplemented.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/server -run 'Redirect|Cookie|Compatibility' -v`  
Expected: FAIL (tests missing/behavior not fixed).

- [ ] **Step 3: Implement redirect/cookie fixes and document annotations for non-crypto MD5/SHA1**

Do not remove legitimate checks; add inline comments with rationale and test coverage. Complete operations docs with rotation/migration/rollback/projection commands and compatibility updates.

- [ ] **Step 4: Run full CI and graphify**

Run: `./scripts/ci_local.sh && graphify update .`  
Expected: exit 0, Go tests/vet, portal tests/check/build, secret scan pass; graph updated with no untracked secrets.

- [ ] **Step 5: Commit**

```bash
git add docs internal/server internal/cloudcompat internal/ddns internal/ingress graphify-out
git commit -m "docs(security): document KeyVault/projection and qualify security findings"
```

---

## Lot 6 — Final phase: reduce env-var secret usage

> This lot is intentionally last, after all other points. Env-only containers keep Podman `type=env` secrets and container restart; no derived image/wrapper is built.

### Task 21: Inventory env secrets and add allowlist/CI guard

**Files:**
- Create: `internal/providers/secretenv_policy.go`
- Modify: `internal/providers/common.go` (call policy before building spec)
- Modify: `internal/chatbackend/platform.go`, `internal/meetbackend/platform.go`, `internal/vpnbackend/platform.go` (explicit env-only allowlist entries)
- Create: `internal/providers/secretenv_policy_test.go`
- Create: `docs/operations/secret-env-exceptions.md`
- Create/modify portal/CI test script if needed

**Interfaces:**
- `type SecretEnvException struct { Provider, Type, Env, Reason string; RestartRequired bool }`
- `func secretEnvAllowlist() map[string]SecretEnvException` keyed by `provider/type/ENV`; `func ValidateSecretEnvPolicy(provider, typ string, env map[string]string) error` rejects any env secret not allowlisted with `secrets env-only non allowlisté: <ENV>`, without logging values.
- `simpleProvider.Apply` calls `ValidateSecretEnvPolicy` once; platform managers call an equivalent `ValidatePlatformSecretEnv(component string, env map[string]string)` allowlist.
- Inventory includes each provider/platform component, env name, reason "strictement env-only", `restartRequired: true`, and file projection candidate status.

- [ ] **Step 1: Write failing tests**

Test unknown env secret rejected; allowlisted env-only accepted; platform env allowlist enforced; error text contains env name only, never value.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/providers ./internal/chatbackend ./internal/meetbackend ./internal/vpnbackend -run 'SecretEnvPolicy|Allowlist' -v`  
Expected: FAIL.

- [ ] **Step 3: Implement policy, allowlist entries and inventory doc**

Populate allowlist only from actual audited `SecretEnv`/`Env` usages; do not invent exceptions; keep existing deployments working.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/providers ./internal/chatbackend ./internal/meetbackend ./internal/vpnbackend -v`  
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/providers internal/chatbackend internal/meetbackend internal/vpnbackend docs/operations/secret-env-exceptions.md
git commit -m "chore(secrets): inventory env-only secrets and enforce allowlist"
```

### Task 22: Move every file-capable component off env secrets

**Files:**
- Inspect every entry in `docs/operations/secret-env-exceptions.md`
- Modify providers/platforms/services whose tested code can read files or has bounded-cache/native reload:
  - `internal/providers/common.go`, `containerapp.go`, `office.go`, `dbstudio.go`, `messaging.go`, `sql.go`, `storage.go`
  - `internal/chatbackend/platform.go`, `internal/meetbackend/platform.go`, `internal/vpnbackend/platform.go`
  - `internal/sharedservices/*` adapters/config loaders
- Modify/add tests for each migrated component: `Test...UsesSecretFileProjection`, `Test...RotationWithoutRestart`
- Update `docs/operations/secret-env-exceptions.md` (remove migrated rows)

**Interfaces:**
- Each migrated component gets a `SecretBinding` file path and provider config points to `/run/minicloud/secrets/<name>`; no `SecretEnv` entry for that secret.
- For components that are still env-only after code/test verification, leave Podman secret env + restart and keep allowlist exception; do not add derived images.

- [ ] **Step 1: Write failing/migration tests per component**

For each candidate, write a test asserting generated spec uses `SecretBindings` and not `SecretEnv`, and a rotation test with `reloadMode: file-reload` showing no restart when app rereads/bounded cache. Use synthetic secret values; inspect code to verify cache/reload behavior.

- [ ] **Step 2: Run tests to verify they fail**

Run focused `go test ./internal/providers/... ./internal/chatbackend ./internal/meetbackend ./internal/vpnbackend -run 'SecretFileProjection|RotationWithoutRestart' -v`  
Expected: FAIL for candidates not yet migrated.

- [ ] **Step 3: Implement file projection configuration and remove env entries for candidates**

Update component configs to read files (path mapping), keep restart-needed exceptions untouched, remove stale allowlist entries only when migration test passes.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/providers/... ./internal/chatbackend ./internal/meetbackend ./internal/vpnbackend ./internal/runtime/local -v`  
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/providers internal/chatbackend internal/meetbackend internal/vpnbackend internal/sharedservices docs/operations/secret-env-exceptions.md
git commit -m "refactor(secrets): migrate file-capable components from env to secret files"
```

### Task 23: Final audit, documentation and full verification of env-only exceptions

**Files:**
- Modify: `docs/operations/secret-env-exceptions.md`
- Modify: `docs/operations/secret-projection.md`
- Modify: `portal/src/lib/uiSystem.test.mjs` if any UI secret copy/labels affected
- Create/modify: `scripts/check-env-secret-allowlist.sh` or Go test `internal/providers/secretenv_policy_test.go`
- Update E2E: `/home/app/github/homelab/scripts/e2e-platform.py` (separate homelab repo commit)

**Interfaces:**
- Final inventory lists every remaining env secret exception with `restartRequired: true`, owner/component, reason, and verification evidence.
- CI check fails if a new `SecretEnv`/secret env key appears outside allowlist.
- E2E verifies: file projection rotation without restart on a file-capable component, env-only rotation requires documented restart, no Podman file secrets remain, no secrets in logs/audit, legacy/new URLs work.

- [ ] **Step 1: Write final failing test/check**

Add a source/policy test or shell check that scans provider/platform generated env names against allowlist and fails on unlisted additions; assert docs exception list matches allowlist keys.

- [ ] **Step 2: Run check to verify it fails if allowlist/docs mismatch**

Run: `go test ./internal/providers -run TestSecretEnvPolicyDocsMatch -v`  
Expected: FAIL until docs/list synchronized.

- [ ] **Step 3: Synchronize docs/CI and verify full suite**

Run: `./scripts/ci_local.sh`  
Expected: exit 0; then `cd portal && npm test && npm run check && npm run build`; `graphify update .`.

- [ ] **Step 4: Update E2E homelab tests and run live validation after release**

Run: `python3 /home/app/github/homelab/scripts/e2e-platform.py` (after release/deploy)  
Expected: all checks pass, test accounts/artifacts cleaned.

- [ ] **Step 5: Commit product and homelab changes**

```bash
git add docs internal portal graphify-out
git commit -m "chore(secrets): finalize env-only allowlist and verification"
# homelab repo: git add scripts/e2e-platform.py && git commit -m "test(e2e): verify secret projection and env restart policy"
```
