<script lang="ts">
  import CopyValue from "../CopyValue.svelte";
  import QrButton from "../QrButton.svelte";
  import ServiceGuide from "../ServiceGuide.svelte";
  import { serviceAccessAllowed, serviceAccessTarget } from "../../serviceAccess";
  import { resolvePublicUrl } from "../../urlSafety";
  let { ctrl, service, endpoint = "" }: { ctrl: any; service: any; endpoint?: string } = $props();
  const app = $derived(ctrl.app);
  const selectedAccess = $derived((app.sharedAccess || []).find((a: any) => a.serviceId === service?.id));
  const allowed = $derived(serviceAccessAllowed(selectedAccess));
  const target = $derived(serviceAccessTarget({ ...(service || {}), endpoints: endpoint ? [endpoint] : service?.endpoints }, app));
  const gitUrl = $derived(target.kind === "link" ? resolvePublicUrl(target.href || "", app.publicOrigin) : resolvePublicUrl(endpoint || service?.endpoints?.[0] || "", app.publicOrigin));
</script>

{#if service?.id === "git"}
  <div class="panel panel-pad" style="margin-top:1rem">
    <div class="section-head">
      <div><p class="eyebrow">MiniCloud Git</p><h3>Forgejo SaaS</h3></div>
      <span class={`tag ${allowed ? "ok" : "warn"}`}>{allowed ? "Accès autorisé" : "Permission requise"}</span>
    </div>
    <p class="small muted">Les comptes, groupes effectifs et rôles Git sont synchronisés depuis MiniCloud Identity par le job <code>directory-sync-shared</code>.</p>
    {#if allowed && target.kind === "link"}
      <div class="row">
        <a class="btn btn-primary" href={target.href} target="_blank" rel="noopener noreferrer">{target.label}</a>
      </div>
      {#if gitUrl}
        <div class="guide-connection mt-1">
          <CopyValue value={gitUrl} label="Lien MiniCloud Git" />
          <QrButton value={gitUrl} label="Lien MiniCloud Git" />
        </div>
      {/if}
    {:else if !allowed}
      <p class="small muted">Permission <code>shared/git/use</code> requise.</p>
    {/if}
    <ServiceGuide serviceId="git" context={{ endpoint: gitUrl, publicOrigin: app.publicOrigin || "" }} />
  </div>
{/if}
