<script lang="ts">
  import { tick } from "svelte";
  import CopyValue from "./CopyValue.svelte";
  import { qrAllowed, qrSvg } from "../qrCode";
  import { isAbsoluteResolvedUrl } from "../urlSafety";

  let {
    value = "",
    label = "QR code",
    secret = false,
    warning = "",
  }: {
    value?: string;
    label?: string;
    secret?: boolean;
    warning?: string;
  } = $props();

  const uid = $props.id();
  const titleId = `qr-title-${uid}`;
  const text = $derived(String(value ?? "").trim());
  const eligible = $derived(isAbsoluteResolvedUrl(text));
  let mode = $state<"closed" | "warning" | "qr">("closed");
  let confirmed = $state(false);
  let panel: HTMLDivElement | undefined = $state();
  let previousFocus: HTMLElement | null = null;
  let lastText = "";
  const ready = $derived(mode === "qr" && eligible && qrAllowed(text, { secret, confirmed: !secret || confirmed }));
  const svg = $derived(ready ? qrSvg(text) : "");
  const modalOpen = $derived(mode !== "closed");
  const secretWarning = $derived(
    warning || "Ce QR code contient un secret (mot de passe ou jeton). Toute personne qui le scanne ou le photographie peut l'utiliser. Ne l'affichez que dans un environnement sûr."
  );

  $effect(() => {
    if (text !== lastText) {
      lastText = text;
      mode = "closed";
      confirmed = false;
    }
  });

  $effect(() => {
    if (!modalOpen) return;
    previousFocus = typeof document !== "undefined" ? document.activeElement as HTMLElement : null;
    void tick().then(() => {
      const focusable = panel?.querySelector<HTMLElement>("button, [href], input, select, textarea, [tabindex]:not([tabindex='-1'])");
      (focusable || panel)?.focus();
    });
    return () => {
      previousFocus?.focus?.();
      previousFocus = null;
    };
  });

  function open() {
    if (!eligible) return;
    if (secret) {
      confirmed = false;
      mode = "warning";
      return;
    }
    confirmed = false;
    mode = "qr";
  }
  function confirmSecret() {
    confirmed = true;
    mode = "qr";
    void tick().then(() => {
      const focusable = panel?.querySelector<HTMLElement>("button, [href], input, select, textarea, [tabindex]:not([tabindex='-1'])");
      focusable?.focus();
    });
  }
  function close() {
    mode = "closed";
    confirmed = false;
  }
  function onKeydown(event: KeyboardEvent) {
    if (mode === "closed" || !panel) return;
    if (event.key === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      close();
      return;
    }
    if (event.key !== "Tab") return;
    const nodes = Array.from(panel.querySelectorAll<HTMLElement>("button, [href], input, select, textarea, [tabindex]:not([tabindex='-1'])")).filter((el) => !el.hasAttribute("disabled"));
    if (!nodes.length) { event.preventDefault(); panel.focus(); return; }
    const first = nodes[0];
    const last = nodes[nodes.length - 1];
    if (event.shiftKey && document.activeElement === first) {
      event.preventDefault();
      last.focus();
    } else if (!event.shiftKey && document.activeElement === last) {
      event.preventDefault();
      first.focus();
    }
  }
</script>

<svelte:window onkeydown={onKeydown} />

{#if eligible}
  <span class="qr-button-wrap">
    <button
      type="button"
      class="btn btn-sm qr-trigger"
      onclick={open}
      aria-haspopup="dialog"
      aria-label={secret ? `Afficher le QR code (secret) — ${label}` : `Afficher le QR code — ${label}`}
      title={secret ? `QR code (secret) — ${label}` : `QR code — ${label}`}
    >QR</button>
  </span>
{/if}

{#if modalOpen && eligible}
  <div class="overlay" role="presentation" onclick={(event) => { if (event.target === event.currentTarget) close(); }}>
    <div class="modal qr-modal" role="dialog" aria-modal="true" aria-labelledby={titleId} tabindex="-1" bind:this={panel}>
      <div class="section-head">
        <h3 id={titleId}>{mode === "warning" ? `Avertissement — QR code secret (${label})` : `QR code — ${label}`}</h3>
        <button type="button" class="btn btn-sm" onclick={close} aria-label="Fermer le QR code">Fermer</button>
      </div>
      {#if mode === "warning"}
        <div class="alert alert-error" role="alert">
          <strong>QR code de secret</strong> — {secretWarning}
        </div>
        <p class="small muted">Aucun QR code n'est généré avant votre confirmation explicite. Privilégiez la copie directe dans un gestionnaire de mots de passe.</p>
        <div class="row" style="justify-content:flex-end">
          <button type="button" class="btn" onclick={close}>Annuler</button>
          <button type="button" class="btn btn-danger" onclick={confirmSecret}>Afficher le QR code</button>
        </div>
      {:else if svg}
        <div class="qr-image" role="img" aria-label={`QR code pour ${label}`}>{@html svg}</div>
        {#if !secret}
          <div class="qr-modal-value"><CopyValue value={text} label={label} /></div>
        {:else}
          <p class="small muted">Ce QR code contient un secret : ne le partagez pas et fermez cette fenêtre après usage.</p>
        {/if}
        <p class="small muted">Scannez ce QR code avec l'application appropriée et vérifiez la source avant d'ouvrir un lien.</p>
      {:else}
        <div class="alert alert-error" role="alert">QR code impossible : valeur vide, relative ou modèle non résolu.</div>
      {/if}
    </div>
  </div>
{/if}
