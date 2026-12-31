<script lang="ts">
  import { onDestroy, onMount } from "svelte";
  import { copyText } from "../clipboard";

  let {
    value,
    label = "",
    copyValue,
    autoHideMs = 120000,
    onhide,
  }: {
    value: string;
    label?: string;
    copyValue?: string;
    autoHideMs?: number;
    onhide?: () => void;
  } = $props();

  const revealedValue = $derived(value ?? "");
  const copyTarget = $derived(copyValue ?? revealedValue);
  let copied = $state(false);
  let copyFailed = $state(false);
  let autoHideTimer: ReturnType<typeof setTimeout> | null = null;
  let clipboardTimer: ReturnType<typeof setTimeout> | null = null;
  let copiedTimer: ReturnType<typeof setTimeout> | null = null;

  function clearAutoHide() {
    if (autoHideTimer) { clearTimeout(autoHideTimer); autoHideTimer = null; }
  }
  function cancelClipboardTimer() {
    if (clipboardTimer) { clearTimeout(clipboardTimer); clipboardTimer = null; }
  }
  function clearCopiedClipboard() {
    if (clipboardTimer) {
      cancelClipboardTimer();
      // Best-effort: actively overwrite the clipboard now that the secret is being hidden.
      if (typeof navigator !== "undefined") void navigator.clipboard?.writeText("").catch(() => {});
    }
  }

  onMount(() => {
    if (autoHideMs && autoHideMs > 0) {
      autoHideTimer = setTimeout(() => {
        autoHideTimer = null;
        onhide?.();
      }, autoHideMs);
    }
  });

  onDestroy(() => {
    clearAutoHide();
    clearCopiedClipboard();
    if (copiedTimer) clearTimeout(copiedTimer);
  });

  async function copySecret() {
    if (!copyTarget) return;
    copyFailed = false;
    try {
      const ok = await copyText(copyTarget, { secret: true });
      if (!ok) {
        copied = false;
        copyFailed = true;
        return;
      }
      copied = true;
      cancelClipboardTimer();
      // Overwrite the clipboard after 45s so the secret does not linger.
      clipboardTimer = setTimeout(() => {
        clipboardTimer = null;
        void navigator.clipboard?.writeText("").catch(() => {});
      }, 45000);
      if (copiedTimer) clearTimeout(copiedTimer);
      copiedTimer = setTimeout(() => { copied = false; }, 2000);
    } catch { /* clipboard unavailable in this browser */ }
  }

  function mask() {
    clearAutoHide();
    clearCopiedClipboard();
    onhide?.();
  }
</script>

<div class="secret-reveal">
  {#if label}<div class="small muted secret-reveal-label">{label}</div>{/if}
  <pre class="log secret-reveal-value" style="user-select:all">{revealedValue}</pre>
  <div class="row" style="gap:6px">
    <button class="btn btn-sm" onclick={copySecret}>{copied ? "Copié" : "Copier"}</button>
    <button class="btn btn-sm" onclick={mask}>Masquer</button>
  </div>
  {#if copyFailed}
    <div class="small danger-text" role="alert">Copie sécurisée impossible : presse-papiers indisponible. Sélectionnez le secret manuellement.</div>
  {/if}
</div>
