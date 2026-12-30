<script lang="ts">
  let { active = "overview", route = "", open = false, onnavigate, onclose }: {
    active: string;
    route?: string;
    open?: boolean;
    onnavigate: (path: string) => void;
    onclose?: () => void;
  } = $props();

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
      { label: "Coffre", path: "/vault", routes: ["vault"] },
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
</script>

<aside class={open ? "sidebar open" : "sidebar"} aria-label="Navigation">
  <div class="brand"><span class="brand-dot"><img src="/favicon.svg" alt="" width="32" height="32" /></span><span>MiniCloud</span></div>
  <nav class="nav" aria-label="Navigation principale">
    {#each sections as section}
      <div class="nav-group">
        <button
          class={["nav-section", activeSection === section.key ? "active" : ""].filter(Boolean).join(" ")}
          aria-current={activeSection === section.key && !children[section.key]?.some((child) => child.routes.includes(activeRoute)) ? "page" : undefined}
          aria-expanded={activeSection === section.key && !!children[section.key]}
          onclick={() => goto(section.path)}
        >{section.label}</button>
        {#if activeSection === section.key && children[section.key]?.length}
          <div class="nav-sub" role="group" aria-label={section.label}>
            {#each children[section.key] as item}
              <button
                class={["sub", item.routes.includes(activeRoute) ? "active" : ""].filter(Boolean).join(" ")}
                aria-current={item.routes.includes(activeRoute) ? "page" : undefined}
                onclick={() => goto(item.path)}
              >{item.label}</button>
            {/each}
          </div>
        {/if}
      </div>
    {/each}
  </nav>
</aside>
