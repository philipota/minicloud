<script lang="ts">
  let { message = "Une erreur est survenue", onretry }: { message?: string; onretry?: () => void } = $props();
</script>
<div class="alert alert-error error-state" role="alert">
  <span>{message}</span>
  {#if onretry}<button class="btn btn-sm error-retry" onclick={onretry}>Réessayer</button>{/if}
</div>
