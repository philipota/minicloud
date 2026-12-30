<script lang="ts">
  let { ctrl, service }: { ctrl: any; service: any } = $props();
  const app = $derived(ctrl.app);
  const actions = $derived(ctrl.actions);
  const selectedId = $derived(service?.id || "");
  const selectedConfig = $derived((app.sharedConfigs && selectedId ? app.sharedConfigs[selectedId] : null) || null);
  let configEnabled = $state(true);
  let configAutoProvision = $state(true);
  let configMaxParticipants = $state(0);
  let configDefaultQuota = $state(0);
  let configEndpoint = $state("");
  $effect(() => {
    const cfg = selectedConfig;
    if (!cfg) return;
    configEnabled = cfg.enabled ?? true;
    configAutoProvision = cfg.autoProvision ?? true;
    configMaxParticipants = cfg.maxParticipants ?? 0;
    configDefaultQuota = cfg.defaultQuota ?? 0;
    configEndpoint = cfg.endpoint || "";
  });
  async function saveConfig() {
    if (!selectedId) return;
    const payload: Record<string, any> = {
      enabled: configEnabled,
      autoProvision: configAutoProvision,
      maxParticipants: Number(configMaxParticipants) || 0,
      defaultQuota: Number(configDefaultQuota) || 0,
    };
    if (configEndpoint.trim()) payload.endpoint = configEndpoint.trim();
    await actions.saveSharedServiceConfig(selectedId, payload);
  }
</script>

{#if service}
  <div class="panel panel-pad" style="margin-top:1rem">
    <div class="section-head">
      <div><p class="eyebrow">Configuration persistée</p><h3>Paramètres {service.name || selectedId}</h3></div>
      {#if selectedConfig}<span class="tag">v{selectedConfig.version ?? 0}</span>{/if}
    </div>
    {#if !selectedConfig}
      <div class="empty">Configuration indisponible (permission settings/read requise).</div>
    {:else}
      <div class="grid cols-2">
        <label class="row" style="gap:6px"><input type="checkbox" bind:checked={configEnabled} /> Activer le service</label>
        <label class="row" style="gap:6px"><input type="checkbox" bind:checked={configAutoProvision} /> Provisionnement automatique</label>
        <div class="field"><label for="cfg-max">Participants max (Meet)</label><input id="cfg-max" class="input" type="number" min="0" bind:value={configMaxParticipants} /></div>
        <div class="field"><label for="cfg-quota">Quota par défaut</label><input id="cfg-quota" class="input" type="number" min="0" bind:value={configDefaultQuota} /></div>
      </div>
      <div class="field"><label for="cfg-endpoint">Endpoint public personnalisé (optionnel)</label><input id="cfg-endpoint" class="input mono" bind:value={configEndpoint} placeholder={service.autoEndpoint || service.endpoints?.[0] || "https://…"} /></div>
      <p class="small muted">Laisser vide pour utiliser le mapping automatique ({service.autoEndpoint || service.endpoints?.[0] || "—"}) ; si une URL personnalisée est fournie, les URLs alternatives restent listées dans l'inspecteur.</p>
      <div class="row">
        <button class="btn btn-primary" disabled={app.busy} onclick={saveConfig}>Enregistrer la configuration</button>
        <button class="btn" disabled={app.busy} onclick={() => actions.resyncSharedService(selectedId)}>Resynchroniser les comptes</button>
        <button class="btn" disabled={app.busy} onclick={() => actions.resyncSharedService("all")}>Resynchroniser tous</button>
      </div>
      <dl class="kv" style="margin-top:.5rem">
        <dt>Adaptateur backend</dt><dd>{selectedConfig.adapterConfigured ? "configuré" : "non configuré"}</dd>
        <dt>Runtime</dt><dd>{selectedConfig.runtimeConfigured ? "configuré" : "non configuré"}</dd>
        {#if app.resyncResult}<dt>Dernier resync</dt><dd class="small">{app.resyncResult.status || "—"} · {app.resyncResult.synced ?? 0} synchronisé(s) · {app.resyncResult.failed ?? 0} échec(s)</dd>{/if}
      </dl>
      <p class="small muted">Les champs de configuration sensibles (secrets, jetons, clés privées) sont refusés par le serveur. La suppression Terraform d'une configuration ne l'efface pas côté backend (aucune route DELETE) ; seule une mise à jour la modifie.</p>
    {/if}
  </div>
{/if}
