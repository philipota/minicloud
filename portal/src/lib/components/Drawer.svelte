<script lang="ts">
  import type { Snippet } from "svelte";
  import { tick } from "svelte";
  let { open = false, title = "", onclose, children }: {
    open?: boolean;
    title?: string;
    onclose: () => void;
    children?: Snippet;
  } = $props();
  let panel: HTMLDivElement | undefined = $state();
  let previousFocus: HTMLElement | null = null;

  $effect(() => {
    if (!open) return;
    previousFocus = typeof document !== "undefined" ? document.activeElement as HTMLElement : null;
    void tick().then(() => {
      const focusable = panel?.querySelector<HTMLElement>("input, select, textarea, button, a[href]");
      (focusable || panel)?.focus();
    });
    return () => { previousFocus?.focus?.(); };
  });

  function keydown(e: KeyboardEvent) {
    if (!open || !panel || e.defaultPrevented) return;
    if (typeof document !== "undefined" && document.querySelector("[role='alertdialog']")) return;
    if (e.key === "Escape") { e.preventDefault(); onclose(); return; }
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
    <div class="drawer" role="dialog" aria-modal="true" aria-label={title} tabindex="-1" bind:this={panel}>
      <div class="drawer-head">
        <h3>{title}</h3>
        <button class="btn btn-sm" onclick={onclose} aria-label="Fermer">Fermer</button>
      </div>
      <div class="drawer-body">{@render children?.()}</div>
    </div>
  </div>
{/if}
