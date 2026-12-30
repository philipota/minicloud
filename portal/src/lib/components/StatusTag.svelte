<script lang="ts">
  let { status = "", label = "" }: { status?: string; label?: string } = $props();

  function toneFor(value: string): string {
    const s = String(value || "").toLowerCase();
    if (["ok", "active", "succeeded", "success", "healthy", "allowed", "enabled", "connected", "authorized"].includes(s)) return "ok";
    if (["failed", "failure", "error", "danger", "revoked", "denied", "disabled", "unavailable", "canceled", "cancelled"].includes(s)) return "danger";
    if (["warn", "warning", "pending", "queued", "running", "degraded", "required", "loading"].includes(s)) return "warn";
    return "";
  }
  const tone = $derived(toneFor(status));
  const text = $derived(label || status || "—");
</script>

<span class={`tag status-tag ${tone}`.trim()} data-status={status.toLowerCase()}>{text}</span>
