<script lang="ts">
  let { title, query = "", tenantName = "", subscriptionName = "", me, onsearch, onlogout, onmenu }: {
    title: string;
    query?: string;
    tenantName?: string;
    subscriptionName?: string;
    me?: any;
    onsearch: (query: string) => void;
    onlogout: () => void;
    onmenu?: () => void;
  } = $props();
  let value = $state("");
  let menuOpen = $state(false);
  $effect(() => { value = query; });
  function submit(e: Event) {
    e.preventDefault();
    onsearch(value);
  }
</script>

<header class="topbar">
  <div class="topbar-title">
    {#if onmenu}<button class="btn btn-sm mobile-menu" aria-label="Ouvrir la navigation" onclick={onmenu}>Menu</button>{/if}
    <h1>{title}</h1>
  </div>
  <form class="global-search" onsubmit={submit} role="search">
    <label class="sr-only" for="global-search">Rechercher une ressource par nom ou UUID</label>
    <input id="global-search" class="input" placeholder="Rechercher une ressource…" bind:value={value} autocomplete="off" />
    <button class="btn" type="submit">Rechercher</button>
  </form>
  <div class="account-menu">
    <button class="btn btn-sm" aria-expanded={menuOpen} onclick={() => (menuOpen = !menuOpen)}>{me?.name || me?.email || me?.uid || "Compte"}</button>
    {#if menuOpen}
      <div class="menu-panel" role="menu">
        <div class="small muted">Tenant · {tenantName || "—"}</div>
        <div class="small muted">Souscription · {subscriptionName || "—"}</div>
        <button class="btn btn-sm" role="menuitem" onclick={() => { menuOpen = false; onlogout(); }}>Déconnexion</button>
      </div>
    {/if}
  </div>
</header>
