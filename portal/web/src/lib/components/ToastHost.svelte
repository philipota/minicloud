<script lang="ts">
  import Icon from "./Icon.svelte";
  import { dismissToast, toastState } from "#lib/stores/toasts.svelte";
</script>

<div class="toast-stack" aria-live="polite" aria-atomic="false">
  {#each toastState.items as toast (toast.id)}
    <div class={`toast toast-${toast.kind}`} role={toast.kind === "error" ? "alert" : "status"}>
      <span class={toast.kind === "success" ? "text-ok" : toast.kind === "error" ? "text-danger" : "text-info"}>
        <Icon name={toast.kind === "success" ? "check" : toast.kind === "error" ? "alert-circle" : "info"} />
      </span>
      <span class="flex-1 text-sm">{toast.message}</span>
      <button type="button" class="btn btn-ghost btn-icon btn-sm" aria-label="Fermer la notification" onclick={() => dismissToast(toast.id)}>
        <Icon name="x" size={14} />
      </button>
    </div>
  {/each}
</div>
