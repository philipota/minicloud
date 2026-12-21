<script lang="ts">
  let { className = "h-4 w-full" }: { className?: string } = $props();
</script>

<div class={`skeleton ${className}`} aria-hidden="true"></div>
