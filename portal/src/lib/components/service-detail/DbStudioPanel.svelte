<script lang="ts">
  import CopyValue from "../CopyValue.svelte";
  import QrButton from "../QrButton.svelte";
  import ServiceGuide from "../ServiceGuide.svelte";
  import { serviceAccessLabel } from "../../serviceAccess";
  import { resolvePublicUrl } from "../../urlSafety";
  let { ctrl, service }: { ctrl: any; service: any } = $props();
  const app = $derived(ctrl.app);
  const selectedAccess = $derived((app.sharedAccess || []).find((a: any) => a.serviceId === service?.id));
  const dbstudioUrl = $derived(resolvePublicUrl(app.dbstudio?.effectiveUrl || service.endpoints?.[0] || "", app.publicOrigin));
</script>

{#if service?.id === "dbstudio"}
  <div class="panel panel-pad" style="margin-top:1rem">
    <div class="section-head">
      <div><p class="eyebrow">Base de données</p><h3>MiniCloud Database Studio</h3></div>
      <span class={`tag ${app.dbstudio?.status?.state === "ok" ? "ok" : "warn"}`}>{app.dbstudio?.status?.state || "non configuré"}</span>
    </div>
    <p class="small muted">LibreDB Studio déployé par MiniCloud en mode gouvernance : connexions en lecture seule dérivées des droits RBAC, credentials scellés côté serveur.</p>
    <dl class="kv">
      <dt>URL publique</dt>
      <dd>
        {#if dbstudioUrl}
          <div class="guide-connection">
            <CopyValue value={dbstudioUrl} label="URL Database Studio" />
            <QrButton value={dbstudioUrl} label="URL Database Studio" />
          </div>
        {:else}
          <span class="small muted">—</span>
        {/if}
      </dd>
      <dt>Gouvernance</dt><dd>{app.dbstudio?.config?.governanceSchema || "bridge"}</dd>
      <dt>Statut</dt><dd>{app.dbstudio?.status?.message || (app.dbstudio?.config?.enabled ? "configuré" : "désactivé")}</dd>
      <dt>Canari</dt><dd>{app.dbstudio?.status?.canaryOk ? "OK" : "non vérifié"}</dd>
    </dl>
    {#if selectedAccess?.canUse && app.dbstudio?.config?.enabled && dbstudioUrl}
      <div class="row" style="margin-top:.75rem">
        <a class="btn btn-primary" href={dbstudioUrl} target="_blank" rel="noopener noreferrer">{serviceAccessLabel("dbstudio")}</a>
      </div>
      {#if app.dbstudioConnections?.length}
        <div class="table-wrap" style="margin-top:.75rem">
          <table class="table">
            <thead><tr><th>Base</th><th>Ressource</th><th>Moteur</th><th>Groupe</th><th>Accès</th></tr></thead>
            <tbody>
              {#each app.dbstudioConnections as connection}
                <tr>
                  <td><strong>{connection.name}</strong><div class="small muted mono">{connection.database}</div></td>
                  <td class="small">{connection.project || "—"} / {connection.resourceGroup || "—"} / {connection.resource || "—"}</td>
                  <td><span class="tag">{connection.engine}</span></td>
                  <td class="small muted">{connection.group || "—"}</td>
                  <td><span class="tag ok">Lecture seule</span></td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      {:else}
        <p class="small muted" style="margin-top:.5rem">Aucune base SQL autorisée pour votre compte.</p>
      {/if}
    {:else if !selectedAccess?.canUse}
      <p class="small muted" style="margin-top:.75rem">Permission <code>shared/dbstudio/use</code> requise.</p>
    {/if}
    <ServiceGuide serviceId="dbstudio" context={{ endpoint: dbstudioUrl, publicOrigin: app.publicOrigin || "" }} />
  </div>
{/if}
