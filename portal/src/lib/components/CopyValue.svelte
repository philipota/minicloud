<script lang="ts">
  import { onDestroy } from "svelte";
  import { copyText, scheduleClipboardClear } from "../clipboard";

  let {
    value = "",
    label = "Valeur",
    secret = false,
    showValue = true,
  }: {
    value?: string;
    label?: string;
    secret?: boolean;
    showValue?: boolean;
  } = $props();

  const text = $derived(String(value ?? ""));
  let copied = $state(false);
  let failed = $state(false);
  let feedbackTimer: ReturnType<typeof setTimeout> | null = null;
  let cancelClipboardClear: (() => void) | null = null;
  let textEl: HTMLSpanElement | undefined = $state();

  function clearFeedbackTimer() {
    if (feedbackTimer) { clearTimeout(feedbackTimer); feedbackTimer = null; }
  }
  function cancelSecretClear(overwrite = false) {
    if (!cancelClipboardClear) return;
    cancelClipboardClear();
    cancelClipboardClear = null;
    if (overwrite && typeof navigator !== "undefined") {
      try { void navigator.clipboard?.writeText("").catch?.(() => {}); } catch { /* ignore */ }
    }
  }
  function selectValue() {
    if (!textEl || typeof window === "undefined") return;
    try {
      const selection = window.getSelection?.();
      if (!selection || typeof document === "undefined" || typeof document.createRange !== "function") return;
      const range = document.createRange();
      range.selectNodeContents(textEl);
      selection.removeAllRanges();
      selection.addRange(range);
    } catch { /* selection fallback is best-effort */ }
  }
  async function copyValue() {
    if (!text) return;
    clearFeedbackTimer();
    cancelSecretClear(false);
    copied = false;
    failed = false;
    const ok = await copyText(text);
    if (!ok) {
      failed = true;
      selectValue();
      feedbackTimer = setTimeout(() => { failed = false; feedbackTimer = null; }, 2500);
      return;
    }
    copied = true;
    if (secret) {
      cancelSecretClear();
      cancelClipboardClear = scheduleClipboardClear(45000);
    }
    feedbackTimer = setTimeout(() => { copied = false; feedbackTimer = null; }, 2000);
  }

  onDestroy(() => {
    clearFeedbackTimer();
    cancelSecretClear(true);
  });
</script>

<span class="copy-value">
  {#if showValue}
    <span
      class="copy-value-text mono small break"
      bind:this={textEl}
    >{text || "—"}</span>
  {/if}
  <button
    type="button"
    class="btn btn-sm copy-value-button"
    disabled={!text}
    onclick={copyValue}
    aria-label={copied ? `${label} copié` : failed ? `Copie de ${label} impossible` : `Copier ${label}`}
    title={`Copier ${label}`}
  >{copied ? "Copié" : "Copier"}</button>
  <span class="sr-only" role="status" aria-live="polite">{copied ? `${label} copié` : failed ? `Copie impossible : sélectionnez ${label} manuellement` : ""}</span>
  {#if failed}
    <span class="copy-value-error small danger-text" role="alert">Copie impossible — sélectionnez la valeur.</span>
  {/if}
</span>
