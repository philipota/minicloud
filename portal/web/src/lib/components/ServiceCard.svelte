<script lang="ts">
  import type { Service, UnitStatus } from "#lib/api";
  import { healthClass, healthLabel, safeURL, unitClass, unitLabel } from "#lib/format";
  import Icon from "./Icon.svelte";
  import StatusBadge from "./StatusBadge.svelte";

  let {
    service,
    health,
    unit,
    unitsAvailable = true,
  }: {
    service: Service;
    health?: string;
    unit?: UnitStatus;
    unitsAvailable?: boolean;
  } = $props();

  const publicURL = $derived(safeURL(service.url_public));
  const internalURL = $derived(safeURL(service.url_internal));
  const openURL = $derived(publicURL || internalURL);
  const openLabel = $derived(publicURL ? "Ouvrir" : internalURL ? "Ouvrir (interne)" : "");
  const status = $derived(health || "unknown");
  const unitTone = $derived(unitsAvailable && service.unit ? unitClass(unit?.active_state) : "muted");
  const unitText = $derived(
    !service.unit ? "" : !unitsAvailable ? "Agent indisponible" : unit ? unitLabel(unit.active_state, unit.sub_state) : "Inconnu",
  );
  const unitIcon = $derived(unitTone === "ok" ? "check" : unitTone === "danger" ? "x" : unitTone === "warn" ? "alert-triangle" : "help");
</script>

<article class="service-card" data-service-id={service.id}>
  <div class="flex items-start justify-between gap-3">
    <div class="min-w-0">
      <div class="service-card-top">
        {#if service.category}<span class="badge badge-accent">{service.category}</span>{/if}
        {#if service.protected}<StatusBadge tone="warn" label="Protégé" icon="lock" />{/if}
      </div>
      <h3><a href={`/services/${encodeURIComponent(service.id)}`}>{service.name}</a></h3>
    </div>
    <StatusBadge tone={healthClass(status)} label={healthLabel(status)} />
  </div>

  {#if service.description}
    <p class="service-desc">{service.description}</p>
  {/if}

  {#if service.tags?.length}
    <div class="service-tags">
      {#each service.tags as tag}
        <span class="tag">#{tag}</span>
      {/each}
    </div>
  {/if}

  <div class="service-statuses">
    {#if service.unit}
      <span class={`pill pill-${unitTone}`}>
        <Icon name={unitIcon} size={12} />
        {unitText}
      </span>
    {/if}
    {#if service.unit}
      <span class="meta mono self-center">{service.unit}</span>
    {/if}
  </div>

  <div class="service-card-footer">
    <div class="flex flex-wrap gap-1.5">
      {#if openURL}
        <a class="btn btn-primary btn-sm" href={openURL} target="_blank" rel="noopener noreferrer">
          {openLabel}
          <Icon name="external" size={13} />
        </a>
      {/if}
      <a class="btn btn-secondary btn-sm" href={`/services/${encodeURIComponent(service.id)}`}>Gérer</a>
    </div>
    <span class="meta mono">{service.id}</span>
  </div>
</article>
