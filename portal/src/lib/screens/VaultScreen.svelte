<script lang="ts">
  import PageHeader from "../components/PageHeader.svelte";
  import SectionTabs from "../components/SectionTabs.svelte";
  import Tabs from "../components/Tabs.svelte";
  import Drawer from "../components/Drawer.svelte";
  import Pagination from "../components/Pagination.svelte";
  import EmptyState from "../components/EmptyState.svelte";
  import LoadingState from "../components/LoadingState.svelte";
  import ErrorState from "../components/ErrorState.svelte";
  import StatusTag from "../components/StatusTag.svelte";
  import SecretReveal from "../components/SecretReveal.svelte";
  import CopyValue from "../components/CopyValue.svelte";
  import {
    keyVaultPermissions,
    vaultTypeLabel,
    vaultCounts,
    vaultResourcePath,
    keyVaultItemName,
    keyVaultItemVersion,
    formatVaultTime,
    keyVaultNameValid,
    keyVaultSecretNameValid,
    parseDnsNames,
    filterVaultAssignments,
    vaultKindBadgeTone,
  } from "../portalKeyVault";

  let { ctrl, vaultUid = "", embedded = false }: { ctrl: any; vaultUid?: string; embedded?: boolean } = $props();
  const app = $derived(ctrl.app);
  const actions = $derived(ctrl.actions);
  const canCreatePlatform = $derived(actions.can("vaultWrite"));
  const routeVaultUid = $derived(embedded ? vaultUid : (app.route?.vault || ""));

  const vaultTabs = [
    { id: "secrets", label: "Secrets" },
    { id: "keys", label: "Clés" },
    { id: "certificates", label: "Certificats" },
    { id: "history", label: "Historique" },
    { id: "access", label: "Accès" },
  ];

  const selected = $derived.by(() => {
    if (!routeVaultUid) return null;
    const detail = app.selectedKeyVault;
    if (detail && detail.uid === routeVaultUid) return detail;
    return (app.keyVaults || []).find((v: any) => v.uid === routeVaultUid) || null;
  });
  const permissions = $derived(keyVaultPermissions(selected, app.me?.permissions));
  const resourceLink = $derived(vaultResourcePath(selected));

  let detailLoading = $state(false);
  let detailError = $state("");
  let detailErrorStatus = $state(0);
  let activeTab = $state("secrets");
  let loadedTabs = $state<Record<string, string>>({});
  let tabLoading = $state(false);
  let tabError = $state("");
  let tabErrorStatus = $state(0);
  let secrets = $state<any[]>([]);
  let keys = $state<any[]>([]);
  let certificates = $state<any[]>([]);
  let history = $state<any[]>([]);
  let assignments = $state<any[]>([]);
  let assignmentsLoaded = $state(false);
  let assignmentsError = $state("");
  let assignmentsErrorStatus = $state(0);
  let expandedSecret = $state("");
  let secretVersions = $state<Record<string, any>>({});

  let createVaultOpen = $state(false);
  let createVaultName = $state("");
  let createVaultEntries = $state([{ key: "", value: "" }]);

  let secretOpen = $state(false);
  let secretMode = $state<"create" | "rotate">("create");
  let secretName = $state("");
  let secretValue = $state("");
  let secretContentType = $state("");
  let secretError = $state("");

  let keyOpen = $state(false);
  let keyName = $state("");
  let keyError = $state("");

  let certificateOpen = $state(false);
  let certificateName = $state("");
  let certificateSubject = $state("");
  let certificateDnsNames = $state("");
  let certificateError = $state("");

  let loadedUid = "";
  let lastRouteTab = "";
  let detailSeq = 0;
  let tabSeq = 0;

  function currentVault(): any {
    if (!routeVaultUid) return null;
    const detail = app.selectedKeyVault;
    if (detail && detail.uid === routeVaultUid) return detail;
    return (app.keyVaults || []).find((v: any) => v.uid === routeVaultUid) || null;
  }

  function resetDetailData() {
    secrets = [];
    keys = [];
    certificates = [];
    history = [];
    assignments = [];
    assignmentsLoaded = false;
    assignmentsError = "";
    assignmentsErrorStatus = 0;
    expandedSecret = "";
    secretVersions = {};
    loadedTabs = {};
    tabError = "";
    tabErrorStatus = 0;
  }

  async function loadDetail(uid: string) {
    const seq = ++detailSeq;
    detailLoading = true;
    detailError = "";
    detailErrorStatus = 0;
    const res = await actions.loadKeyVaultDetail(uid);
    if (seq !== detailSeq) return;
    detailLoading = false;
    if (!res?.ok) {
      detailError = res?.message || "Erreur de chargement du coffre";
      detailErrorStatus = res?.status || 0;
      return;
    }
    await loadTab(activeTab, true);
  }

  async function loadTab(tab: string, force = false) {
    const vault = currentVault();
    if (!vault) return;
    const key = `${vault.uid}:${tab}`;
    if (!force && loadedTabs[key]) return;
    const seq = ++tabSeq;
    tabLoading = true;
    tabError = "";
    tabErrorStatus = 0;
    try {
      if (tab === "secrets") {
        const res = await actions.listVaultSecrets(vault);
        if (seq !== tabSeq) return;
        if (!res?.ok) { tabError = res?.message || "Erreur"; tabErrorStatus = res?.status || 0; }
        else { secrets = res.items || []; loadedTabs = { ...loadedTabs, [key]: "ok" }; }
      } else if (tab === "keys") {
        const res = await actions.listVaultKeys(vault);
        if (seq !== tabSeq) return;
        if (!res?.ok) { tabError = res?.message || "Erreur"; tabErrorStatus = res?.status || 0; }
        else { keys = res.items || []; loadedTabs = { ...loadedTabs, [key]: "ok" }; }
      } else if (tab === "certificates") {
        const res = await actions.listVaultCertificates(vault);
        if (seq !== tabSeq) return;
        if (!res?.ok) { tabError = res?.message || "Erreur"; tabErrorStatus = res?.status || 0; }
        else { certificates = res.items || []; loadedTabs = { ...loadedTabs, [key]: "ok" }; }
      } else if (tab === "history") {
        const res = await actions.loadVaultHistory(vault.uid);
        if (seq !== tabSeq) return;
        if (!res?.ok) { tabError = res?.message || "Erreur"; tabErrorStatus = res?.status || 0; }
        else { history = res.items || []; loadedTabs = { ...loadedTabs, [key]: "ok" }; }
      } else if (tab === "access") {
        if (actions.can("rbacManage")) {
          const res = await actions.loadVaultAssignments();
          if (seq !== tabSeq) return;
          if (!res?.ok) {
            assignments = [];
            assignmentsError = res?.message || "Erreur";
            assignmentsErrorStatus = res?.status || 0;
          } else {
            assignmentsError = "";
            assignmentsErrorStatus = 0;
            assignments = filterVaultAssignments(vault, res.items || []);
            assignmentsLoaded = true;
            loadedTabs = { ...loadedTabs, [key]: "ok" };
          }
        } else {
          assignments = [];
          assignmentsError = "";
          assignmentsErrorStatus = 0;
          assignmentsLoaded = true;
          loadedTabs = { ...loadedTabs, [key]: "ok" };
        }
      }
    } finally {
      if (seq === tabSeq) tabLoading = false;
    }
  }

  function setTab(tab: string) {
    activeTab = tab;
    void loadTab(tab, false);
  }

  async function refreshTab() {
    await loadTab(activeTab, true);
  }

  $effect(() => {
    const uid = routeVaultUid;
    const routeTab = String(app.route?.tab || "");
    if (!uid) {
      loadedUid = "";
      lastRouteTab = "";
      detailLoading = false;
      detailError = "";
      detailErrorStatus = 0;
      return;
    }
    const nextTab = vaultTabs.some((tab) => tab.id === routeTab) ? routeTab : "secrets";
    if (loadedUid !== uid) {
      loadedUid = uid;
      lastRouteTab = routeTab;
      activeTab = nextTab;
      resetDetailData();
      actions.clearVaultReveal();
      void loadDetail(uid);
      return;
    }
    if (lastRouteTab !== routeTab) {
      lastRouteTab = routeTab;
      activeTab = nextTab;
      void loadTab(nextTab, false);
    }
  });

  function openVault(v: any) {
    actions.navigate(`/vault/${encodeURIComponent(v.uid)}`);
  }

  function addEntryRow(rows: Array<{ key: string; value: string }>) {
    return [...rows, { key: "", value: "" }];
  }

  function vaultEntriesPayload(rows: Array<{ key: string; value: string }>) {
    const entries: Record<string, string> = {};
    for (const row of rows) {
      const key = row.key.trim();
      if (key) entries[key] = row.value;
    }
    return entries;
  }

  function closeCreateVault() {
    createVaultOpen = false;
    createVaultName = "";
    createVaultEntries = [{ key: "", value: "" }];
  }

  async function createPlatformVault() {
    const name = createVaultName.trim();
    if (!name) return;
    const ok = await actions.createVaultSet({ name, entries: vaultEntriesPayload(createVaultEntries) });
    if (ok) closeCreateVault();
  }

  function openSecretCreate() {
    secretMode = "create";
    secretName = "";
    secretValue = "";
    secretContentType = "";
    secretError = "";
    secretOpen = true;
  }

  function openSecretRotate(name: string) {
    secretMode = "rotate";
    secretName = name;
    secretValue = "";
    secretContentType = "";
    secretError = "";
    secretOpen = true;
  }

  function closeSecret() {
    secretOpen = false;
    secretName = "";
    secretValue = "";
    secretContentType = "";
    secretError = "";
  }

  async function submitSecret() {
    secretError = "";
    const vault = currentVault();
    const name = secretName.trim();
    if (!vault) return;
    if (!keyVaultSecretNameValid(name, vault)) {
      secretError = vault.kind === "platform"
        ? "Nom invalide : nom non vide, sans caractère de contrôle ni espaces en début/fin (128 caractères max)."
        : "Nom invalide : lettres, chiffres et tirets uniquement (127 caractères max).";
      return;
    }
    if (!secretValue) { secretError = "Valeur requise."; return; }
    const ok = await actions.saveVaultSecret(vault, name, secretValue, secretContentType);
    if (ok) {
      closeSecret();
      await refreshTab();
    }
  }

  async function revealSecret(name: string) {
    const vault = currentVault();
    if (!vault) return;
    await actions.revealVaultSecret(vault, name);
  }

  function confirmDeleteSecret(name: string) {
    const vault = currentVault();
    if (!vault) return;
    actions.confirmDeleteVaultSecret(vault, name, () => { void refreshTab(); });
  }

  async function toggleSecretVersions(name: string) {
    if (expandedSecret === name) { expandedSecret = ""; return; }
    expandedSecret = name;
    if (secretVersions[name]?.items) return;
    const vault = currentVault();
    if (!vault) return;
    secretVersions = { ...secretVersions, [name]: { loading: true, items: [], error: "", status: 0 } };
    const res = await actions.listVaultSecretVersions(vault, name);
    secretVersions = {
      ...secretVersions,
      [name]: res?.ok
        ? { loading: false, items: res.items || [], error: "", status: 0 }
        : { loading: false, items: [], error: res?.message || "Erreur", status: res?.status || 0 },
    };
  }

  function openKeyCreate() {
    keyName = "";
    keyError = "";
    keyOpen = true;
  }

  function closeKey() {
    keyOpen = false;
    keyName = "";
    keyError = "";
  }

  async function submitKey() {
    keyError = "";
    const vault = currentVault();
    const name = keyName.trim();
    if (!vault) return;
    if (!keyVaultNameValid(name)) { keyError = "Nom invalide : lettres, chiffres et tirets uniquement (127 caractères max)."; return; }
    const ok = await actions.createVaultKey(vault, name);
    if (ok) {
      closeKey();
      await refreshTab();
    }
  }

  function rotateKey(name: string) {
    const vault = currentVault();
    if (!vault) return;
    actions.confirmRotateVaultKey(vault, name, () => { void refreshTab(); });
  }

  function deleteKey(name: string) {
    const vault = currentVault();
    if (!vault) return;
    actions.confirmDeleteVaultKey(vault, name, () => { void refreshTab(); });
  }

  function openCertificateCreate() {
    certificateName = "";
    certificateSubject = "";
    certificateDnsNames = "";
    certificateError = "";
    certificateOpen = true;
  }

  function closeCertificate() {
    certificateOpen = false;
    certificateName = "";
    certificateSubject = "";
    certificateDnsNames = "";
    certificateError = "";
  }

  async function submitCertificate() {
    certificateError = "";
    const vault = currentVault();
    const name = certificateName.trim();
    if (!vault) return;
    if (!keyVaultNameValid(name)) { certificateError = "Nom invalide : lettres, chiffres et tirets uniquement (127 caractères max)."; return; }
    const dnsNames = parseDnsNames(certificateDnsNames);
    const ok = await actions.createVaultCertificate(vault, name, certificateSubject.trim(), dnsNames);
    if (ok) {
      closeCertificate();
      await refreshTab();
    }
  }

  function rotateCertificate(name: string) {
    const vault = currentVault();
    if (!vault) return;
    actions.confirmRotateVaultCertificate(vault, name, () => { void refreshTab(); });
  }

  function deleteCertificate(name: string) {
    const vault = currentVault();
    if (!vault) return;
    actions.confirmDeleteVaultCertificate(vault, name, () => { void refreshTab(); });
  }

  function rotatePlatformVault(v: any) {
    actions.confirmRotateVaultSet(v, () => {
      void loadDetail(v.uid);
      void refreshTab();
    });
  }

  function deletePlatformVault(v: any) {
    actions.confirmDeleteVaultSet(v, () => {
      if (!embedded) actions.navigate("/vault");
    });
  }

  function reloadAll() {
    void actions.reloadVault();
    if (routeVaultUid) void loadDetail(routeVaultUid);
  }
