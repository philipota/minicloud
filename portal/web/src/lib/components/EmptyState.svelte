<script lang="ts">
  import Icon from "./Icon.svelte";
  let {
    icon = "info",
    title,
    message,
    actionLabel,
    onaction,
  }: {
    icon?: string;
    title: string;
    message?: string;
    actionLabel?: string;
    onaction?: () => void;
  } = $props();
</script>

<div class="empty-state">
  <Icon name={icon} />
  <h2>{title}</h2>
  {#if message}<p>{message}</p>{/if}
  {#if actionLabel && onaction}
    <button type="button" class="btn btn-secondary btn-sm mt-1" onclick={onaction}>{actionLabel}</button>
  {/if}
</div>
