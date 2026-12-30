<script lang="ts">
  import Drawer from "../components/Drawer.svelte";
  import ScreenHeader from "../components/ScreenHeader.svelte";
  import SectionTabs from "../components/SectionTabs.svelte";
  import Pagination from "../components/Pagination.svelte";
  import EmptyState from "../components/EmptyState.svelte";

  let { ctrl }: { ctrl: any } = $props();
  const app = $derived(ctrl.app);
  const actions = $derived(ctrl.actions);
  const canWrite = $derived(actions.can("vaultWrite"));
  const canReveal = $derived(actions.can("vaultReveal"));

  let createOpen = $state(false);
  let createName = $state("");
  let createEntries = $state([{ key: "", value: "" }]);
  let editOpen = $state(false);
  let editing = $state<any>(null);
  let editName = $state("");
  let editEntries = $state([{ key: "", value: "" }]);
  let editEntriesLoaded = $state(false);
  let editEntriesOriginal = $state("");
  let editVersion = $state(1);
  let revealOpen = $state(false);
  let revealed = $state<any>(null);
  let historyOpen = $state(false);
  let historySet = $state<any>(null);
  let historyItems = $state<any[]>([]);

  function entriesToRows(entries: Record<string, string> | undefined) {
    const rows = Object.entries(entries || {}).map(([key, value]) => ({ key, value: String(value) }));
    return rows.length ? rows : [{ key: "", value: "" }];
  }
  function rowsToEntries(rows: Array<{ key: string; value: string }>) {
    const entries: Record<string, string> = {};
    for (const row of rows) {
      const key = row.key.trim();
      if (!key) continue;
      entries[key] = row.value;
    }
    return entries;
  }
  function addRow(rows: Array<{ key: string; value: string }>) { rows = [...rows, { key: "", value: "" }]; return rows; }

  async function createSet() {
    if (!createName.trim()) return;
    const ok = await actions.createVaultSet({ name: createName.trim(), entries: rowsToEntries(createEntries) });
    if (ok) { createOpen = false; createName = ""; createEntries = [{ key: "", value: "" }]; }
  }
  async function openEdit(v: any) {
    editOpen = false;
    editEntriesLoaded = false;
    editEntriesOriginal = "";
    let entries: Record<string, string> | undefined;
    if (canReveal) {
      const data = await actions.revealVaultSet(v.uid);
      if (!data) { editing = null; return; }
      entries = data.entries || {};
    }
    editing = v;
    editName = v.name || "";
    editVersion = v.version || 1;
    editEntries = entriesToRows(entries);
    editEntriesOriginal = JSON.stringify(rowsToEntries(editEntries));
    editEntriesLoaded = !!canReveal;
    editOpen = true;
  }
  async function saveEdit() {
    if (!editing) return;
    const payload: any = { name: editName.trim() };
    if (canReveal && editEntriesLoaded) {
      const entries = rowsToEntries(editEntries);
      if (JSON.stringify(entries) !== editEntriesOriginal) payload.entries = entries;
    }
    const ok = await actions.updateVaultSet(editing.uid, payload, editVersion);
    if (ok) { editOpen = false; editing = null; editEntriesLoaded = false; editEntriesOriginal = ""; }
  }
  async function reveal(v: any) {
    const data = await actions.revealVaultSet(v.uid);
    if (data) { revealed = data; revealOpen = true; }
  }
  async function openHistory(v: any) {
    historySet = v;
    historyItems = await actions.vaultHistory(v.uid);
    historyOpen = true;
  }
  function rotate(v: any) { actions.confirmRotateVaultSet(v); }
  function remove(v: any) { actions.confirmDeleteVaultSet(v, () => { if (revealed?.uid === v.uid) { revealOpen = false; revealed = null; } if (historySet?.uid === v.uid) historyOpen = false; }); }
</script>

