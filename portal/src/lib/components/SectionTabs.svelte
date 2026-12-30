<script lang="ts">
  let { items, active, onselect }: {
    items: { id: string; label: string; path: string }[];
    active: string;
    onselect: (path: string) => void;
  } = $props();

  function onTabClick(event: MouseEvent, path: string) {
    if (event.defaultPrevented) return;
    if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    event.preventDefault();
    onselect(path);
  }
</script>

<div class="tabs section-tabs" role="tablist" aria-label="Navigation de section">
  {#each items as item (item.id)}
    <a
      role="tab"
      href={item.path}
      aria-selected={active === item.id}
      class={active === item.id ? "active" : ""}
      onclick={(event) => onTabClick(event, item.path)}
    >{item.label}</a>
  {/each}
</div>