</script>

{#if !embedded}
  <PageHeader
    eyebrow="Plateforme · Coffres & clés"
    title="Coffres & clés"
    description="Tous les KeyVaults de la plateforme, des ressources et internes dans un seul écran : Coffre partagé, coffres de ressources, secrets versionnés, clés et certificats. Les valeurs des secrets ne sont jamais affichées dans les listes ni dans l'audit."
    actionLabel={canCreatePlatform ? "Créer un coffre" : ""}
    onaction={canCreatePlatform ? () => (createVaultOpen = true) : undefined}
  />

  <SectionTabs items={[{"id": "platformServices", "label": "Services MiniCloud", "path": "/platform/services"}, {"id": "vpn", "label": "VPN", "path": "/vpn"}, {"id": "vault", "label": "Coffres & clés", "path": "/vault"}, {"id": "platformMessagingDNS", "label": "Messagerie & DNS", "path": "/platform/messaging-dns"}, {"id": "platformActivity", "label": "Activité", "path": "/platform/activity"}, {"id": "platformSettings", "label": "Réglages", "path": "/platform/settings"}]} active="vault" onselect={(path) => actions.navigate(path)} />
{/if}

{#if !routeVaultUid}
  <section class="panel panel-pad">
    {#if app.sectionLoading?.vault && !(app.keyVaults || []).length}
      <LoadingState label="Chargement des coffres…" compact />
    {:else if app.vaultErrorStatus === 403}
      <ErrorState message={`Accès refusé (403) : ${app.vaultError || "permission vault/read requise"}`} onretry={reloadAll} />
    {:else if app.vaultError}
      <ErrorState message={app.vaultError} onretry={reloadAll} />
    {:else if !(app.keyVaults || []).length}
      <EmptyState title="Aucun coffre" description="Créez un coffre de plateforme ou une ressource security/keyvault pour stocker des secrets, clés et certificats.">
        {#if canCreatePlatform}<button class="btn btn-primary" onclick={() => (createVaultOpen = true)}>Créer un coffre</button>{/if}
      </EmptyState>
    {:else}
      <div class="table-wrap"><table class="table table-cards">
        <thead><tr><th>Coffre</th><th>Type / source</th><th>Secrets</th><th>Clés</th><th>Certificats</th><th>Version</th><th>Mis à jour</th><th></th></tr></thead>
        <tbody>
          {#each app.keyVaults as v}
            <tr>
              <td data-label="Coffre"><strong>{v.name}</strong><div class="small muted mono break">{v.uid}</div></td>
              <td data-label="Type / source">
                <StatusTag status={vaultKindBadgeTone(v.kind)} label={vaultTypeLabel(v.kind)} />
                <div class="small muted">{v.source || "—"}</div>
                {#if v.kind === "resource" && v.resource}
                  <button class="btn btn-sm mt-1" onclick={() => actions.navigate(vaultResourcePath(v))}>Voir la ressource</button>
                {/if}
              </td>
              <td data-label="Secrets">{vaultCounts(v).secrets}</td>
              <td data-label="Clés">{vaultCounts(v).keys}</td>
              <td data-label="Certificats">{vaultCounts(v).certificates}</td>
              <td data-label="Version">v{v.version ?? 1}<div class="small muted">clé v{v.keyVersion ?? 1}</div></td>
              <td data-label="Mis à jour" class="small muted">{formatVaultTime(v.updatedAt)}</td>
              <td data-label="">
                <div class="row justify-end gap-0">
                  <button class="btn btn-sm" onclick={() => openVault(v)}>Ouvrir</button>
                </div>
              </td>
            </tr>
          {/each}
        </tbody>
      </table></div>
      <Pagination page={1} pageSize={app.vaultPage?.limit ?? 10} loaded={(app.keyVaults || []).length} total={app.vaultPage?.total ?? (app.keyVaults || []).length} hasMore={!!app.vaultPage?.hasMore} loading={!!app.sectionLoading?.vault} label="coffres" onloadmore={() => actions.loadMoreVault()} />
    {/if}
  </section>
{:else}
  <div class="crumbs">
    {#if !embedded}<button class="crumb" onclick={() => actions.navigate("/vault")}>Coffres & clés</button><span aria-hidden="true">/</span>{/if}
    <span>{selected?.name || routeVaultUid}</span>
  </div>

  {#if detailLoading && !app.selectedKeyVault}
    <div class="panel panel-pad"><LoadingState label="Chargement du coffre…" /></div>
  {:else if detailErrorStatus === 403}
    <div class="panel panel-pad"><ErrorState message={`Accès refusé (403) : ${detailError || "permission vault/read requise"}`} onretry={() => loadDetail(routeVaultUid)} /></div>
  {:else if detailError}
    <div class="panel panel-pad"><ErrorState message={detailError} onretry={() => loadDetail(routeVaultUid)} /></div>
  {:else if !selected}
    <div class="panel panel-pad"><EmptyState title="Coffre introuvable" description="Ce coffre n'existe pas ou n'est plus accessible."><button class="btn" onclick={() => actions.navigate("/vault")}>Retour aux coffres</button></EmptyState></div>
  {:else}
    <section class="panel panel-pad">
      <div class="section-head">
        <div>
          <h2>{selected.name}</h2>
          <div class="row gap-1">
            <StatusTag status={vaultKindBadgeTone(selected.kind)} label={vaultTypeLabel(selected.kind)} />
            {#if selected.source}<span class="small muted">Source : {selected.source}</span>{/if}
          </div>
        </div>
        <div class="row gap-1">
          {#if permissions.write}<button class="btn btn-primary btn-sm" onclick={openSecretCreate}>Nouveau secret</button>{/if}
          {#if selected.kind === "platform" && permissions.write}<button class="btn btn-sm" onclick={() => rotatePlatformVault(selected)}>Rotation du coffre</button>{/if}
          {#if selected.kind === "platform" && permissions.write}<button class="btn btn-danger btn-sm" onclick={() => deletePlatformVault(selected)}>Supprimer le coffre</button>{/if}
        </div>
      </div>
      <dl class="kv mt-1">
        <dt>UID</dt><dd><CopyValue value={selected.uid} label="UID du coffre" /></dd>
        <dt>Nom</dt><dd><CopyValue value={selected.name} label="Nom du coffre" /></dd>
        <dt>Type</dt><dd>{vaultTypeLabel(selected.kind)}{#if selected.namespace}<span class="small muted"> · namespace <code class="mono break">{selected.namespace}</code></span>{/if}</dd>
        <dt>Source</dt><dd>{selected.source || "—"}</dd>
        <dt>Version</dt><dd>v{selected.version ?? 1} · clé v{selected.keyVersion ?? 1}{#if selected.keyFingerprint}<span class="small muted mono"> · {String(selected.keyFingerprint).slice(0, 12)}</span>{/if}</dd>
        <dt>Créé / mis à jour</dt><dd>{formatVaultTime(selected.createdAt)} · {formatVaultTime(selected.updatedAt)}</dd>
        <dt>Contenu</dt><dd>{vaultCounts(selected).secrets} secret(s) · {vaultCounts(selected).keys} clé(s) · {vaultCounts(selected).certificates} certificat(s)</dd>
        {#if selected.resource}
          <dt>Ressource</dt>
          <dd>
            {selected.resource.name} · {selected.resource.project} / {selected.resource.resourceGroup}
            {#if !embedded && resourceLink}<button class="btn btn-sm" onclick={() => actions.navigate(resourceLink)}>Voir la ressource</button>{/if}
          </dd>
        {/if}
        <dt>Permissions</dt>
        <dd class="small">
          <StatusTag status={permissions.read ? "allowed" : "denied"} label={permissions.read ? "vault/read" : "vault/read refusé"} />
          <StatusTag status={permissions.write ? "allowed" : "denied"} label={permissions.write ? "vault/write" : "vault/write refusé"} />
          <StatusTag status={permissions.reveal ? "allowed" : "denied"} label={permissions.reveal ? "vault/reveal" : "vault/reveal refusé"} />
        </dd>
      </dl>
    </section>

    <Tabs tabs={vaultTabs} active={activeTab} onselect={setTab} />

    {#if tabLoading}
      <div class="panel panel-pad"><LoadingState label="Chargement…" compact /></div>
    {:else if tabErrorStatus === 403}
      <div class="panel panel-pad"><ErrorState message={`Accès refusé (403) : ${tabError || "permission requise"}`} onretry={() => loadTab(activeTab, true)} /></div>
    {:else if tabError}
      <div class="panel panel-pad"><ErrorState message={tabError} onretry={() => loadTab(activeTab, true)} /></div>
    {:else if activeTab === "secrets"}
      <section class="panel panel-pad">
        <div class="section-head">
          <div><h2>Secrets</h2><p class="small muted">Métadonnées uniquement ; les valeurs sont révélées à la demande via <code>vault/reveal</code>.</p></div>
          {#if permissions.write}<button class="btn btn-primary btn-sm" onclick={openSecretCreate}>Nouveau secret</button>{/if}
        </div>
        {#if !secrets.length}
          <EmptyState title="Aucun secret" description={permissions.write ? "Créez un secret versionné dans ce coffre." : "Ce coffre ne contient aucun secret."} />
        {:else}
          <div class="table-wrap"><table class="table table-cards">
            <thead><tr><th>Nom</th><th>Mis à jour</th><th>Statut</th><th></th></tr></thead>
            <tbody>
              {#each secrets as item}
                <tr>
                  <td data-label="Nom">
                    <strong class="mono break">{keyVaultItemName(item, "secrets")}</strong>
                    <div class="small muted">version {keyVaultItemVersion(item) || "—"}{#if item.contentType} · {item.contentType}{/if}</div>
                    {#if app.vaultReveal?.uid === selected.uid && app.vaultReveal?.name === keyVaultItemName(item, "secrets")}
                      <div class="mt-1"><SecretReveal value={app.vaultReveal.value} label={`${keyVaultItemName(item, "secrets")} (v${app.vaultReveal.version || keyVaultItemVersion(item) || "courante"})`} onhide={() => actions.clearVaultReveal()} /></div>
                    {/if}
                    {#if expandedSecret === keyVaultItemName(item, "secrets")}
                      <div class="panel panel-pad mt-1">
                        {#if secretVersions[keyVaultItemName(item, "secrets")]?.loading}<LoadingState label="Chargement des versions…" compact />
                        {:else if secretVersions[keyVaultItemName(item, "secrets")]?.error}
                          <ErrorState message={secretVersions[keyVaultItemName(item, "secrets")].status === 403 ? `Accès refusé (403) : ${secretVersions[keyVaultItemName(item, "secrets")].error}` : secretVersions[keyVaultItemName(item, "secrets")].error} onretry={() => { const n = keyVaultItemName(item, "secrets"); secretVersions = { ...secretVersions, [n]: undefined }; void toggleSecretVersions(n); }} />
                        {:else if !(secretVersions[keyVaultItemName(item, "secrets")]?.items || []).length}
                          <p class="small muted">Aucune version.</p>
                        {:else}
                          <div class="stack">
                            {#each secretVersions[keyVaultItemName(item, "secrets")].items as vItem}
                              <div class="row justify-between list-row">
                                <span class="mono small">v{keyVaultItemVersion(vItem)}</span>
                                <span class="small muted">créé {formatVaultTime(vItem.attributes?.created)} · maj {formatVaultTime(vItem.attributes?.updated)}</span>
                              </div>
                            {/each}
                          </div>
                        {/if}
                      </div>
                    {/if}
                  </td>
                  <td data-label="Mis à jour" class="small muted">{formatVaultTime(item.attributes?.updated || item.attributes?.created)}</td>
                  <td data-label="Statut"><StatusTag status={item.attributes?.enabled === false ? "disabled" : "enabled"} label={item.attributes?.enabled === false ? "Désactivé" : "Actif"} /></td>
                  <td data-label="">
                    <div class="row justify-end gap-0">
                      {#if permissions.reveal}<button class="btn btn-sm" onclick={() => revealSecret(keyVaultItemName(item, "secrets"))}>Révéler</button>{/if}
                      <button class="btn btn-sm" onclick={() => toggleSecretVersions(keyVaultItemName(item, "secrets"))}>{expandedSecret === keyVaultItemName(item, "secrets") ? "Masquer versions" : "Versions"}</button>
                      {#if permissions.write}<button class="btn btn-sm" onclick={() => openSecretRotate(keyVaultItemName(item, "secrets"))}>Rotation</button>{/if}
                      {#if permissions.write}<button class="btn btn-sm btn-danger" onclick={() => confirmDeleteSecret(keyVaultItemName(item, "secrets"))}>Supprimer</button>{/if}
                    </div>
                  </td>
                </tr>
              {/each}
            </tbody>
          </table></div>
        {/if}
      </section>
    {:else if activeTab === "keys"}
      <section class="panel panel-pad">
        <div class="section-head">
          <div><h2>Clés</h2><p class="small muted">Clés versionnées ; métadonnées réelles (kid, attributs, tags) sans aucun matériel de clé.</p></div>
          {#if permissions.write}<button class="btn btn-primary btn-sm" onclick={openKeyCreate}>Créer une clé</button>{/if}
        </div>
        {#if !keys.length}
          <EmptyState title="Aucune clé" description={permissions.write ? "Créez une clé symétrique dans ce coffre." : "Ce coffre ne contient aucune clé."} />
        {:else}
          <div class="table-wrap"><table class="table table-cards">
            <thead><tr><th>Clé</th><th>Version</th><th>Mis à jour</th><th>Statut</th><th></th></tr></thead>
            <tbody>
              {#each keys as item}
                <tr>
                  <td data-label="Clé">
                    <strong class="mono break">{keyVaultItemName(item, "keys")}</strong>
                    {#if item.kid}<div class="small muted mono break">{item.kid}</div>{/if}
                    <div class="small muted">
                      Exportable : {item.attributes?.exportable ? "oui" : "non"}
                      {#if item.attributes?.recoveryLevel} · récupération : {item.attributes.recoveryLevel}{/if}
                      {#if item.managed} · gérée par la plateforme{/if}
                    </div>
                    {#if item.tags && Object.keys(item.tags).length}
                      <div class="small muted break">Tags : {Object.entries(item.tags).map(([k, v]) => `${k}=${v}`).join(", ")}</div>
                    {/if}
                  </td>
                  <td data-label="Version" class="mono small">{keyVaultItemVersion(item)}</td>
                  <td data-label="Mis à jour" class="small muted">{formatVaultTime(item.attributes?.updated || item.attributes?.created)}</td>
                  <td data-label="Statut"><StatusTag status={item.attributes?.enabled === false ? "disabled" : "enabled"} label={item.attributes?.enabled === false ? "Désactivée" : "Active"} /></td>
                  <td data-label="">
                    <div class="row justify-end gap-0">
                      {#if permissions.write}<button class="btn btn-sm" onclick={() => rotateKey(keyVaultItemName(item, "keys"))}>Rotation</button>{/if}
                      {#if permissions.write}<button class="btn btn-sm btn-danger" onclick={() => deleteKey(keyVaultItemName(item, "keys"))}>Supprimer</button>{/if}
                    </div>
                  </td>
                </tr>
              {/each}
            </tbody>
          </table></div>
        {/if}
      </section>
    {:else if activeTab === "certificates"}
      <section class="panel panel-pad">
        <div class="section-head">
          <div><h2>Certificats</h2><p class="small muted">Certificats publics versionnés ; aucune clé privée n'est exposée.</p></div>
          {#if permissions.write}<button class="btn btn-primary btn-sm" onclick={openCertificateCreate}>Créer un certificat</button>{/if}
        </div>
        {#if !certificates.length}
          <EmptyState title="Aucun certificat" description={permissions.write ? "Émettez un certificat dans ce coffre." : "Ce coffre ne contient aucun certificat."} />
        {:else}
          <div class="table-wrap"><table class="table table-cards">
            <thead><tr><th>Certificat</th><th>Version</th><th>Mis à jour</th><th>Statut</th><th></th></tr></thead>
            <tbody>
              {#each certificates as item}
                <tr>
                  <td data-label="Certificat"><strong class="mono break">{keyVaultItemName(item, "certificates")}</strong>{#if item.attributes?.nbf || item.attributes?.exp}<div class="small muted">valide {formatVaultTime(item.attributes?.nbf)} → {formatVaultTime(item.attributes?.exp)}</div>{/if}</td>
                  <td data-label="Version" class="mono small">{keyVaultItemVersion(item)}</td>
                  <td data-label="Mis à jour" class="small muted">{formatVaultTime(item.attributes?.updated || item.attributes?.created)}</td>
                  <td data-label="Statut"><StatusTag status={item.attributes?.enabled === false ? "disabled" : "enabled"} label={item.attributes?.enabled === false ? "Désactivé" : "Actif"} /></td>
                  <td data-label="">
                    <div class="row justify-end gap-0">
                      {#if permissions.write}<button class="btn btn-sm" onclick={() => rotateCertificate(keyVaultItemName(item, "certificates"))}>Rotation</button>{/if}
                      {#if permissions.write}<button class="btn btn-sm btn-danger" onclick={() => deleteCertificate(keyVaultItemName(item, "certificates"))}>Supprimer</button>{/if}
                    </div>
                  </td>
                </tr>
              {/each}
            </tbody>
          </table></div>
        {/if}
      </section>
    {:else if activeTab === "history"}
      <section class="panel panel-pad">
        <div class="section-head">
          <div><h2>Historique</h2><p class="small muted">Révisions de métadonnées du coffre (sans aucune valeur). Les versions de chaque secret sont accessibles depuis l'onglet Secrets.</p></div>
          <button class="btn btn-sm" onclick={() => loadTab("history", true)}>Actualiser</button>
        </div>
        {#if !history.length}
          <EmptyState title="Aucun historique de coffre" description="Les révisions de coffre sont enregistrées pour les coffres de plateforme et les opérations de rotation." />
        {:else}
          <div class="table-wrap"><table class="table table-cards">
            <thead><tr><th>Version</th><th>Raison</th><th>Clé</th><th>Entrées</th><th>Par</th><th>Date</th></tr></thead>
            <tbody>
              {#each history as item}
                <tr>
                  <td data-label="Version">v{item.version}</td>
                  <td data-label="Raison"><StatusTag status="ok" label={item.reason || "—"} /></td>
                  <td data-label="Clé">v{item.keyVersion ?? 1}</td>
                  <td data-label="Entrées">{item.entryCount ?? 0}</td>
                  <td data-label="Par" class="mono small">{item.createdBy || "—"}</td>
                  <td data-label="Date" class="small muted">{formatVaultTime(item.createdAt)}</td>
                </tr>
              {/each}
            </tbody>
          </table></div>
        {/if}
      </section>
    {:else if activeTab === "access"}
      <section class="panel panel-pad">
        <div class="section-head">
          <div><h2>Accès</h2><p class="small muted">Permissions effectives et attributions de rôles réelles qui s'appliquent à ce coffre.</p></div>
          {#if actions.can("rbacManage")}<button class="btn btn-sm" onclick={() => loadTab("access", true)}>Actualiser</button>{/if}
        </div>
        <div class="grid cols-2">
          <div>
            <h3>Vos permissions sur ce coffre</h3>
            <div class="stack">
              <div class="row justify-between list-row"><span><code>vault/read</code> · lister les métadonnées</span><StatusTag status={permissions.read ? "allowed" : "denied"} label={permissions.read ? "Autorisé" : "Refusé"} /></div>
              <div class="row justify-between list-row"><span><code>vault/write</code> · créer, rotationner, supprimer</span><StatusTag status={permissions.write ? "allowed" : "denied"} label={permissions.write ? "Autorisé" : "Refusé"} /></div>
              <div class="row justify-between list-row"><span><code>vault/reveal</code> · révéler les valeurs</span><StatusTag status={permissions.reveal ? "allowed" : "denied"} label={permissions.reveal ? "Autorisé" : "Refusé"} /></div>
            </div>
            {#if selected.resource}
              <p class="small muted mt-1">Portée ressource : {selected.resource.project} / {selected.resource.resourceGroup} / {selected.resource.name}</p>
            {:else}
              <p class="small muted mt-1">Portée tenant pour ce coffre {vaultTypeLabel(selected.kind).toLowerCase()}.</p>
            {/if}
          </div>
          <div>
            <h3>Attributions de rôles</h3>
            {#if !actions.can("rbacManage")}
              <div class="alert" role="note">La permission <code>rbac/manage</code> est requise pour consulter les attributions de rôles du tenant.</div>
            {:else if assignmentsErrorStatus === 403}
              <ErrorState message={`Accès refusé (403) : ${assignmentsError || "permission rbac/manage requise"}`} onretry={() => loadTab("access", true)} />
            {:else if assignmentsError}
              <ErrorState message={assignmentsError} onretry={() => loadTab("access", true)} />
            {:else if !assignments.length}
              <EmptyState title="Aucune attribution" description="Aucune attribution de rôle ne s'applique directement à ce coffre (hors portée tenant)." />
            {:else}
              <div class="stack">
                {#each assignments as assignment}
                  <div class="list-row">
                    <strong>{assignment.role}</strong> · <span class="small muted">{assignment.scopeType}</span>
                    <div class="small muted mono break">{assignment.scopeUid}</div>
                    <div class="small muted">Principal <span class="mono break">{assignment.principalUid}</span></div>
                  </div>
                {/each}
              </div>
            {/if}
          </div>
        </div>
      </section>
    {/if}
  {/if}
{/if}

<Drawer open={createVaultOpen} title="Créer un coffre de plateforme" onclose={closeCreateVault}>
  <div class="field"><label for="vault-name">Nom du coffre</label><input id="vault-name" class="input" bind:value={createVaultName} placeholder="GitHub, Banque, Homelab…" /></div>
  <h3>Entrées initiales (optionnel)</h3>
  {#each createVaultEntries as row, index}
    <div class="row items-start gap-1 mb-1">
      <div class="field flex-1"><label for={`vault-entry-key-${index}`}>Clé</label><input id={`vault-entry-key-${index}`} class="input mono vault-entry-key" bind:value={row.key} placeholder="username" /></div>
      <div class="field flex-1"><label for={`vault-entry-value-${index}`}>Valeur</label><input id={`vault-entry-value-${index}`} class="input mono vault-entry-value" type="password" bind:value={row.value} placeholder="••••••••" autocomplete="off" /></div>
    </div>
  {/each}
  <div class="row"><button class="btn btn-sm" onclick={() => (createVaultEntries = addEntryRow(createVaultEntries))}>Ajouter une entrée</button></div>
  <div class="row mt-1"><button class="btn btn-primary" onclick={createPlatformVault} disabled={app.busy || !createVaultName.trim()}>Créer le coffre</button><button class="btn" onclick={closeCreateVault}>Annuler</button></div>
</Drawer>

<Drawer open={secretOpen} title={secretMode === "rotate" ? `Rotationner le secret · ${secretName}` : "Nouveau secret"} onclose={closeSecret}>
  <div class="field">
    <label for="vault-secret-name">Nom du secret</label>
    <input id="vault-secret-name" class="input mono" bind:value={secretName} disabled={secretMode === "rotate"} placeholder="db-password" autocomplete="off" />
  </div>
  <div class="field">
    <label for="vault-secret-value">Valeur du secret</label>
    <input id="vault-secret-value" class="input mono" type="password" bind:value={secretValue} placeholder="••••••••" autocomplete="new-password" />
  </div>
  <div class="field">
    <label for="vault-secret-content-type">Type de contenu (optionnel)</label>
    <input id="vault-secret-content-type" class="input mono" bind:value={secretContentType} placeholder="text/plain" autocomplete="off" />
  </div>
  {#if secretError}<div class="alert alert-error" role="alert">{secretError}</div>{/if}
  <div class="row">
    <button class="btn btn-primary" onclick={submitSecret} disabled={app.busy || !secretName.trim() || !secretValue}>{secretMode === "rotate" ? "Rotationner" : "Créer le secret"}</button>
    <button class="btn" onclick={closeSecret}>Annuler</button>
  </div>
</Drawer>

<Drawer open={keyOpen} title="Créer une clé symétrique" onclose={closeKey}>
  <div class="field">
    <label for="vault-key-name">Nom de la clé</label>
    <input id="vault-key-name" class="input mono" bind:value={keyName} placeholder="encryption-key" autocomplete="off" />
  </div>
  <p class="small muted">Clé AES-256 symétrique versionnée. Les opérations de chiffrement/déchiffrement utilisent les endpoints KeyVault.</p>
  {#if keyError}<div class="alert alert-error" role="alert">{keyError}</div>{/if}
  <div class="row">
    <button class="btn btn-primary" onclick={submitKey} disabled={app.busy || !keyName.trim()}>Créer la clé</button>
    <button class="btn" onclick={closeKey}>Annuler</button>
  </div>
</Drawer>

<Drawer open={certificateOpen} title="Créer un certificat" onclose={closeCertificate}>
  <div class="field">
    <label for="vault-cert-name">Nom du certificat</label>
    <input id="vault-cert-name" class="input mono" bind:value={certificateName} placeholder="web-cert" autocomplete="off" />
  </div>
  <div class="field">
    <label for="vault-cert-subject">Sujet (optionnel)</label>
    <input id="vault-cert-subject" class="input mono" bind:value={certificateSubject} placeholder="CN=web.example.test" autocomplete="off" />
  </div>
  <div class="field">
    <label for="vault-cert-dns">Noms DNS (optionnel, séparés par des virgules)</label>
    <input id="vault-cert-dns" class="input mono" bind:value={certificateDnsNames} placeholder="web.example.test, www.example.test" autocomplete="off" />
  </div>
  <p class="small muted">Certificat public versionné émis pour 12 mois ; aucune clé privée n'est exposée.</p>
  {#if certificateError}<div class="alert alert-error" role="alert">{certificateError}</div>{/if}
  <div class="row">
    <button class="btn btn-primary" onclick={submitCertificate} disabled={app.busy || !certificateName.trim()}>Créer le certificat</button>
    <button class="btn" onclick={closeCertificate}>Annuler</button>
  </div>
</Drawer>
