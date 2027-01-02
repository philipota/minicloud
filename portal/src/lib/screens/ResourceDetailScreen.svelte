<script lang="ts">
  import PageHeader from "../components/PageHeader.svelte";
  import SectionTabs from "../components/SectionTabs.svelte";
  import Drawer from "../components/Drawer.svelte";
  import Pagination from "../components/Pagination.svelte";
  import ErrorState from "../components/ErrorState.svelte";
  import LoadingState from "../components/LoadingState.svelte";
  import StatusTag from "../components/StatusTag.svelte";
  import ServiceAccessPanel from "../components/ServiceAccessPanel.svelte";
  import SecretReveal from "../components/SecretReveal.svelte";
  import VaultScreen from "./VaultScreen.svelte";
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
  let secretName = $state("");
  let secretValue = $state("");

  const r = $derived(app.selectedResource);
  const resourceServiceId = $derived(sharedServiceForResource(r));
  const isKeyVault = $derived(r?.provider === "security" && r?.type === "keyvault");
  const tabs = $derived([
    { id: "overview", label: "Vue d'ensemble", path: "overview" },
    { id: "actions", label: "Actions", path: "actions" },
    { id: "secrets", label: isKeyVault ? "Coffres & clés" : "Secrets", path: "secrets" },
    { id: "credentials", label: "Credentials DB", path: "credentials" },
    { id: "identity", label: "Accès & identité", path: "identity" },
    { id: "activity", label: "Activité", path: "activity" },
  ]);
  const service = $derived((app.catalog || []).find((rt: any) => rt.provider === r?.provider && rt.kind === r?.type));
  const resourceActions = $derived(service?.actions || []);
  const secretNames = $derived(Object.keys(r?.secretRefs || {}));
  const isKeyVaultSecretAction = $derived(r?.provider === "security" && r?.type === "keyvault" && (actionName === "put-secret" || actionName === "rotate-secret"));
  function openAction(name = "") {
    actionName = name || (typeof resourceActions[0] === "string" ? resourceActions[0] : resourceActions[0]?.name || "");
    actionParams = "{}";
    actionError = "";
    secretName = "";
    secretValue = "";
    actionOpen = true;
  }
  function closeAction() {
    actionOpen = false;
    actionName = "";
    actionParams = "{}";
    actionError = "";
    secretName = "";
    secretValue = "";
  }
  function actionList() {
    return (resourceActions || []).map((a: any) => typeof a === "string" ? a : a.name).filter(Boolean);
  }
  async function checkRelease() {
    if (!r) return;
    await actions.resourceAction(r, "check-release", {});
  }
  async function issueCredential() {
    if (!r || !credentialUser.trim()) return;
    await actions.issueDatabaseCredential(r, credentialUser, Number(credentialTtl) || 3600);
  }
  function formatLeaseDate(value: string) {
    if (!value) return "—";
    const date = new Date(value);
    return Number.isNaN(date.getTime()) ? value : date.toLocaleString("fr-FR");
  }
  async function runAction() {
    actionError = "";
    let parsed: any = null;
    if (isKeyVaultSecretAction) {
      parsed = { name: secretName.trim(), value: secretValue };
      if (!parsed.name || !parsed.value) { actionError = "Nom et valeur requis"; return; }
    } else {
      try {
        parsed = actionParams.trim() ? JSON.parse(actionParams) : null;
      } catch { actionError = "JSON invalide"; return; }
    }
    const ok = await actions.resourceAction(r, actionName, parsed);
    if (ok) closeAction();
  }
</script>

<div class="crumbs">
  <button class="crumb" onclick={() => actions.navigate("/resources")}>Ressources</button><span aria-hidden="true">/</span><span>{r?.name || app.route.uid}</span>
