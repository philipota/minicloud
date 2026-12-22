<script lang="ts">
  import { tick } from "svelte";
  let { open = false, title = "Confirmer", message = "", confirmLabel = "Supprimer", onconfirm, oncancel }: {
    open?: boolean;
    title?: string;
    message?: string;
    confirmLabel?: string;
    onconfirm: () => void;
    oncancel: () => void;
  } = $props();
  let panel: HTMLDivElement | undefined = $state();
  let previousFocus: HTMLElement | null = null;

  $effect(() => {
    if (!open) return;
    previousFocus = typeof document !== "undefined" ? document.activeElement as HTMLElement : null;
    void tick().then(() => {
      const focusable = panel?.querySelector<HTMLElement>("button, [href], input, select, textarea, [tabindex]:not([tabindex='-1'])");
      (focusable || panel)?.focus();
    });
    return () => { previousFocus?.focus?.(); };
  });

  function keydown(e: KeyboardEvent) {
    if (!open || !panel) return;
    if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); oncancel(); return; }
    if (e.key !== "Tab") return;
    const nodes = Array.from(panel.querySelectorAll<HTMLElement>("button, [href], input, select, textarea, [tabindex]:not([tabindex='-1'])")).filter((el) => !el.hasAttribute("disabled"));
    if (!nodes.length) { e.preventDefault(); panel.focus(); return; }
    const first = nodes[0], last = nodes[nodes.length - 1];
    if (e.shiftKey && document.activeElement === first) { e.preventDefault(); last.focus(); }
    else if (!e.shiftKey && document.activeElement === last) { e.preventDefault(); first.focus(); }
  }
</script>

<svelte:window onkeydown={keydown} />
{#if open}
  <div class="overlay" role="presentation">
    <div class="modal" role="alertdialog" aria-modal="true" aria-label={title} tabindex="-1" bind:this={panel}>
      <h3>{title}</h3>
      <p class="muted">{message}</p>
      <div class="row" style="justify-content:flex-end">
        <button class="btn" onclick={oncancel}>Annuler</button>
        <button class="btn btn-danger" onclick={onconfirm}>{confirmLabel}</button>
      </div>
    </div>
  </div>
{/if}
