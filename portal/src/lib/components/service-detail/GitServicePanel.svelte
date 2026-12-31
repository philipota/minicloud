<script lang="ts">
  import { serviceAccessLabel } from "../../serviceAccess";
  let { ctrl, service, endpoint = "" }: { ctrl: any; service: any; endpoint?: string } = $props();
  const app = $derived(ctrl.app);
  const selectedAccess = $derived((app.sharedAccess || []).find((a: any) => a.serviceId === service?.id));
  const targetEndpoint = $derived(endpoint || service?.endpoints?.[0] || "");
</script>

{#if service?.id === "git"}
  <div class="panel panel-pad" style="margin-top:1rem">
    <div class="section-head">
      <div><p class="eyebrow">MiniCloud Git</p><h3>Forgejo SaaS</h3></div>
      <span class={`tag ${selectedAccess?.canUse ? "ok" : "warn"}`}>{selectedAccess?.canUse ? "Accès autorisé" : "Permission requise"}</span>
    </div>
    <p class="small muted">Les comptes, groupes effectifs et rôles Git sont synchronisés depuis MiniCloud Identity par le job <code>directory-sync-shared</code>.</p>
    {#if selectedAccess?.canUse && targetEndpoint}
      <div class="row">
        <a class="btn btn-primary" href={targetEndpoint} target="_blank" rel="noopener noreferrer">{serviceAccessLabel("git")}</a>
      </div>
    {:else if !selectedAccess?.canUse}
      <p class="small muted">Permission <code>shared/git/use</code> requise.</p>
    {/if}
  </div>
{/if}
