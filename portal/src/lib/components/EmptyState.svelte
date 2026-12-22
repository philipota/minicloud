<script lang="ts">
  import type { Snippet } from "svelte";
  let { title = "Aucun élément", description = "", children }: { title?: string; description?: string; children?: Snippet } = $props();
</script>
<div class="empty"><p><strong>{title}</strong></p>{#if description}<p class="muted small">{description}</p>{/if}{@render children?.()}</div>
