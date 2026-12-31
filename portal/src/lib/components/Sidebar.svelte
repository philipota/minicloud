<script lang="ts">
  import { tick } from "svelte";
  let { active = "overview", route = "", open = false, onnavigate, onclose }: {
    active: string;
    route?: string;
    open?: boolean;
    onnavigate: (path: string) => void;
    onclose?: () => void;
  } = $props();
  let panel: HTMLElement | undefined = $state();
  let previousFocus: HTMLElement | null = null;

  $effect(() => {
    if (!open) return;
    previousFocus = typeof document !== "undefined" ? document.activeElement as HTMLElement | null : null;
    void tick().then(() => {
      const focusable = panel?.querySelector<HTMLElement>("button, a[href]");
      (focusable || panel)?.focus();
    });
    return () => { previousFocus?.focus?.(); };
  });

  function keydown(e: KeyboardEvent) {
    if (!open || !panel || e.defaultPrevented) return;
    if (typeof document !== "undefined" && document.querySelector("[role='alertdialog']")) return;
    if (e.key === "Escape") { e.preventDefault(); onclose?.(); return; }
    if (e.key !== "Tab") return;
    const nodes = Array.from(panel.querySelectorAll<HTMLElement>("button, a[href], [tabindex]:not([tabindex='-1'])"))
      .filter((el) => !el.hasAttribute("disabled"));
    if (!nodes.length) { e.preventDefault(); panel.focus(); return; }
    const first = nodes[0];
    const last = nodes[nodes.length - 1];
    if (e.shiftKey && document.activeElement === first) { e.preventDefault(); last.focus(); }
    else if (!e.shiftKey && document.activeElement === last) { e.preventDefault(); first.focus(); }
  }

  const sections = [
    { key: "overview", label: "Accueil", path: "/", routes: ["overview"] },
    { key: "resources", label: "Ressources", path: "/resources", routes: ["resources", "resourceCreate", "resource", "architecture"] },
    { key: "organization", label: "Organisation", path: "/organization/projects", routes: ["projects", "project", "subscriptions"] },
    { key: "identity", label: "Identité & accès", path: "/identity/users", routes: ["identityUsers", "identityGroups", "identityApplications", "identityApplication", "identityRoles", "identityManagedIdentities"] },
    { key: "platform", label: "Plateforme", path: "/platform/services", routes: ["platformServices", "vpn", "vault", "platformMessagingDNS", "platformSettings", "platformActivity"] },
  ];
  const children: Record<string, { label: string; path: string; routes: string[] }[]> = {
    resources: [
      { label: "Explorateur", path: "/resources", routes: ["resources", "resourceCreate", "resource"] },
      { label: "Architecture", path: "/resources/architecture", routes: ["architecture"] },
    ],
    organization: [
      { label: "Souscriptions", path: "/organization/subscriptions", routes: ["subscriptions"] },
      { label: "Projets", path: "/organization/projects", routes: ["projects", "project"] },
    ],
    identity: [
      { label: "Utilisateurs", path: "/identity/users", routes: ["identityUsers"] },
      { label: "Groupes", path: "/identity/groups", routes: ["identityGroups"] },
      { label: "Applications", path: "/identity/applications", routes: ["identityApplications", "identityApplication"] },
      { label: "Rôles & attributions", path: "/identity/roles", routes: ["identityRoles"] },
      { label: "Identités managées", path: "/identity/managed-identities", routes: ["identityManagedIdentities"] },
    ],
    platform: [
      { label: "Services MiniCloud", path: "/platform/services", routes: ["platformServices"] },
      { label: "VPN", path: "/vpn", routes: ["vpn"] },
      { label: "Coffres & clés", path: "/vault", routes: ["vault"] },
      { label: "Messagerie & DNS", path: "/platform/messaging-dns", routes: ["platformMessagingDNS"] },
      { label: "Activité", path: "/platform/activity", routes: ["platformActivity"] },
      { label: "Réglages", path: "/platform/settings", routes: ["platformSettings"] },
    ],
  };
  const activeSection = $derived.by(() => {
    if (route) {
      const found = sections.find((section) => section.routes.includes(route));
      if (found) return found.key;
    }
    return active;
  });
  const activeRoute = $derived(route || active);
  function goto(path: string) {
    onnavigate(path);
    onclose?.();
  }
  function onNavClick(event: MouseEvent, path: string) {
    if (event.defaultPrevented) return;
    if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    event.preventDefault();
    goto(path);
  }
</script>

<svelte:window onkeydown={keydown} />
<aside
  class={open ? "sidebar open" : "sidebar"}
  id="primary-navigation"
  aria-label="Navigation"
  role={open ? "dialog" : undefined}
  aria-modal={open ? "true" : undefined}
  bind:this={panel}
  tabindex="-1"
>
  <div class="brand"><span class="brand-dot"><img src="/favicon.svg" alt="" width="32" height="32" /></span><span>MiniCloud</span></div>
  <nav class="nav" aria-label="Navigation principale">
    {#each sections as section (section.key)}
      <div class="nav-group">
        <a
          class={["nav-section", activeSection === section.key ? "active" : ""].filter(Boolean).join(" ")}
          href={section.path}
          aria-current={activeSection === section.key && !children[section.key]?.some((child) => child.routes.includes(activeRoute)) ? "page" : undefined}
          aria-expanded={activeSection === section.key && !!children[section.key]}
          onclick={(event) => onNavClick(event, section.path)}
        >{section.label}</a>
        {#if activeSection === section.key && children[section.key]?.length}
          <div class="nav-sub" role="group" aria-label={section.label}>
            {#each children[section.key] as item (item.path)}
              <a
                class={["sub", item.routes.includes(activeRoute) ? "active" : ""].filter(Boolean).join(" ")}
                href={item.path}
                aria-current={item.routes.includes(activeRoute) ? "page" : undefined}
                onclick={(event) => onNavClick(event, item.path)}
              >{item.label}</a>
            {/each}
          </div>
        {/if}
      </div>
    {/each}
  </nav>
  <a class="btn btn-sm sidebar-docs" href="/api/docs" target="_blank" rel="noopener noreferrer">Documentation API</a>
</aside>
