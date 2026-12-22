<script lang="ts">
  let { message = "Une erreur est survenue", onretry }: { message?: string; onretry?: () => void } = $props();
</script>
<div class="alert alert-error" role="alert"><span>{message}</span>{#if onretry}<button class="btn btn-sm" style="margin-left:.75rem" onclick={onretry}>Réessayer</button>{/if}</div>
