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

<header class="page-header screen-header">
  <div class="page-header-main">
    {#if eyebrow}<p class="eyebrow">{eyebrow}</p>{/if}
    <h1>{title}</h1>
    {#if description}<p class="muted small">{description}</p>{/if}
  </div>
  <div class="row page-header-actions">
    {#if children}{@render children()}{/if}
    {#if actionLabel && onaction}<button class="btn btn-primary" onclick={onaction} disabled={actionDisabled}>{actionLabel}</button>{/if}
  </div>
</header>
