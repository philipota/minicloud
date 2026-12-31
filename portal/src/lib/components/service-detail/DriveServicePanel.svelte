<script lang="ts">
  import CopyValue from "../CopyValue.svelte";
  import QrButton from "../QrButton.svelte";
  import ServiceGuide from "../ServiceGuide.svelte";
  import { serviceAccessAllowed, serviceAccessTarget } from "../../serviceAccess";
  import { resolvePublicUrl } from "../../urlSafety";
  let { ctrl, service }: { ctrl: any; service: any } = $props();
  const app = $derived(ctrl.app);
  const selectedAccess = $derived((app.sharedAccess || []).find((a: any) => a.serviceId === service?.id));
  const allowed = $derived(serviceAccessAllowed(selectedAccess));
  const target = $derived(serviceAccessTarget(service || {}, app));
  const driveUrl = $derived(target.kind === "link" ? resolvePublicUrl(target.href || "", app.publicOrigin) : resolvePublicUrl(service?.endpoints?.[0] || "", app.publicOrigin));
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
      {#if driveUrl}
        <div class="guide-connection mt-1">
          <CopyValue value={driveUrl} label="Lien MiniCloud Drive" />
          <QrButton value={driveUrl} label="Lien MiniCloud Drive" />
        </div>
      {/if}
    {:else if allowed}
      <span class="small muted">{target.label}</span>
    {:else}
      <p class="small muted">Permission <code>shared/drive/use</code> requise.</p>
    {/if}
    <ServiceGuide serviceId="drive" context={{ endpoint: driveUrl, publicOrigin: app.publicOrigin || "" }} />
  </div>
{/if}
