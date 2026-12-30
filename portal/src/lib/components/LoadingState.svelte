<script lang="ts">
  let { label = "Chargement…", compact = false }: { label?: string; compact?: boolean } = $props();
</script>

<div class={compact ? "loading-state compact" : "loading-state"} role="status" aria-live="polite">
  <span class="loading-dot" aria-hidden="true"></span>
  <span>{label}</span>
</div>
