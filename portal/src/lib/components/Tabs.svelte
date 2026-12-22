<script lang="ts">
  let { tabs, active, onselect }: { tabs: { id: string; label: string }[]; active: string; onselect: (id: string) => void } = $props();
</script>
<div class="tabs" role="tablist">
  {#each tabs as tab}
    <button role="tab" aria-selected={active === tab.id} class={active === tab.id ? "active" : ""} onclick={() => onselect(tab.id)}>{tab.label}</button>
  {/each}
</div>
