<script lang="ts">
  let { open = false, title = "Confirmer", message = "", confirmLabel = "Supprimer", onconfirm, oncancel }: {
    open?: boolean;
    title?: string;
    message?: string;
    confirmLabel?: string;
    onconfirm: () => void;
    oncancel: () => void;
  } = $props();
</script>

<svelte:window onkeydown={(e) => { if (open && e.key === "Escape") oncancel(); }} />
{#if open}
  <div class="overlay" role="presentation">
    <div class="modal" role="alertdialog" aria-modal="true" aria-label={title}>
      <h3>{title}</h3>
      <p class="muted">{message}</p>
      <div class="row" style="justify-content:flex-end">
        <button class="btn" onclick={oncancel}>Annuler</button>
        <button class="btn btn-danger" onclick={onconfirm}>{confirmLabel}</button>
      </div>
    </div>
  </div>
{/if}
