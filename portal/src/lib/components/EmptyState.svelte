<script lang="ts">
  import type { Snippet } from "svelte";
  let { title = "Aucun élément", description = "", children }: { title?: string; description?: string; children?: Snippet } = $props();
</script>
<div class="empty empty-state"><p><strong>{title}</strong></p>{#if description}<p class="muted small">{description}</p>{/if}{#if children}<div class="empty-actions">{@render children()}</div>{/if}</div>
