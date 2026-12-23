<script lang="ts">
  let { active = "overview", open = false, onnavigate, onclose }: {
    active: string;
    open?: boolean;
    onnavigate: (path: string) => void;
    onclose?: () => void;
  } = $props();

  const items = [
    { key: "overview", label: "Accueil", path: "/" },
    { key: "resources", label: "Ressources", path: "/resources" },
    { key: "organization", label: "Organisation", path: "/organization/projects" },
    { key: "identity", label: "Identité & accès", path: "/identity/users" },
    { key: "vault", label: "Coffre", path: "/vault" },
    { key: "platform", label: "Plateforme", path: "/platform/services" },
    { key: "platformMessagingDNS", label: "Messagerie & DNS", path: "/platform/messaging-dns" },
  ];
  function goto(path: string) {
    onnavigate(path);
    onclose?.();
  }
</script>

<aside class={open ? "sidebar open" : "sidebar"} aria-label="Navigation">
  <div class="brand"><span class="brand-dot">MC</span><span>MiniCloud</span></div>
  <nav class="nav" aria-label="Navigation principale">
    {#each items as item}
      <button class={active === item.key ? "active" : ""} aria-current={active === item.key ? "page" : undefined} onclick={() => goto(item.path)}>{item.label}</button>
    {/each}
  </nav>
</aside>
