<script lang="ts">
  let { items, active, onselect }: {
    items: { id: string; label: string; path: string }[];
    active: string;
    onselect: (path: string) => void;
  } = $props();
</script>

<div class="tabs section-tabs" role="tablist" aria-label="Navigation de section">
  {#each items as item}
    <button
      role="tab"
      aria-selected={active === item.id}
      class={active === item.id ? "active" : ""}
      onclick={() => onselect(item.path)}
    >{item.label}</button>
  {/each}
</div>
