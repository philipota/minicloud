<script lang="ts">
  import ScreenHeader from "../components/ScreenHeader.svelte";
  import Tabs from "../components/Tabs.svelte";
  import Drawer from "../components/Drawer.svelte";
  import Pagination from "../components/Pagination.svelte";
  import ErrorState from "../components/ErrorState.svelte";
  import ServiceAccessPanel from "../components/ServiceAccessPanel.svelte";
  import { sharedServiceForResource } from "../serviceAccess";
  let { ctrl }: { ctrl: any } = $props();
  const app = $derived(ctrl.app);
  const actions = $derived(ctrl.actions);
  const canAction = $derived(actions.can("resourcesAction"));
  const canDelete = $derived(actions.can("resourcesDelete"));
  const canWrite = $derived(actions.can("resourcesWrite"));
  const canReveal = $derived(actions.can("secretsReveal"));
  const canCredentials = $derived(canAction || canReveal);
  let credentialUser = $state("app");
  let credentialTtl = $state(3600);
  let actionOpen = $state(false);
  let actionName = $state("");
  let actionParams = $state("{}");
  let actionError = $state("");

  const r = $derived(app.selectedResource);
  const resourceServiceId = $derived(sharedServiceForResource(r));
  const tabs = [
    { id: "overview", label: "Vue d'ensemble" },
    { id: "actions", label: "Actions" },
    { id: "secrets", label: "Secrets" },
    { id: "credentials", label: "Credentials DB" },
    { id: "identity", label: "Accès & identité" },
    { id: "activity", label: "Activité" },
  ];
  const service = $derived((app.catalog || []).find((rt: any) => rt.provider === r?.provider && rt.kind === r?.type));
  const resourceActions = $derived(service?.actions || []);
  const secretNames = $derived(Object.keys(r?.secretRefs || {}));
  function stateClass() {
    const s = String(r?.status?.provisioningState || "").toLowerCase();
    return s === "succeeded" ? "ok" : s === "failed" ? "danger" : "warn";
  }
  function openAction(name = "") {
    actionName = name || (typeof resourceActions[0] === "string" ? resourceActions[0] : resourceActions[0]?.name || "");
    actionParams = "{}";
    actionError = "";
    actionOpen = true;
  }
  function actionList() {
    return (resourceActions || []).map((a: any) => typeof a === "string" ? a : a.name).filter(Boolean);
  }
  async function issueCredential() {
    if (!r || !credentialUser.trim()) return;
    await actions.issueDatabaseCredential(r, credentialUser, Number(credentialTtl) || 3600);
  }
  function leaseStatusClass(status: string) {
    const s = String(status || "").toLowerCase();
    if (s === "active") return "ok";
    if (s === "revoked") return "danger";
    return "warn";
  }
  function formatLeaseDate(value: string) {
    if (!value) return "—";
    const date = new Date(value);
    return Number.isNaN(date.getTime()) ? value : date.toLocaleString("fr-FR");
  }
  async function runAction() {
    actionError = "";
    let parsed: any = null;
    try {
      parsed = actionParams.trim() ? JSON.parse(actionParams) : null;
    } catch { actionError = "JSON invalide"; return; }
    const ok = await actions.resourceAction(r, actionName, parsed);
    if (ok) actionOpen = false;
  }
</script>

<div class="crumbs">
  <button class="crumb" onclick={() => actions.navigate("/resources")}>Accueil</button><span aria-hidden="true">/</span><span>Ressources</span><span aria-hidden="true">/</span><span>{r?.name || app.route.uid}</span>
