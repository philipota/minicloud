<script lang="ts">
  import "../app.css";
  import { onMount } from "svelte";
  import { page } from "$app/state";
  import { loadSession, session } from "#lib/stores/session.svelte";
  import { initTheme } from "#lib/stores/theme.svelte";
  import AppSidebar from "#lib/components/AppSidebar.svelte";
  import AppTopbar from "#lib/components/AppTopbar.svelte";
  import CommandPalette from "#lib/components/CommandPalette.svelte";
  import ToastHost from "#lib/components/ToastHost.svelte";
  import ErrorPanel from "#lib/components/ErrorPanel.svelte";

  let { children } = $props();
  let mobileOpen = $state(false);
  let paletteOpen = $state(false);

  const pageTitle = $derived.by(() => {
    const path = page.url.pathname;
    if (path === "/") return "Vue d'ensemble";
    if (path === "/services" || path === "/services/") return "Services";
    if (path.startsWith("/services/")) return "Fiche service";
    if (path.startsWith("/architecture")) return "Architecture";
    if (path.startsWith("/account")) return "Mon compte";
    if (path === "/identity") return "Identité & groupes";
    if (path === "/api/docs") return "Documentation API";
    return "Portail";
  });

  onMount(() => {
    initTheme();
    void loadSession();
  });

  $effect(() => {
    // Close the mobile drawer whenever navigation changes the route.
    page.url.pathname;
    mobileOpen = false;
  });

  function handleKeydown(event: KeyboardEvent) {
    if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "k") {
      event.preventDefault();
      paletteOpen = !paletteOpen;
    } else if (event.key === "Escape" && mobileOpen) {
      mobileOpen = false;
    }
  }
</script>

<svelte:window onkeydown={handleKeydown} />
<svelte:head>
  <title>{pageTitle} · ARP Cloud</title>
</svelte:head>

{#if session.loading && !session.me}
  <div class="app-loading" role="status" aria-live="polite">
    <div class="panel panel-pad w-80 max-w-[90vw]">
      <div class="flex items-center gap-3">
        <span class="brand-mark" aria-hidden="true"></span>
        <div>
          <strong>ARP Cloud</strong>
          <p class="meta m-0">Chargement de la session…</p>
        </div>
      </div>
      <div class="mt-5 space-y-2">
        <div class="skeleton h-3 w-3/4"></div>
        <div class="skeleton h-3 w-1/2"></div>
      </div>
    </div>
  </div>
{:else if session.error && !session.me}
  <div class="app-loading">
    <div class="w-[min(34rem,92vw)]">
      <ErrorPanel title="Portail indisponible" message={session.error} onretry={() => void loadSession()} />
    </div>
  </div>
{:else if session.me}
  <div class={`app-shell ${mobileOpen ? "sidebar-open" : ""}`}>
    <a class="skip-link" href="#main">Aller au contenu</a>
    <aside class="app-sidebar" aria-label="Barre latérale du portail">
      <AppSidebar me={session.me} onclose={() => (mobileOpen = false)} />
    </aside>
    {#if mobileOpen}
      <button type="button" class="scrim" aria-label="Fermer la navigation" onclick={() => (mobileOpen = false)}></button>
    {/if}
    <div class="app-body">
      <AppTopbar onmenu={() => (mobileOpen = true)} onsearch={() => (paletteOpen = true)} />
      <main id="main" class="app-main">
        {@render children()}
      </main>
      <footer class="app-footer">
        <span>ARP Cloud · portail mini-cloud · SvelteKit + Go</span>
        <span>
          <a href="/api/docs">Swagger API</a>
          <span aria-hidden="true"> · </span>
          <a href="/api/v1/openapi.yaml" target="_blank" rel="noopener noreferrer">OpenAPI</a>
          <span aria-hidden="true"> · </span>
          <a href="/account">Mon compte</a>
        </span>
      </footer>
    </div>
    <CommandPalette open={paletteOpen} onclose={() => (paletteOpen = false)} />
    <ToastHost />
  </div>
{/if}
