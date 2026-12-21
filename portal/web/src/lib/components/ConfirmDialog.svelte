<script lang="ts">
  import Icon from "./Icon.svelte";

  let {
    open = false,
    title,
    message,
    warning,
    confirmLabel = "Confirmer",
    cancelLabel = "Annuler",
    tone = "primary",
    busy = false,
    error,
    onconfirm,
    oncancel,
  }: {
    open?: boolean;
    title: string;
    message: string;
    warning?: string;
    error?: string;
    confirmLabel?: string;
    cancelLabel?: string;
    tone?: "primary" | "danger";
    busy?: boolean;
    onconfirm: () => void;
    oncancel: () => void;
  } = $props();

  let dialogEl: HTMLDialogElement | undefined = $state();

  $effect(() => {
    if (!dialogEl) return;
    if (open && !dialogEl.open) {
      dialogEl.showModal();
    } else if (!open && dialogEl.open) {
      dialogEl.close();
    }
  });

  function handleCancel(event: Event) {
    event.preventDefault();
    if (!busy) oncancel();
  }
</script>

<dialog bind:this={dialogEl} class="modal" oncancel={handleCancel} onclose={() => { if (!busy && open) oncancel(); }}>
  <div class="modal-content">
    <div class="flex items-start gap-2.5">
      <span class={`mt-0.5 ${tone === "danger" ? "text-danger" : "text-accent"}`}>
        <Icon name={tone === "danger" ? "alert-triangle" : "info"} size={20} />
      </span>
      <div>
        <h2>{title}</h2>
        <p>{message}</p>
        {#if warning}
          <div class="alert alert-warn">
            <Icon name="alert-triangle" />
            <span>{warning}</span>
          </div>
        {/if}
        {#if error}
          <div class="alert alert-danger mt-2" role="alert">
            <Icon name="alert-circle" />
            <span>{error}</span>
          </div>
        {/if}
      </div>
    </div>
    <div class="modal-actions">
      <button type="button" class="btn btn-ghost" onclick={oncancel} disabled={busy}>{cancelLabel}</button>
      <button
        type="button"
        class={`btn ${tone === "danger" ? "btn-danger" : "btn-primary"}`}
        onclick={onconfirm}
        disabled={busy}
        aria-busy={busy}
      >
        {#if busy}<span class="spinner" aria-hidden="true"></span>{/if}
        {busy ? "Traitement…" : confirmLabel}
      </button>
    </div>
  </div>
</dialog>
