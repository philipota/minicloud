<script lang="ts">
  import type { Snippet } from "svelte";
  let { eyebrow = "", title, description = "", actionLabel = "", onaction, actionDisabled = false, children }: {
    eyebrow?: string;
    title: string;
    description?: string;
    actionLabel?: string;
    onaction?: () => void;
    actionDisabled?: boolean;
    children?: Snippet;
  } = $props();
</script>

<div class="screen-header">
  <div>
    {#if eyebrow}<p class="eyebrow">{eyebrow}</p>{/if}
    <h2>{title}</h2>
    {#if description}<p class="muted small">{description}</p>{/if}
  </div>
  <div class="row">
    {#if children}{@render children()}{/if}
    {#if actionLabel && onaction}<button class="btn btn-primary" onclick={onaction} disabled={actionDisabled}>{actionLabel}</button>{/if}
  </div>
</div>
