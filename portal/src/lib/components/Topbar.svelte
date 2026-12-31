<script lang="ts">
  import FilterSelect from "./FilterSelect.svelte";
  import { normalizeThemePreference, type ThemePreference } from "../theme";
  let { title, query = "", tenantName = "", subscriptions = [], subscriptionUid = "", me, navOpen = false, themePreference = "dark", onsearch, onsubscription, onaccount, onlogout, onmenu, onThemeChange }: {
    title: string;
    query?: string;
    tenantName?: string;
    subscriptions?: any[];
    subscriptionUid?: string;
    me?: any;
    navOpen?: boolean;
    themePreference?: ThemePreference;
    onsearch: (query: string) => void;
    onsubscription?: (uid: string) => void;
    onaccount?: () => void;
    onlogout: () => void;
    onmenu?: () => void;
    onThemeChange?: (pref: ThemePreference) => void;
  } = $props();
  function changeTheme(event: Event) {
    const value = (event.currentTarget as HTMLSelectElement)?.value;
    onThemeChange?.(normalizeThemePreference(value));
  }
  let value = $state("");
  let menuOpen = $state(false);
  const subscriptionOptions = $derived((subscriptions || []).map((sub: any) => ({
    value: sub.uid,
    label: sub.name || sub.uid,
    keywords: sub.uid,
  })));
  $effect(() => { value = query; });
  function submit(e: Event) {
    e.preventDefault();
    onsearch(value);
  }
  function keydown(e: KeyboardEvent) {
    if (e.key === "Escape" && menuOpen) { menuOpen = false; e.preventDefault(); }
  }
</script>

<svelte:window onkeydown={keydown} />
<header class="topbar">
  <div class="topbar-title">
    {#if onmenu}<button class="btn btn-sm mobile-menu" aria-label="Ouvrir la navigation" aria-controls="primary-navigation" aria-expanded={navOpen} onclick={onmenu}>Menu</button>{/if}
    <nav class="crumbs" aria-label="Fil d'Ariane"><span class="crumb-current">{title}</span></nav>
  </div>
  <div class="row">
    <span class="small muted">{tenantName || "—"}</span>
    {#if subscriptions?.length}
      <FilterSelect
        class="scope-select"
        ariaLabel="Souscription active"
        placeholder="Souscription"
        value={subscriptionUid}
        options={subscriptionOptions}
        onchange={(next) => onsubscription?.(String(next))}
      />
    {/if}
  </div>
  <form class="global-search" onsubmit={submit} role="search">
    <label class="sr-only" for="global-search">Rechercher une ressource par nom ou UUID</label>
    <input id="global-search" class="input" placeholder="Rechercher une ressource…" bind:value={value} autocomplete="off" />
    <button class="btn" type="submit">Rechercher</button>
  </form>
  <div class="account-menu">
    <select class="theme-select" aria-label="Thème" value={themePreference} onchange={changeTheme}>
      <option value="dark">Sombre</option>
      <option value="light">Clair</option>
      <option value="auto">Auto</option>
    </select>
    <button class="btn btn-sm" aria-haspopup="menu" aria-expanded={menuOpen} onclick={() => (menuOpen = !menuOpen)}>{me?.name || me?.email || me?.uid || "Compte"}</button>
    {#if menuOpen}
      <div class="menu-panel" role="menu">
        <div class="small muted">Tenant · {tenantName || "—"}</div>
        <div class="small muted">Souscription · {subscriptions?.find((s: any) => s.uid === subscriptionUid)?.name || "—"}</div>
        <a class="btn btn-sm" role="menuitem" href="/api/docs" target="_blank" rel="noopener noreferrer" onclick={() => (menuOpen = false)}>Documentation API</a>
        {#if onaccount}<button class="btn btn-sm" role="menuitem" onclick={() => { menuOpen = false; onaccount(); }}>Mon compte & sécurité</button>{/if}
        <button class="btn btn-sm" role="menuitem" onclick={() => { menuOpen = false; onlogout(); }}>Déconnexion</button>
      </div>
    {/if}
  </div>
</header>
