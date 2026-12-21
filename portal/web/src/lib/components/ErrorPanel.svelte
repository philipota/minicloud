<script lang="ts">
  import Icon from "./Icon.svelte";
  let { message, title = "Indisponible", onretry }: { message: string; title?: string; onretry?: () => void } = $props();
</script>

<div class="alert alert-danger" role="alert">
  <Icon name="alert-circle" />
  <div class="flex-1">
    <strong>{title}</strong>
    <p class="m-0 mt-0.5 text-sm opacity-90">{message}</p>
  </div>
  {#if onretry}
    <button type="button" class="btn btn-sm btn-secondary" onclick={onretry}>Réessayer</button>
  {/if}
</div>
