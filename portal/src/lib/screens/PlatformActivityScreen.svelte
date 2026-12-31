<script lang="ts">
  import Drawer from "../components/Drawer.svelte";
  import PageHeader from "../components/PageHeader.svelte";
  import SectionTabs from "../components/SectionTabs.svelte";
  import Tabs from "../components/Tabs.svelte";
  import Pagination from "../components/Pagination.svelte";
  import StatusTag from "../components/StatusTag.svelte";
  import LoadingState from "../components/LoadingState.svelte";
  import FilterSelect from "../components/FilterSelect.svelte";
  let { ctrl }: { ctrl: any } = $props();
  const app = $derived(ctrl.app);
  const actions = $derived(ctrl.actions);
  const canAction = $derived(actions.can("resourcesAction"));
  const projectOptions = $derived((app.projects || []).map((p: any) => ({ value: p.name, label: p.name, keywords: p.uid || "" })));
  let filter = $state("");
  const tabs = [{ id: "operations", label: "Opérations" }, { id: "audit", label: "Audit" }];
  const operations = $derived((app.activityOperations || []).filter((op: any) => !filter.trim() || `${op.kind} ${op.status} ${op.targetId || op.targetUid || ""}`.toLowerCase().includes(filter.trim().toLowerCase())));
  const audit = $derived((app.activityAudit || []).filter((ev: any) => !filter.trim() || `${ev.action} ${ev.result} ${ev.targetUid || ""}`.toLowerCase().includes(filter.trim().toLowerCase())));
  const selectedFailed = $derived(app.selectedOperation && String(app.selectedOperation.status).toLowerCase() === "failed");
</script>

<PageHeader eyebrow="Plateforme" title="Activité" description="Opérations et journal d'audit du projet sélectionné." actionLabel={canAction ? "Relancer l'opération en échec" : ""} onaction={canAction ? () => selectedFailed && actions.runFailedOperation(app.selectedOperation) : undefined} actionDisabled={!selectedFailed || app.busy} />

<SectionTabs items={[{"id": "platformServices", "label": "Services MiniCloud", "path": "/platform/services"}, {"id": "vpn", "label": "VPN", "path": "/vpn"}, {"id": "vault", "label": "Coffres & clés", "path": "/vault"}, {"id": "platformMessagingDNS", "label": "Messagerie & DNS", "path": "/platform/messaging-dns"}, {"id": "platformActivity", "label": "Activité", "path": "/platform/activity"}, {"id": "platformSettings", "label": "Réglages", "path": "/platform/settings"}]} active="platformActivity" onselect={(path) => actions.navigate(path)} />

<section class="panel panel-pad">
  <div class="row mb-2">
    <div class="field activity-project-field"><label for="activity-project">Projet</label><FilterSelect id="activity-project" ariaLabel="Projet" placeholder="Sélectionner un projet" value={app.activityProject} options={projectOptions} onchange={(next) => actions.setActivityProject(String(next))} /></div>
    <div class="field activity-filter-field"><label for="activity-filter">Filtrer</label><input id="activity-filter" class="input" placeholder="Type, statut, cible…" bind:value={filter} /></div>
  </div>
  {#if !app.projects?.length}<div class="empty">Aucun projet dans la souscription active.</div>
  {:else}
    <Tabs {tabs} active={app.activityTab} onselect={(id) => actions.setActivityTab(id)} />
    {#if app.activityLoading}<LoadingState label="Chargement de l'activité…" compact />{/if}
    {#if app.activityTab === "operations"}
      {#if !operations.length}<div class="empty">Aucune opération.</div>
      {:else}
        <div class="table-wrap"><table class="table table-cards">
          <thead><tr><th>Opération</th><th>Statut</th><th>Cible</th><th></th></tr></thead>
          <tbody>
            {#each operations as op}
              <tr class="clickable" onclick={() => actions.selectOperation(op)}>
                <td data-label="Opération" class="mono small">{op.kind}<div class="muted">{op.uid}</div></td>
                <td data-label="Statut"><StatusTag status={op.status || ""} label={op.status || "—"} /></td>
                <td data-label="Cible" class="mono small break">{op.targetId || op.targetUid || "—"}</td>
                <td data-label=""><div class="row justify-end"><button class="btn btn-sm" onclick={(e) => { e.stopPropagation(); actions.selectOperation(op); }}>Détails</button></div></td>
              </tr>
            {/each}
          </tbody>
        </table></div>
        <Pagination page={1} pageSize={app.activityOpsPage?.limit ?? 25} total={app.activityOpsPage?.total ?? operations.length} hasMore={!!app.activityOpsPage?.hasMore} loading={app.activityLoading} label="opérations" onloadmore={() => actions.loadMoreActivity("operations")} />
      {/if}
    {:else}
      {#if !audit.length}<div class="empty">Aucun événement d'audit.</div>
      {:else}
        <div class="table-wrap"><table class="table table-cards">
          <thead><tr><th>Action</th><th>Résultat</th><th>Cible</th></tr></thead>
          <tbody>
            {#each audit as ev}
              <tr><td data-label="Action" class="mono small break">{ev.action}</td><td data-label="Résultat"><StatusTag status={ev.result || ""} label={ev.result || "—"} /></td><td data-label="Cible" class="mono small break">{ev.targetUid || ev.targetKind || "—"}</td></tr>
            {/each}
          </tbody>
        </table></div>
        <Pagination page={1} pageSize={app.activityAuditPage?.limit ?? 25} total={app.activityAuditPage?.total ?? audit.length} hasMore={!!app.activityAuditPage?.hasMore} loading={app.activityLoading} label="événements" onloadmore={() => actions.loadMoreActivity("audit")} />
      {/if}
    {/if}
  {/if}
</section>

<Drawer open={!!app.selectedOperation} title={`Opération · ${app.selectedOperation?.kind || ""}`} onclose={() => actions.selectOperation(null)}>
  {#if app.selectedOperation}
    <dl class="kv">
      <dt>UID</dt><dd class="mono inline-code">{app.selectedOperation.uid}</dd>
      <dt>Statut</dt><dd><StatusTag status={app.selectedOperation.status || ""} label={app.selectedOperation.status || "—"} /></dd>
      <dt>Type</dt><dd>{app.selectedOperation.kind}</dd>
      <dt>Cible</dt><dd class="mono break">{app.selectedOperation.targetId || app.selectedOperation.targetUid || "—"}</dd>
      {#if app.selectedOperation.error}<dt>Erreur</dt><dd class="break">{app.selectedOperation.error}</dd>{/if}
    </dl>
    {#if selectedFailed && canAction}<div class="row"><button class="btn btn-primary" onclick={() => actions.runFailedOperation(app.selectedOperation)} disabled={app.busy}>Relancer l'opération</button></div>{/if}
  {/if}
</Drawer>
