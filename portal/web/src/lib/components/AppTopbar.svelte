<script lang="ts">
  import { page } from "$app/state";
  import { theme, toggleTheme } from "#lib/stores/theme.svelte";
  import Icon from "./Icon.svelte";

  let { onmenu, onsearch }: { onmenu: () => void; onsearch: () => void } = $props();

  const title = $derived.by(() => {
    const path = page.url.pathname;
    if (path === "/") return "Vue d'ensemble";
    if (path === "/services" || path === "/services/") return "Services";
    if (path.startsWith("/services/")) return "Fiche service";
    if (path.startsWith("/architecture")) return "Architecture";
    if (path.startsWith("/account")) return "Mon compte";
    if (path === "/identity") return "Identité & groupes";
    if (path === "/api/docs") return "Documentation API";
    return "Erreur";
  });
</script>

<header class="topbar">
  <div class="flex items-center gap-2 min-w-0">
    <button type="button" class="icon-btn mobile-menu" aria-label="Ouvrir la navigation" onclick={onmenu}>
      <Icon name="menu" />
    </button>
    <div class="topbar-context" aria-label="Fil d'Ariane">
      <span class="crumb">ARP Cloud</span>
      <Icon name="chevron-right" />
      <strong>{title}</strong>
    </div>
  </div>
  <div class="topbar-actions">
    <button type="button" class="search-trigger" onclick={onsearch} aria-label="Rechercher un service (Ctrl+K)">
      <Icon name="search" />
      <span>Rechercher…</span>
      <kbd>Ctrl K</kbd>
    </button>
    <button
      type="button"
      class="icon-btn"
      onclick={toggleTheme}
      aria-label={theme.mode === "dark" ? "Activer le thème clair" : "Activer le thème sombre"}
      title={theme.mode === "dark" ? "Thème clair" : "Thème sombre"}
    >
      <Icon name={theme.mode === "dark" ? "sun" : "moon"} />
    </button>
  </div>
</header>
