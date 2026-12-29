<script lang="ts">
  let {
    page = 1,
    pageSize = 10,
    total = 0,
    hasMore = false,
    loading = false,
    label = "éléments",
    loaded,
    onprev,
    onnext,
    onloadmore,
  }: {
    page?: number;
    pageSize?: number;
    total?: number;
    hasMore?: boolean;
    loading?: boolean;
    label?: string;
    loaded?: number;
    onprev?: () => void;
    onnext?: () => void;
    onloadmore?: () => void;
  } = $props();

  const start = $derived(total ? Math.min((page - 1) * pageSize + 1, total) : 0);
  const end = $derived(onloadmore ? Math.min(loaded ?? page * pageSize, total) : Math.min(page * pageSize, total));
  const hasPrev = $derived(page > 1);
  const hasNext = $derived(onloadmore ? hasMore : page * pageSize < total);
</script>

{#if total > pageSize || hasMore || page > 1}
  <div class="row pagination" style="justify-content:space-between;align-items:center;margin-top:.75rem;gap:.5rem">
    <span class="small muted">
      {#if total > 0}{start}–{end} sur {total} {label}{:else}{label}{/if}
    </span>
    <div class="row" style="gap:.5rem">
      {#if onloadmore}
        {#if hasMore}
          <button class="btn btn-sm" disabled={loading} onclick={onloadmore}>{loading ? "Chargement…" : "Charger plus"}</button>
        {/if}
      {:else}
        <button class="btn btn-sm" disabled={loading || !hasPrev} onclick={() => onprev?.()}>Précédent</button>
        <button class="btn btn-sm" disabled={loading || !hasNext} onclick={() => onnext?.()}>Suivant</button>
      {/if}
    </div>
  </div>
{/if}
