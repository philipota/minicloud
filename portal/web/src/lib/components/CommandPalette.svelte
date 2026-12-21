<script lang="ts">
  import { goto } from "$app/navigation";
  import { apiFetch, errorMessage, type Service } from "#lib/api";
  import Icon from "./Icon.svelte";

  let { open = false, onclose }: { open?: boolean; onclose: () => void } = $props();
  let query = $state("");
  let services = $state<Service[]>([]);
  let loading = $state(false);
  let error = $state("");
  let selected = $state(0);
  let inputEl: HTMLInputElement | undefined = $state();

  const filtered = $derived.by(() => {
    const q = query.trim().toLowerCase();
    if (!q) return services;
    return services.filter((svc) =>
      [svc.name, svc.description ?? "", svc.category ?? "", (svc.tags ?? []).join(" ")]
        .join(" ")
        .toLowerCase()
        .includes(q),
    );
  });

  $effect(() => {
    if (!open) return;
    query = "";
    selected = 0;
    error = "";
    loading = true;
    const previous = typeof document !== "undefined" ? document.activeElement : null;
    queueMicrotask(() => inputEl?.focus());
    apiFetch<{ items: Service[] }>("/api/v1/services")
      .then((data) => {
        services = data.items ?? [];
      })
      .catch((err) => {
        error = errorMessage(err, "Impossible de charger les services.");
      })
      .finally(() => {
        loading = false;
      });
    return () => {
      if (previous instanceof HTMLElement) previous.focus();
    };
  });

  $effect(() => {
    if (selected >= filtered.length) selected = Math.max(0, filtered.length - 1);
  });

  async function choose(service: Service) {
    onclose();
    await goto(`/services/${encodeURIComponent(service.id)}`);
  }

  function onkeydown(event: KeyboardEvent) {
    if (!open) return;
    if (event.key === "Escape") {
      event.preventDefault();
      onclose();
    } else if (event.key === "ArrowDown") {
      event.preventDefault();
      if (filtered.length) selected = (selected + 1) % filtered.length;
    } else if (event.key === "ArrowUp") {
      event.preventDefault();
      if (filtered.length) selected = (selected - 1 + filtered.length) % filtered.length;
    } else if (event.key === "Enter" && filtered[selected]) {
      event.preventDefault();
      void choose(filtered[selected]);
    }
  }
</script>

<svelte:window onkeydown={onkeydown} />

{#if open}
  <div class="command-overlay" role="presentation" onclick={(event) => { if (event.target === event.currentTarget) onclose(); }}>
    <div class="command-dialog" role="dialog" aria-modal="true" aria-label="Rechercher un service">
      <div class="command-input-wrap">
        <Icon name="search" />
        <input
          bind:this={inputEl}
          bind:value={query}
          type="search"
          placeholder="Rechercher un service, une catégorie, un tag…"
          aria-label="Rechercher un service"
          aria-controls="command-list"
          autocomplete="off"
        />
        <button type="button" class="icon-btn" aria-label="Fermer la recherche" onclick={onclose}>
          <Icon name="x" />
        </button>
      </div>
      <div class="command-list" id="command-list" role="listbox" aria-label="Services">
        {#if loading}
          <p class="muted m-0 p-3 text-sm">Chargement du catalogue…</p>
        {:else if error}
          <p class="alert alert-danger m-2 text-sm" role="alert">{error}</p>
        {:else if filtered.length === 0}
          <p class="muted m-0 p-3 text-sm">Aucun service ne correspond à cette recherche.</p>
        {:else}
          {#each filtered as service, index (service.id)}
            <button
              type="button"
              class="command-item"
              role="option"
              aria-selected={index === selected ? "true" : "false"}
              onmouseenter={() => (selected = index)}
              onclick={() => choose(service)}
            >
              <span>
                <strong>{service.name}</strong>
                <small class="block">{service.category || "Service"}</small>
              </span>
              <span class="meta mono">{service.id}</span>
            </button>
          {/each}
        {/if}
      </div>
    </div>
  </div>
{/if}