</div>
{#if app.resourceLoading && !r}
  <div class="panel panel-pad"><LoadingState label="Chargement de la ressource…" /></div>
{:else if !r && app.errorStatus === 403}
  <ErrorState message={`Accès refusé (403) : ${app.error}`} onretry={() => actions.loadResourceDetail(app.route.uid)} />
{:else if !r && app.error}
  <ErrorState message={app.error} onretry={() => actions.loadResourceDetail(app.route.uid)} />
{:else if !r}
  <div class="empty"><p><strong>Ressource introuvable.</strong></p><button class="btn" onclick={() => actions.navigate("/resources")}>Retour aux ressources</button></div>
{:else}
  <PageHeader eyebrow={`${r.provider}/${r.type}`} title={r.name} description={`${service?.name || r.provider} · ${r.project} / ${r.resourceGroup}`} actionLabel={canAction ? "Exécuter une action" : ""} onaction={canAction ? () => openAction() : undefined}>
    <StatusTag status={r.status?.provisioningState || "pending"} label={r.status?.provisioningState || "Pending"} />
    <details class="detail-menu">
      <summary class="btn btn-sm" aria-label="Actions secondaires">Plus</summary>
      <div class="menu-panel" role="menu">
        {#if isKeyVault}<button class="btn btn-sm" role="menuitem" onclick={() => actions.navigate(`/vault/${encodeURIComponent(r.uid)}`)}>Ouvrir dans Coffres & clés</button>{/if}
        <button class="btn btn-sm" role="menuitem" onclick={() => actions.downloadTerraform(actions.resourcePath(r) + "/terraform", `minicloud-${r.name}.tf`)}>Télécharger Terraform</button>
        {#if canDelete}<button class="btn btn-danger btn-sm" role="menuitem" onclick={() => actions.confirmDeleteResource(r)}>Supprimer la ressource</button>{/if}
      </div>
    </details>
  </PageHeader>

  {#if app.identityNotice && app.identityNotice.principalId}
    <div class="alert alert-ok small mb-2" role="status">
      <strong>Identité managée système</strong> · principalId <code class="mono">{app.identityNotice.principalId}</code> · clientId <code class="mono">{app.identityNotice.clientId}</code>
      <div>Aucun secret utilisateur : un sidecar du pod fournit le jeton au conteneur applicatif via <code class="mono">{app.identityNotice.tokenEndpoint || "http://127.0.0.1:42690"}</code>.</div>
    </div>
  {/if}

  {#if resourceServiceId}
    <ServiceAccessPanel {ctrl} service={resourceServiceId} resource={r} />
  {/if}

  <SectionTabs items={tabs} active={app.resourceTab} onselect={(path) => actions.setResourceTab(path)} />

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
        {#if r.outputs}<pre class="log mt-1">{JSON.stringify(r.outputs, null, 2)}</pre>{/if}
      </section>
    </div>
  {:else if app.resourceTab === "actions"}
    <section class="panel panel-pad">
      <div class="section-head"><h2>Actions disponibles</h2><div class="row">
        {#if canAction && actionList().includes("check-release")}<button class="btn btn-sm" onclick={checkRelease} disabled={app.busy}>Vérifier la release</button>{/if}
        {#if canAction}<button class="btn btn-primary btn-sm" onclick={() => openAction()}>Exécuter une action</button>{/if}
      </div></div>
      {#if !actionList().length}<div class="empty">Aucune action déclarée pour ce type de ressource.</div>
      {:else}
        <div class="stack">
          {#each actionList() as action}
            <div class="row justify-between list-row">
              <span class="mono small break">{action}</span>
              {#if canAction}<button class="btn btn-sm" onclick={() => openAction(action)}>Configurer</button>{/if}
            </div>
          {/each}
        </div>
      {/if}
    </section>
  {:else if app.resourceTab === "secrets"}
    {#if isKeyVault}
      <VaultScreen {ctrl} vaultUid={r.uid} embedded />
    {:else}
      <section class="panel panel-pad">
        <h2>Secrets</h2>
        {#if !secretNames.length}<div class="empty">Aucun secret référencé pour cette ressource.</div>
        {:else}
          <div class="stack">
            {#each secretNames as secret}
              <div class="row justify-between list-row">
                <div class="min-w-0"><strong class="mono break">{secret}</strong>{#if app.reveal[r.uid + ":" + secret] !== undefined}<SecretReveal value={app.reveal[r.uid + ":" + secret]} onhide={() => actions.hideSecret(r.uid + ":" + secret)} />{/if}</div>
                <div class="actions-row">
                  {#if canReveal}<button class="btn btn-sm" onclick={() => actions.revealSecret(r, secret)}>Révéler</button>{/if}
                  {#if canAction}<button class="btn btn-sm" onclick={() => actions.askConfirm("Rotationner le secret", `Rotationner le secret ${secret} pour ${r.name} ? L'ancienne valeur ne sera plus valide.`, () => actions.rotateSecret(r, secret), "Rotationner")}>Rotation</button>{/if}
                </div>
              </div>
            {/each}
          </div>
        {/if}
      </section>
    {/if}
  {:else if app.resourceTab === "credentials"}
    <section class="panel panel-pad">
      <div class="section-head">
        <div><h2>Credentials DB courts</h2><p class="small muted">Leases émis pour cette ressource ; le mot de passe n'est jamais relu après l'émission.</p></div>
        <button class="btn btn-sm" onclick={() => actions.loadResourceCredentials(r)}>Actualiser</button>
      </div>
      {#if canCredentials}
        <div class="panel panel-pad mb-2">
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
            <div class="alert alert-ok mt-1" role="status">
              <strong>Credential émis</strong> · lease <code class="mono">{app.issuedCredential.lease?.uid}</code> · utilisateur <code class="mono">{app.issuedCredential.lease?.username}</code>
              <SecretReveal value={app.issuedCredential.password || ""} label="Mot de passe de la base de données" onhide={() => actions.clearIssuedCredential()} />
              <div class="small muted">Ce mot de passe n'est affiché qu'une seule fois et n'est pas conservé par le portail.</div>
            </div>
          {/if}
          <p class="small muted mt-1">Permission requise : <code>credentials/issue</code> sur la ressource. Le serveur applique le mot de passe au moteur SQL et le contrôleur nettoie les leases expirés.</p>
        </div>
      {:else}
        <div class="alert mb-2" role="note">La permission <code>credentials/issue</code> est requise pour émettre ou révoquer un credential.</div>
      {/if}
      {#if !app.resourceCredentials?.length}
        <div class="empty">Aucun lease de credential pour cette ressource.</div>
      {:else}
        <div class="table-wrap"><table class="table table-cards">
          <thead><tr><th>Lease</th><th>Utilisateur</th><th>Statut</th><th>Expire</th><th>Créé</th><th></th></tr></thead>
          <tbody>
            {#each app.resourceCredentials as lease}
              <tr>
                <td data-label="Lease" class="mono small break">{lease.uid}</td>
                <td data-label="Utilisateur" class="mono small break">{lease.username}</td>
                <td data-label="Statut"><StatusTag status={lease.status || ""} label={lease.status || "inconnu"} /></td>
                <td data-label="Expire" class="small muted">{formatLeaseDate(lease.expiresAt)}</td>
                <td data-label="Créé" class="small muted">{formatLeaseDate(lease.createdAt)}</td>
                <td data-label="">
                  {#if canCredentials && lease.status === "active"}
                    <div class="row justify-end"><button class="btn btn-danger btn-sm" onclick={() => actions.confirmRevokeDatabaseCredential(r, lease)}>Révoquer</button></div>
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
        {#if canDelete}<div class="row mt-2"><button class="btn btn-danger btn-sm" onclick={() => actions.confirmDisableResourceIdentity(r)}>Désactiver l'identité</button></div>{/if}
      {:else}
        <p class="muted small">Aucune identité managée n'est associée à cette ressource.</p>
        {#if canWrite}<button class="btn btn-primary" onclick={() => actions.enableResourceIdentity(r)} disabled={app.busy}>Activer l'identité managée système</button>{/if}
      {/if}
    </section>
  {:else if app.resourceTab === "activity"}
    <section class="panel panel-pad">
      <div class="section-head"><h2>Activité</h2><button class="btn btn-sm" onclick={() => actions.loadResourceActivity(r.uid)}>Actualiser</button></div>
      {#if app.activityLoading}<LoadingState label="Chargement…" compact />{/if}
      <h3>Opérations</h3>
      {#if !app.resourceActivity.operations?.length}<div class="empty">Aucune opération.</div>
      {:else}<div class="table-wrap"><table class="table table-cards"><thead><tr><th>Type</th><th>Statut</th><th>Erreur</th></tr></thead><tbody>{#each app.resourceActivity.operations as op}<tr><td data-label="Type" class="mono small break">{op.kind}</td><td data-label="Statut"><StatusTag status={op.status || ""} label={op.status || "—"} /></td><td data-label="Erreur" class="small break">{op.error || "—"}</td></tr>{/each}</tbody></table></div>{/if}
      <Pagination page={1} pageSize={app.resourceActivityPages?.operations?.limit ?? 25} total={app.resourceActivityPages?.operations?.total ?? app.resourceActivity.operations?.length ?? 0} hasMore={!!app.resourceActivityPages?.operations?.hasMore} loading={app.activityLoading} label="opérations" onloadmore={() => actions.loadMoreResourceActivity("operations")} />
      <h3 class="mt-2">Audit</h3>
      {#if !app.resourceActivity.audit?.length}<div class="empty">Aucun événement d'audit.</div>
      {:else}<div class="table-wrap"><table class="table table-cards"><thead><tr><th>Action</th><th>Résultat</th><th>Date</th></tr></thead><tbody>{#each app.resourceActivity.audit as ev}<tr><td data-label="Action" class="mono small break">{ev.action}</td><td data-label="Résultat"><StatusTag status={ev.result || ""} label={ev.result || "—"} /></td><td data-label="Date" class="small">{ev.createdAt ? new Date(ev.createdAt).toLocaleString("fr-FR") : "—"}</td></tr>{/each}</tbody></table></div>{/if}
      <Pagination page={1} pageSize={app.resourceActivityPages?.audit?.limit ?? 25} total={app.resourceActivityPages?.audit?.total ?? app.resourceActivity.audit?.length ?? 0} hasMore={!!app.resourceActivityPages?.audit?.hasMore} loading={app.activityLoading} label="événements" onloadmore={() => actions.loadMoreResourceActivity("audit")} />
    </section>
  {/if}
{/if}

<Drawer open={actionOpen} title={`Exécuter une action · ${r?.name || ""}`} onclose={closeAction}>
  <div class="field">
    <label for="action-name">Action</label>
    <select id="action-name" class="input" bind:value={actionName}>
      {#each actionList() as action}<option value={action}>{action}</option>{/each}
    </select>
  </div>
  {#if isKeyVaultSecretAction}
    <div class="field">
      <label for="action-secret-name">Nom du secret</label>
      <input id="action-secret-name" class="input mono" bind:value={secretName} autocomplete="off" placeholder="nom-du-secret" />
    </div>
    <div class="field">
      <label for="action-secret-value">Valeur du secret</label>
      <input id="action-secret-value" class="input mono" type="password" bind:value={secretValue} autocomplete="new-password" />
    </div>
  {:else}
    <div class="field">
      <label for="action-params">Paramètres JSON</label>
      <textarea id="action-params" class="input mono action-json" bind:value={actionParams} spellcheck="false"></textarea>
    </div>
  {/if}
  {#if actionError}<div class="alert alert-error" role="alert">{actionError}</div>{/if}
  <div class="row">{#if canAction}<button class="btn btn-primary" onclick={runAction} disabled={app.busy || !actionName}>Exécuter</button>{/if}<button class="btn" onclick={closeAction}>Annuler</button></div>
</Drawer>
