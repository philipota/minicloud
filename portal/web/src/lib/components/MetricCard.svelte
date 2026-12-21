<script lang="ts">
  import Icon from "./Icon.svelte";
  let {
    label,
    value,
    note,
    percent,
    icon = "activity",
  }: {
    label: string;
    value: string;
    note?: string;
    percent?: number;
    icon?: string;
  } = $props();

  const pct = $derived(
    percent === undefined || !Number.isFinite(percent) ? null : Math.max(0, Math.min(100, percent)),
  );
  const meterTone = $derived(pct === null ? "" : pct >= 90 ? "meter-danger" : pct >= 80 ? "meter-warn" : "meter-ok");
</script>

<article class="metric-card">
  <div class="metric-head">
    <span class="metric-label flex items-center gap-1.5">
      <Icon name={icon} size={14} />
      {label}
    </span>
    <strong class="metric-value mono">{value}</strong>
  </div>
  {#if pct !== null}
    <progress
      class={`meter-progress ${meterTone}`}
      value={pct}
      max="100"
      aria-label={label}
    ></progress>
  {/if}
  {#if note}
    <p class="meta m-0">{note}</p>
  {/if}
</article>