</div>
{#if app.resourceLoading && !r}
  <div class="panel panel-pad">Chargement de la ressource…</div>
{:else if !r && app.errorStatus === 403}
  <ErrorState message={`Accès refusé (403) : ${app.error}`} onretry={() => actions.loadResourceDetail(app.route.uid)} />
{:else if !r && app.error}
  <ErrorState message={app.error} onretry={() => actions.loadResourceDetail(app.route.uid)} />
{:else if !r}
  <div class="empty"><p><strong>Ressource introuvable.</strong></p><button class="btn" onclick={() => actions.navigate("/resources")}>Retour aux ressources</button></div>
{:else}
  <ScreenHeader eyebrow={`${r.provider}/${r.type}`} title={r.name} description={`${service?.name || r.provider} · ${r.project} / ${r.resourceGroup}`} actionLabel={canAction ? "Exécuter une action" : ""} onaction={canAction ? () => openAction() : undefined}>
    <span class={`tag ${stateClass()}`}>{r.status?.provisioningState || "Pending"}</span>
    <details class="detail-menu">
      <summary class="btn btn-sm" aria-label="Actions secondaires">Plus</summary>
      <div class="menu-panel" role="menu">
        <button class="btn btn-sm" role="menuitem" onclick={() => actions.downloadTerraform(actions.resourcePath(r) + "/terraform", `minicloud-${r.name}.tf`)}>Télécharger Terraform</button>
        {#if canDelete}<button class="btn btn-danger btn-sm" role="menuitem" onclick={() => actions.confirmDeleteResource(r)}>Supprimer la ressource</button>{/if}
      </div>
    </details>
  </ScreenHeader>

  {#if app.identityNotice && app.identityNotice.principalId}
    <div class="alert alert-ok small" role="status" style="margin-bottom:1rem">
      <strong>Identité managée système</strong> · principalId <code class="mono">{app.identityNotice.principalId}</code> · clientId <code class="mono">{app.identityNotice.clientId}</code>
      <div>Aucun secret utilisateur : un sidecar du pod fournit le jeton au conteneur applicatif via <code class="mono">{app.identityNotice.tokenEndpoint || "http://127.0.0.1:42690"}</code>.</div>
    </div>
  {/if}

  {#if resourceServiceId}
    <ServiceAccessPanel {ctrl} service={resourceServiceId} />
  {/if}

  <Tabs {tabs} active={app.resourceTab} onselect={(id) => actions.setResourceTab(id)} />

  {#if app.resourceTab === "overview"}
    <div class="grid cols-2">
      <section class="panel panel-pad">
        <h2>Informations</h2>
        <dl class="kv">
          <dt>UID</dt><dd class="mono inline-code">{r.uid}</dd>
          <dt>Identifiant</dt><dd class="mono inline-code">{r.id}</dd>
          <dt>Projet</dt><dd>{r.project}</dd>
          <dt>Groupe</dt><dd>{r.resourceGroup}</dd>
          <dt>Plan</dt><dd>{r.plan || "—"}</dd>
          <dt>Emplacement</dt><dd>{r.location || "—"}</dd>
          <dt>Génération</dt><dd>{r.generation ?? "—"}</dd>
          {#if r.tags}<dt>Tags</dt><dd>{Object.entries(r.tags).map(([k, v]) => `${k}=${v}`).join(", ")}</dd>{/if}
        </dl>
      </section>
      <section class="panel panel-pad">
        <h2>État et sorties</h2>
        {#if r.status?.conditions?.length}
          {#each r.status.conditions as c}<div class="condition"><strong>{c.type}</strong> · {c.status} · <span class="muted">{c.message || c.reason}</span></div>{/each}
        {:else}<p class="muted small">Aucune condition signalée.</p>{/if}
        {#if r.outputs}<pre class="log" style="margin-top:.75rem">{JSON.stringify(r.outputs, null, 2)}</pre>{/if}
      </section>
    </div>
  {:else if app.resourceTab === "actions"}
    <section class="panel panel-pad">
      <div class="section-head"><h2>Actions disponibles</h2>{#if canAction}<button class="btn btn-primary btn-sm" onclick={() => openAction()}>Exécuter une action</button>{/if}</div>
      {#if !actionList().length}<div class="empty">Aucune action déclarée pour ce type de ressource.</div>
      {:else}
        <div class="stack">
          {#each actionList() as action}
            <div class="row" style="justify-content:space-between;border-bottom:1px solid var(--border);padding-bottom:8px">
              <span class="mono small">{action}</span>
              {#if canAction}<button class="btn btn-sm" onclick={() => openAction(action)}>Configurer</button>{/if}
            </div>
          {/each}
        </div>
      {/if}
    </section>
  {:else if app.resourceTab === "secrets"}
    <section class="panel panel-pad">
      <h2>Secrets</h2>
      {#if !secretNames.length}<div class="empty">Aucun secret référencé pour cette ressource.</div>
      {:else}
        <div class="stack">
          {#each secretNames as secret}
            <div class="row" style="justify-content:space-between;border-bottom:1px solid var(--border);padding-bottom:8px">
              <div><strong class="mono">{secret}</strong>{#if app.reveal[r.uid + ":" + secret] !== undefined}<div class="row" style="margin-top:6px"><code class="mono inline-code">{app.reveal[r.uid + ":" + secret]}</code><button class="btn btn-sm" onclick={() => actions.hideSecret(r.uid + ":" + secret)}>Masquer</button></div>{/if}</div>
              <div class="actions-row">
                {#if canReveal}<button class="btn btn-sm" onclick={() => actions.revealSecret(r, secret)}>Révéler</button>{/if}
                {#if canAction}<button class="btn btn-sm" onclick={() => actions.askConfirm("Rotationner le secret", `Rotationner le secret ${secret} pour ${r.name} ? L'ancienne valeur ne sera plus valide.`, () => actions.rotateSecret(r, secret), "Rotationner")}>Rotation</button>{/if}
              </div>
            </div>
          {/each}
        </div>
      {/if}
    </section>
  {:else if app.resourceTab === "credentials"}
    <section class="panel panel-pad">
      <div class="section-head">
        <div><h2>Credentials DB courts</h2><p class="small muted">Leases émis pour cette ressource ; le mot de passe n'est jamais relu après l'émission.</p></div>
        <button class="btn btn-sm" onclick={() => actions.loadResourceCredentials(r)}>Actualiser</button>
      </div>
      {#if canCredentials}
        <div class="panel panel-pad" style="margin-bottom:1rem">
          <p class="eyebrow">Émission</p>
          <div class="grid cols-2">
            <div class="field">
              <label for="credential-user">Utilisateur base de données</label>
              <input id="credential-user" class="input mono" bind:value={credentialUser} placeholder="app" />
            </div>
            <div class="field">
              <label for="credential-ttl">Durée de vie (secondes)</label>
              <input id="credential-ttl" class="input" type="number" min="30" max="86400" bind:value={credentialTtl} />
            </div>
          </div>
          <button class="btn btn-primary" disabled={app.busy || !credentialUser.trim()} onclick={issueCredential}>Émettre un credential court</button>
          {#if app.issuedCredential}
            <div class="alert alert-ok" role="status" style="margin-top:.75rem">
              <strong>Credential émis</strong> · lease <code class="mono">{app.issuedCredential.lease?.uid}</code> · utilisateur <code class="mono">{app.issuedCredential.lease?.username}</code>
              <div class="row" style="margin-top:.5rem;justify-content:space-between;align-items:center">
                <code class="mono inline-code break">{app.issuedCredential.password}</code>
                <button class="btn btn-sm" onclick={() => actions.copy(app.issuedCredential.password, "Mot de passe")}>Copier</button>
              </div>
              <div class="small muted">Ce mot de passe n'est affiché qu'une seule fois et n'est pas conservé par le portail.</div>
            </div>
          {/if}
          <p class="small muted" style="margin-top:.5rem">Permission requise : <code>credentials/issue</code> sur la ressource. Le serveur applique le mot de passe au moteur SQL et le contrôleur nettoie les leases expirés.</p>
        </div>
      {:else}
        <div class="alert" style="margin-bottom:1rem">La permission <code>credentials/issue</code> est requise pour émettre ou révoquer un credential.</div>
      {/if}
      {#if !app.resourceCredentials?.length}
        <div class="empty">Aucun lease de credential pour cette ressource.</div>
      {:else}
        <div class="table-wrap"><table class="table">
          <thead><tr><th>Lease</th><th>Utilisateur</th><th>Statut</th><th>Expire</th><th>Créé</th><th></th></tr></thead>
          <tbody>
            {#each app.resourceCredentials as lease}
              <tr>
                <td class="mono small">{lease.uid}</td>
                <td class="mono small">{lease.username}</td>
                <td><span class={`tag ${leaseStatusClass(lease.status)}`}>{lease.status || "inconnu"}</span></td>
                <td class="small muted">{formatLeaseDate(lease.expiresAt)}</td>
                <td class="small muted">{formatLeaseDate(lease.createdAt)}</td>
                <td>
                  {#if canCredentials && lease.status === "active"}
                    <button class="btn btn-danger btn-sm" onclick={() => actions.confirmRevokeDatabaseCredential(r, lease)}>Révoquer</button>
                  {/if}
                </td>
              </tr>
            {/each}
          </tbody>
        </table></div>
      {/if}
    </section>
  {:else if app.resourceTab === "identity"}
    <section class="panel panel-pad">
      <h2>Accès & identité</h2>
      {#if app.resourceIdentity}
        <dl class="kv">
          <dt>Principal ID</dt><dd class="mono inline-code">{app.resourceIdentity.principalId}</dd>
          <dt>Client ID</dt><dd class="mono inline-code">{app.resourceIdentity.clientId}</dd>
          <dt>Type</dt><dd>{app.resourceIdentity.type || "SystemAssigned"}</dd>
          <dt>Ressource</dt><dd>{r.resourceGroup} / {r.name}</dd>
        </dl>
        {#if canDelete}<div class="row" style="margin-top:1rem"><button class="btn btn-danger btn-sm" onclick={() => actions.confirmDisableResourceIdentity(r)}>Désactiver l'identité</button></div>{/if}
      {:else}
        <p class="muted small">Aucune identité managée n'est associée à cette ressource.</p>
        {#if canWrite}<button class="btn btn-primary" onclick={() => actions.enableResourceIdentity(r)} disabled={app.busy}>Activer l'identité managée système</button>{/if}
      {/if}
    </section>
  {:else if app.resourceTab === "activity"}
    <section class="panel panel-pad">
      <div class="section-head"><h2>Activité</h2><button class="btn btn-sm" onclick={() => actions.loadResourceActivity(r.uid)}>Actualiser</button></div>
      {#if app.activityLoading}<p class="muted">Chargement…</p>{/if}
      <h3>Opérations</h3>
      {#if !app.resourceActivity.operations?.length}<div class="empty">Aucune opération.</div>
      {:else}<div class="table-wrap"><table class="table"><thead><tr><th>Type</th><th>Statut</th><th>Erreur</th></tr></thead><tbody>{#each app.resourceActivity.operations as op}<tr><td class="mono small">{op.kind}</td><td><span class="tag">{op.status}</span></td><td class="small">{op.error || "—"}</td></tr>{/each}</tbody></table></div>{/if}
      <Pagination page={1} pageSize={app.resourceActivityPages?.operations?.limit ?? 25} total={app.resourceActivityPages?.operations?.total ?? app.resourceActivity.operations?.length ?? 0} hasMore={!!app.resourceActivityPages?.operations?.hasMore} loading={app.activityLoading} label="opérations" onloadmore={() => actions.loadMoreResourceActivity("operations")} />
      <h3 style="margin-top:1rem">Audit</h3>
      {#if !app.resourceActivity.audit?.length}<div class="empty">Aucun événement d'audit.</div>
      {:else}<div class="table-wrap"><table class="table"><thead><tr><th>Action</th><th>Résultat</th><th>Date</th></tr></thead><tbody>{#each app.resourceActivity.audit as ev}<tr><td class="mono small">{ev.action}</td><td><span class="tag">{ev.result}</span></td><td class="small">{ev.createdAt ? new Date(ev.createdAt).toLocaleString("fr-FR") : "—"}</td></tr>{/each}</tbody></table></div>{/if}
      <Pagination page={1} pageSize={app.resourceActivityPages?.audit?.limit ?? 25} total={app.resourceActivityPages?.audit?.total ?? app.resourceActivity.audit?.length ?? 0} hasMore={!!app.resourceActivityPages?.audit?.hasMore} loading={app.activityLoading} label="événements" onloadmore={() => actions.loadMoreResourceActivity("audit")} />
    </section>
  {/if}
{/if}

<Drawer open={actionOpen} title={`Exécuter une action · ${r?.name || ""}`} onclose={() => (actionOpen = false)}>
  <div class="field">
    <label for="action-name">Action</label>
    <select id="action-name" class="input" bind:value={actionName}>
      {#each actionList() as action}<option value={action}>{action}</option>{/each}
    </select>
  </div>
  <div class="field">
    <label for="action-params">Paramètres JSON</label>
    <textarea id="action-params" class="input mono" style="min-height:140px" bind:value={actionParams} spellcheck="false"></textarea>
  </div>
  {#if actionError}<div class="alert alert-error" role="alert">{actionError}</div>{/if}
  <div class="row">{#if canAction}<button class="btn btn-primary" onclick={runAction} disabled={app.busy || !actionName}>Exécuter</button>{/if}<button class="btn" onclick={() => (actionOpen = false)}>Annuler</button></div>
</Drawer>