<ScreenHeader eyebrow="Coffre" title="Coffre de secrets" description="Secret sets chiffrés par MiniCloud : AES-256-GCM, AAD liée au coffre, rotation de clé et historique versionné." actionLabel={canWrite ? "Créer un coffre" : ""} onaction={canWrite ? () => (createOpen = true) : undefined} />

<SectionTabs items={[{"id": "platformServices", "label": "Services MiniCloud", "path": "/platform/services"}, {"id": "vpn", "label": "VPN", "path": "/vpn"}, {"id": "vault", "label": "Coffre", "path": "/vault"}, {"id": "platformMessagingDNS", "label": "Messagerie & DNS", "path": "/platform/messaging-dns"}, {"id": "platformActivity", "label": "Activité", "path": "/platform/activity"}, {"id": "platformSettings", "label": "Réglages", "path": "/platform/settings"}]} active="vault" onselect={(path) => actions.navigate(path)} />

<section class="panel panel-pad">
  {#if app.sectionLoading?.vault}<p class="muted">Chargement du coffre…</p>{/if}
  {#if !app.vaultSets.length}
    <EmptyState title="Aucun coffre" description="Créez un secret set pour stocker des identifiants, jetons ou notes structurées.">{#if canWrite}<button class="btn btn-primary" onclick={() => (createOpen = true)}>Créer un coffre</button>{/if}</EmptyState>
  {:else}
    <div class="table-wrap"><table class="table">
      <thead><tr><th>Coffre</th><th>Entrées</th><th>Clé</th><th>Version</th><th>Mis à jour</th><th></th></tr></thead>
      <tbody>
        {#each app.vaultSets as v}
          <tr>
            <td><strong>{v.name}</strong><div class="small muted mono">{v.uid}</div></td>
            <td>{v.entryCount}</td>
            <td><span class="tag">v{v.keyVersion}</span><div class="small muted mono">{String(v.keyFingerprint || "").slice(0, 12)}</div></td>
            <td>v{v.version}</td>
            <td class="small muted">{v.updatedAt ? new Date(v.updatedAt).toLocaleString("fr-FR") : "—"}</td>
            <td style="text-align:right"><div class="row" style="justify-content:flex-end;gap:.35rem">
              {#if canReveal}<button class="btn btn-sm" onclick={() => reveal(v)}>Révéler</button>{/if}
              {#if canWrite}<button class="btn btn-sm" onclick={() => openEdit(v)}>Modifier</button><button class="btn btn-sm" onclick={() => rotate(v)}>Rotation</button>{/if}
              <button class="btn btn-sm" onclick={() => openHistory(v)}>Historique</button>
              {#if canWrite}<button class="btn btn-sm btn-danger" onclick={() => remove(v)}>Supprimer</button>{/if}
            </div></td>
          </tr>
        {/each}
      </tbody>
    </table></div>
    <Pagination page={1} pageSize={app.vaultPage?.limit ?? 10} loaded={(app.vaultSets || []).length} total={app.vaultPage?.total ?? (app.vaultSets || []).length} hasMore={!!app.vaultPage?.hasMore} loading={!!app.sectionLoading?.vault} label="coffres" onloadmore={() => actions.loadMoreVault()} />
  {/if}
</section>

<Drawer open={createOpen} title="Créer un coffre" onclose={() => (createOpen = false)}>
  <div class="field"><label for="vault-name">Nom du coffre</label><input id="vault-name" class="input" bind:value={createName} placeholder="GitHub, Banque, Homelab…" /></div>
  <h3>Entrées</h3>
  {#each createEntries as row, index}
    <div class="row" style="align-items:flex-start;gap:.5rem;margin-bottom:.5rem">
      <div class="field" style="flex:1;margin:0"><label for={`vault-entry-key-${index}`}>Clé</label><input id={`vault-entry-key-${index}`} class="input mono vault-entry-key" bind:value={row.key} placeholder="username" /></div>
      <div class="field" style="flex:1;margin:0"><label for={`vault-entry-value-${index}`}>Valeur</label><input id={`vault-entry-value-${index}`} class="input mono vault-entry-value" type="password" bind:value={row.value} placeholder="••••••••" autocomplete="off" /></div>
    </div>
  {/each}
  <div class="row"><button class="btn btn-sm" onclick={() => (createEntries = addRow(createEntries))}>Ajouter une entrée</button></div>
  <div class="row" style="margin-top:1rem"><button class="btn btn-primary" onclick={createSet} disabled={app.busy || !createName.trim()}>Créer le coffre</button><button class="btn" onclick={() => (createOpen = false)}>Annuler</button></div>
</Drawer>

<Drawer open={editOpen} title={`Modifier · ${editing?.name || ""}`} onclose={() => (editOpen = false)}>
  <div class="field"><label for="vault-edit-name">Nom du coffre</label><input id="vault-edit-name" class="input" bind:value={editName} /></div>
  {#if canReveal}
    <h3>Entrées</h3>
    {#each editEntries as row, index}
      <div class="row" style="align-items:flex-start;gap:.5rem;margin-bottom:.5rem">
        <div class="field" style="flex:1;margin:0"><label for={`vault-edit-key-${index}`}>Clé</label><input id={`vault-edit-key-${index}`} class="input mono vault-edit-key" bind:value={row.key} /></div>
        <div class="field" style="flex:1;margin:0"><label for={`vault-edit-value-${index}`}>Valeur</label><input id={`vault-edit-value-${index}`} class="input mono vault-edit-value" type="password" bind:value={row.value} autocomplete="off" /></div>
      </div>
    {/each}
    <div class="row"><button class="btn btn-sm" onclick={() => (editEntries = addRow(editEntries))}>Ajouter une entrée</button></div>
  {:else}
    <p class="small muted">La permission <code>vault/reveal</code> est requise pour modifier les entrées ; seul le nom peut être changé.</p>
  {/if}
  <div class="row" style="margin-top:1rem"><button class="btn btn-primary" onclick={saveEdit} disabled={app.busy || !editName.trim()}>Enregistrer</button><button class="btn" onclick={() => (editOpen = false)}>Annuler</button></div>
</Drawer>

<Drawer open={revealOpen} title={`Coffre révélé · ${revealed?.name || ""}`} onclose={() => { revealOpen = false; revealed = null; }}>
  {#if revealed}
    <div class="small muted" style="margin-bottom:.75rem">Version {revealed.version} · clé v{revealed.keyVersion} · {revealed.entryCount} entrée(s)</div>
    <div class="table-wrap"><table class="table">
      <thead><tr><th>Clé</th><th>Valeur</th><th></th></tr></thead>
      <tbody>
        {#each Object.entries(revealed.entries || {}) as [key, value]}
          <tr><td class="mono">{key}</td><td class="mono">{value}</td><td style="text-align:right"><button class="btn btn-sm" onclick={() => actions.copy(String(value), key)}>Copier</button></td></tr>
        {/each}
      </tbody>
    </table></div>
    {#if !Object.keys(revealed.entries || {}).length}<p class="small muted">Aucune entrée.</p>{/if}
  {/if}
</Drawer>

<Drawer open={historyOpen} title={`Historique · ${historySet?.name || ""}`} onclose={() => (historyOpen = false)}>
  {#if historyItems.length}
    <div class="table-wrap"><table class="table">
      <thead><tr><th>Version</th><th>Raison</th><th>Clé</th><th>Entrées</th><th>Par</th><th>Date</th></tr></thead>
      <tbody>
        {#each historyItems as item}
          <tr><td>v{item.version}</td><td><span class="tag">{item.reason}</span></td><td>v{item.keyVersion}</td><td>{item.entryCount}</td><td class="mono small">{item.createdBy || "—"}</td><td class="small muted">{item.createdAt ? new Date(item.createdAt).toLocaleString("fr-FR") : "—"}</td></tr>
        {/each}
      </tbody>
    </table></div>
  {:else}<p class="small muted">Aucun historique.</p>{/if}
</Drawer>
