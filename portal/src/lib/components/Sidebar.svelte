<script lang="ts">
  let { active = "overview", route = "", open = false, onnavigate, onclose }: {
    active: string;
    route?: string;
    open?: boolean;
    onnavigate: (path: string) => void;
    onclose?: () => void;
  } = $props();

  const items = [
    { key: "overview", label: "Accueil", path: "/", routes: ["overview"], sub: false },
    { key: "resources", label: "Ressources", path: "/resources", routes: ["resources", "resourceCreate", "resource"], sub: false },
    { key: "architecture", label: "Architecture", path: "/resources/architecture", routes: ["architecture"], sub: true },
    { key: "organization", label: "Organisation", path: "/organization/projects", routes: ["projects", "project"], sub: false },
    { key: "subscriptions", label: "Souscriptions", path: "/organization/subscriptions", routes: ["subscriptions"], sub: true },
    { key: "identity", label: "Identité & accès", path: "/identity/users", routes: ["identityUsers"], sub: false },
    { key: "identityApplications", label: "Applications", path: "/identity/applications", routes: ["identityApplications", "identityApplication"], sub: true },
    { key: "identityGroups", label: "Groupes", path: "/identity/groups", routes: ["identityGroups"], sub: true },
    { key: "identityRoles", label: "Rôles & attributions", path: "/identity/roles", routes: ["identityRoles"], sub: true },
    { key: "identityManagedIdentities", label: "Identités managées", path: "/identity/managed-identities", routes: ["identityManagedIdentities"], sub: true },
    { key: "vault", label: "Coffre", path: "/vault", routes: ["vault"], sub: false },
    { key: "vpn", label: "VPN", path: "/vpn", routes: ["vpn"], sub: false },
    { key: "platform", label: "Plateforme", path: "/platform/services", routes: ["platformServices"], sub: false },
    { key: "platformMessagingDNS", label: "Messagerie & DNS", path: "/platform/messaging-dns", routes: ["platformMessagingDNS"], sub: true },
    { key: "platformSettings", label: "Réglages", path: "/platform/settings", routes: ["platformSettings"], sub: true },
    { key: "platformActivity", label: "Activité", path: "/platform/activity", routes: ["platformActivity"], sub: true },
    { key: "account", label: "Mon compte & sécurité", path: "/account", routes: ["account"], sub: false },
  ];
  const activeKey = $derived.by(() => {
    if (route) {
      const exact = items.find((item) => item.routes.includes(route));
      if (exact) return exact.key;
    }
    return active;
  });
  function goto(path: string) {
    onnavigate(path);
    onclose?.();
  }
</script>

<aside class={open ? "sidebar open" : "sidebar"} aria-label="Navigation">
  <div class="brand"><span class="brand-dot"><img src="/favicon.svg" alt="" width="32" height="32" /></span><span>MiniCloud</span></div>
  <nav class="nav" aria-label="Navigation principale">
    {#each items as item}
      <button class={[item.sub ? "sub" : "", activeKey === item.key ? "active" : ""].filter(Boolean).join(" ")} aria-current={activeKey === item.key ? "page" : undefined} onclick={() => goto(item.path)}>{item.label}</button>
    {/each}
  </nav>
</aside>
