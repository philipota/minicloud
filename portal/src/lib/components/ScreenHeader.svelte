<script lang="ts">
  import type { Snippet } from "svelte";
  import PageHeader from "./PageHeader.svelte";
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

<PageHeader {eyebrow} {title} {description} {actionLabel} {onaction} {actionDisabled}>
  {#if children}{@render children()}{/if}
</PageHeader>
