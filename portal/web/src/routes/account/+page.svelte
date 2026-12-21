<script lang="ts">
  import { errorMessage, logout } from "#lib/api";
  import { clearSession, session } from "#lib/stores/session.svelte";
  import { setTheme, theme } from "#lib/stores/theme.svelte";
  import { pushToast } from "#lib/stores/toasts.svelte";
  import ConfirmDialog from "#lib/components/ConfirmDialog.svelte";
  import Icon from "#lib/components/Icon.svelte";
  import StatusBadge from "#lib/components/StatusBadge.svelte";

  let logoutOpen = $state(false);
  let loggingOut = $state(false);
  let logoutError = $state("");

  const me = $derived(session.me);
  const initials = $derived((me?.user.name || me?.user.username || "?").slice(0, 2).toUpperCase());

  async function confirmLogout() {
    if (!me || loggingOut) return;
    loggingOut = true;
    logoutError = "";
    try {
      await logout(me.csrf_token);
      clearSession();
      window.location.assign("/");
    } catch (err) {
      logoutError = errorMessage(err, "Déconnexion impossible.");
      pushToast(logoutError, "error");
      loggingOut = false;
    }
  }
</script>

<div class="page-head">
  <div>
    <p class="eyebrow">Compte &amp; sécurité</p>
    <h1>Mon compte</h1>
    <p class="muted">Votre identité, vos accès et les préférences de cette console.</p>
  </div>
</div>

{#if me}
  <div class="detail-grid">
    <section class="panel">
      <div class="panel-header"><h2>Identité</h2><StatusBadge tone={me.user.is_admin ? "info" : "muted"} label={me.user.is_admin ? "Administrateur" : "Lecture seule"} icon={me.user.is_admin ? "shield" : "account"} /></div>
      <div class="panel-pad">
        <div class="flex items-center gap-3">
          <span class="avatar avatar-lg" aria-hidden="true">{initials}</span>
          <div class="min-w-0">
            <h2 class="m-0 text-lg tracking-tight">{me.user.name || me.user.username}</h2>
            <p class="muted m-0 text-sm">{me.user.username}</p>
            {#if me.user.email}<p class="meta mono m-0">{me.user.email}</p>{/if}
          </div>
        </div>
        <dl class="kv mt-4">
          <dt>Groupe</dt>
          <dd>{me.user.is_admin ? "admins" : "utilisateur"}</dd>
          <dt>Groupes OIDC</dt>
          <dd>
            {#if me.user.groups?.length}
              <div class="flex flex-wrap gap-1.5">
                {#each me.user.groups as group}<span class="tag">{group}</span>{/each}
              </div>
            {:else}
              <span class="muted">Aucun groupe retourné</span>
            {/if}
          </dd>
          <dt>Authentification</dt>
          <dd>Authelia · OIDC PKCE + MFA</dd>
        </dl>
      </div>
    </section>

    <section class="panel">
      <div class="panel-header"><h2>Accès &amp; sécurité</h2><Icon name="shield" /></div>
      <div class="panel-pad">
        <div class="space-y-3 text-sm">
          <div class="flex items-start gap-2">
            <Icon name="check" size={16} />
            <span>Consultation de la vue d'ensemble, des services et de l'architecture.</span>
          </div>
          {#if me.user.is_admin}
            <div class="flex items-start gap-2">
              <Icon name="terminal" size={16} />
              <span>Accès administrateur : logs récents, démarrage/arrêt/redémarrage/rechargement et actions forcées sur les unités protégées.</span>
            </div>
          {:else}
            <div class="flex items-start gap-2">
              <Icon name="lock" size={16} />
              <span>Lecture seule : les logs et opérations d'administration ne sont pas disponibles.</span>
            </div>
          {/if}
        </div>
        <div class="mt-4 flex flex-wrap gap-2">
          {#if me.passkeys_url}
            <a class="btn btn-primary btn-sm" href={me.passkeys_url} target="_blank" rel="noopener noreferrer">
              <Icon name="shield" /> Passkeys &amp; MFA <Icon name="external" size={13} />
            </a>
          {/if}
          <a class="btn btn-secondary btn-sm" href="/api/docs">
            <Icon name="code" /> Swagger API
          </a>
          <a class="btn btn-secondary btn-sm" href="/api/v1/openapi.yaml" target="_blank" rel="noopener noreferrer">
            OpenAPI YAML <Icon name="external" size={13} />
          </a>
          <button type="button" class="btn btn-danger btn-sm" onclick={() => (logoutOpen = true)}>
            <Icon name="logout" /> Déconnexion
          </button>
        </div>
        <p class="meta mt-3">La gestion des passkeys, TOTP et facteurs de secours s'effectue dans l'espace Authelia. Les opérations d'administration sont tracées dans l'audit du portail.</p>
      </div>
    </section>

    <section class="panel">
      <div class="panel-header"><h2>Apparence</h2><span class="meta">Local à ce navigateur</span></div>
      <div class="panel-pad">
        <p class="muted m-0 mb-3 text-sm">Choisissez le thème de la console. La préférence est enregistrée dans ce navigateur uniquement.</p>
        <div class="segmented" role="group" aria-label="Thème">
          <button type="button" aria-pressed={theme.mode === "dark" ? "true" : "false"} onclick={() => setTheme("dark")}>
            <Icon name="moon" /> Sombre
          </button>
          <button type="button" aria-pressed={theme.mode === "light" ? "true" : "false"} onclick={() => setTheme("light")}>
            <Icon name="sun" /> Clair
          </button>
        </div>
      </div>
    </section>

    <section class="panel">
      <div class="panel-header"><h2>API &amp; documentation</h2><span class="meta mono">/api/v1</span></div>
      <div class="panel-pad">
        <dl class="kv">
          <dt>Identité &amp; groupes</dt>
          <dd><a href="/identity">/identity</a> · Authelia + LLDAP</dd>
          <dt>Swagger UI</dt>
          <dd><a href="/api/docs">/api/docs</a> · généré par Huma</dd>
          <dt>OpenAPI</dt>
          <dd>
            <a href="/api/v1/openapi.json" target="_blank" rel="noopener noreferrer">JSON</a>
            <span aria-hidden="true"> · </span>
            <a href="/api/v1/openapi.yaml" target="_blank" rel="noopener noreferrer">YAML</a>
          </dd>
          <dt>GraphQL</dt>
          <dd><code class="mono text-xs">POST /api/v1/graphql</code> · actions REST + GraphQL</dd>
          <dt>Session</dt>
          <dd>Cookie HttpOnly · CSRF actif sur les mutations</dd>
          <dt>Portail</dt>
          <dd class="mono text-xs">SvelteKit + Go · ARP Cloud</dd>
        </dl>
      </div>
    </section>
  </div>
{:else}
  <div class="alert alert-warn"><Icon name="alert-triangle" /><span>Session indisponible.</span></div>
{/if}

<ConfirmDialog
  open={logoutOpen}
  title="Se déconnecter ?"
  message="Vous serez déconnecté de cette console. La session SSO Authelia peut rester active selon votre configuration."
  confirmLabel="Se déconnecter"
  tone="danger"
  busy={loggingOut}
  error={logoutError}
  onconfirm={() => void confirmLogout()}
  oncancel={() => { if (!loggingOut) { logoutOpen = false; logoutError = ""; } }}
/>
