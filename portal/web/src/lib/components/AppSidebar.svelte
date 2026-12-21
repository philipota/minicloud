<script lang="ts">
  import { page } from "$app/state";
  import { logout, errorMessage, type MeResponse } from "#lib/api";
  import { clearSession } from "#lib/stores/session.svelte";
  import { pushToast } from "#lib/stores/toasts.svelte";
  import Icon from "./Icon.svelte";

  let { me, onclose }: { me: MeResponse; onclose?: () => void } = $props();
  let loggingOut = $state(false);

  function isActive(path: string, exact = false): boolean {
    const current = page.url.pathname;
    return exact ? current === path : current === path || current.startsWith(`${path}/`);
  }

  async function handleLogout() {
    if (loggingOut) return;
    loggingOut = true;
    try {
      await logout(me.csrf_token);
      clearSession();
      window.location.assign("/");
    } catch (err) {
      pushToast(errorMessage(err, "Déconnexion impossible."), "error");
      loggingOut = false;
    }
  }

  const initials = $derived((me.user.name || me.user.username || "?").slice(0, 2).toUpperCase());
</script>

<div class="sidebar-brand">
  <span class="brand-mark" aria-hidden="true"></span>
  <span>
    ARP Cloud
    <small>mini-cloud console</small>
  </span>
</div>

<nav class="sidebar-nav" aria-label="Navigation principale">
  <div class="nav-group">
    <span class="nav-group-label">Pilotage</span>
    <a class="nav-link" href="/" aria-current={isActive("/", true) ? "page" : undefined} onclick={onclose}>
      <Icon name="overview" /> Vue d'ensemble
    </a>
    <a class="nav-link" href="/services" aria-current={isActive("/services") ? "page" : undefined} onclick={onclose}>
      <Icon name="services" /> Services
    </a>
    <a class="nav-link" href="/architecture" aria-current={isActive("/architecture") ? "page" : undefined} onclick={onclose}>
      <Icon name="architecture" /> Architecture
    </a>
    <a class="nav-link" href="/api/docs" aria-current={isActive("/api/docs", true) ? "page" : undefined} onclick={onclose}>
      <Icon name="code" /> API &amp; Swagger
    </a>
  </div>
  <div class="nav-group">
    <span class="nav-group-label">Compte & sécurité</span>
    <a class="nav-link" href="/identity" aria-current={isActive("/identity", true) ? "page" : undefined} onclick={onclose}>
      <Icon name="users" /> Identité &amp; groupes
    </a>
    <a class="nav-link" href="/account" aria-current={isActive("/account") ? "page" : undefined} onclick={onclose}>
      <Icon name="account" /> Mon compte
    </a>
    {#if me.passkeys_url}
      <a class="nav-link" href={me.passkeys_url} target="_blank" rel="noopener noreferrer" onclick={onclose}>
        <Icon name="shield" /> Passkeys &amp; MFA
        <Icon name="external" size={13} />
      </a>
    {/if}
  </div>
</nav>

<div class="sidebar-footer">
  <div class="sidebar-user">
    <span class="avatar" aria-hidden="true">{initials}</span>
    <div class="min-w-0">
      <div class="sidebar-user-name">{me.user.name || me.user.username}</div>
      <div class="sidebar-user-meta">{me.user.is_admin ? "Administrateur" : "Lecture seule"}</div>
    </div>
  </div>
  <button type="button" class="btn btn-ghost btn-sm justify-start" onclick={handleLogout} disabled={loggingOut}>
    <Icon name="logout" /> {loggingOut ? "Déconnexion…" : "Déconnexion"}
  </button>
</div>
