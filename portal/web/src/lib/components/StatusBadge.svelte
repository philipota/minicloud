<script lang="ts">
  import Icon from "./Icon.svelte";

  type Tone = "ok" | "danger" | "warn" | "muted" | "info";
  let { tone = "muted", label, icon }: { tone?: Tone; label: string; icon?: string } = $props();
  const defaults: Record<Tone, string> = {
    ok: "check",
    danger: "x",
    warn: "alert-triangle",
    muted: "help",
    info: "info",
  };
</script>

<span class={`pill pill-${tone}`}>
  <Icon name={icon ?? defaults[tone]} size={12} />
  {label}
</span>
