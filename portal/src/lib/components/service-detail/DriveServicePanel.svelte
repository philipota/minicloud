<script lang="ts">
  import { serviceAccessAllowed, serviceAccessTarget } from "../../serviceAccess";
  let { ctrl, service }: { ctrl: any; service: any } = $props();
  const app = $derived(ctrl.app);
  const selectedAccess = $derived((app.sharedAccess || []).find((a: any) => a.serviceId === service?.id));
  const allowed = $derived(serviceAccessAllowed(selectedAccess));
  const target = $derived(serviceAccessTarget(service || {}, app));
</script>

{#if service?.id === "drive"}
  <div class="panel panel-pad" style="margin-top:1rem">
    <div class="section-head">
      <div><p class="eyebrow">MiniCloud Drive</p><h3>Fichiers partagés</h3></div>
      <span class={`tag ${allowed ? "ok" : "warn"}`}>{allowed ? "Accès autorisé" : "Permission requise"}</span>
    </div>
    <p class="small muted">MiniCloud Drive (service de fichiers partagé, endpoint drive.*) : l'accès et les comptes sont gérés depuis MiniCloud Identity et synchronisés par le registre automatique.</p>
    {#if allowed && target.kind === "link"}
      <div class="row">
        <a class="btn btn-primary" href={target.href} target="_blank" rel="noopener noreferrer">{target.label}</a>
      </div>
      <div class="mono small muted break mt-1">{target.href}</div>
    {:else if allowed}
      <span class="small muted">{target.label}</span>
    {:else}
      <p class="small muted">Permission <code>shared/drive/use</code> requise.</p>
    {/if}
  </div>
{/if}
