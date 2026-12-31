<script lang="ts">
  import PageHeader from "../components/PageHeader.svelte";
  import SectionTabs from "../components/SectionTabs.svelte";
  import EmptyState from "../components/EmptyState.svelte";
  import ErrorState from "../components/ErrorState.svelte";
  import LoadingState from "../components/LoadingState.svelte";
  import StatusTag from "../components/StatusTag.svelte";
  let { ctrl }: { ctrl: any } = $props();
  const app = $derived(ctrl.app);
  const actions = $derived(ctrl.actions);
  const canManage = $derived(actions.can("settingsManage"));
  let draft = $state<Record<string, any>>({});
  let advancedJson = $state("{}");
  let advancedError = $state("");
  const sectionNames = $derived(Object.keys(app.settings || {}));
  const meta = $derived(app.settings?.[app.settingsSection] || {});
  const properties = $derived(meta?.schema?.properties || {});
  const secretFields = $derived(meta?.secretFields || {});
  function resetDraft() {
    const value = { ...(app.settingsDoc?.value || {}) };
    for (const name of Object.keys(secretFields)) delete value[name];
    draft = value;
    advancedJson = JSON.stringify(value, null, 2);
    advancedError = "";
  }
  $effect(() => {
    if (app.settingsDoc) resetDraft();
  });
  $effect(() => {
    if (!app.settingsSection || !app.settings?.[app.settingsSection]) {
      const first = sectionNames.includes("identity") ? "identity" : sectionNames[0];
      if (first && app.settingsDoc?.section !== first) void actions.loadSettingsSection(first);
    } else if (!app.settingsDoc) {
      void actions.loadSettingsSection(app.settingsSection);
    }
  });
  function applyAdvanced() {
    advancedError = "";
    try {
      const parsed = JSON.parse(advancedJson);
      if (!parsed || Array.isArray(parsed) || typeof parsed !== "object") throw new Error("objet JSON requis");
      draft = parsed;
    } catch (e: any) { advancedError = e.message || "JSON invalide"; }
  }
  async function save() {
    await actions.saveSettingsSection(app.settingsSection, draft, app.settingsDoc?.version ?? 0);
  }
  function typeOf(name: string) {
    return properties?.[name]?.type || "string";
  }
  function setDraft(name: string, value: any) { draft = { ...draft, [name]: value }; }
</script>

<PageHeader eyebrow="Plateforme" title="Réglages" description="Configuration par section ; les champs secrets sont en écriture seule. Les rôles non autorisés disposent d'une vue en lecture seule." actionLabel={canManage ? "Enregistrer les modifications" : ""} onaction={canManage ? save : undefined} actionDisabled={app.busy || !app.settingsDoc}>
  {#if canManage && app.settingsDoc}<button class="btn" onclick={resetDraft} disabled={app.busy}>Annuler les modifications</button>{/if}
</PageHeader>

<SectionTabs items={[{"id": "platformServices", "label": "Services MiniCloud", "path": "/platform/services"}, {"id": "vpn", "label": "VPN", "path": "/vpn"}, {"id": "vault", "label": "Coffres & clés", "path": "/vault"}, {"id": "platformMessagingDNS", "label": "Messagerie & DNS", "path": "/platform/messaging-dns"}, {"id": "platformActivity", "label": "Activité", "path": "/platform/activity"}, {"id": "platformSettings", "label": "Réglages", "path": "/platform/settings"}]} active="platformSettings" onselect={(path) => actions.navigate(path)} />

<div class="grid cols-2">
  <section class="panel panel-pad">
    <h2>Sections</h2>
    {#if !sectionNames.length}
      <EmptyState title="Aucune section de réglage" description="Aucune configuration n'est disponible pour ce tenant." />
    {:else}
      <div class="nav" role="list">
        {#each sectionNames as name}
          <button class={app.settingsSection === name ? "active" : ""} aria-current={app.settingsSection === name ? "page" : undefined} onclick={() => actions.loadSettingsSection(name)}>
            <strong>{name}</strong><div class="small muted">{app.settings[name]?.title || ""}</div>
          </button>
        {/each}
      </div>
    {/if}
  </section>
  <section class="panel panel-pad">
    <div class="row justify-between"><h2>{app.settingsSection}</h2><StatusTag status={canManage ? "active" : "required"} label={`v${app.settingsDoc?.version ?? 0}`} /></div>
    {#if app.settingsLoading || (sectionNames.length && !app.settingsDoc && !app.error)}
      <LoadingState label="Chargement de la section…" compact />
    {:else if !app.settingsDoc && app.errorStatus === 403}
      <ErrorState message={`Accès refusé (403) : ${app.error}`} onretry={() => actions.loadSettingsSection(app.settingsSection)} />
    {:else if !app.settingsDoc && app.error}
      <ErrorState message={app.error} onretry={() => actions.loadSettingsSection(app.settingsSection)} />
    {:else if !app.settingsDoc}
      <EmptyState title="Aucune section chargée" description="Sélectionnez une section de réglage à afficher." />
    {:else}
      {#if !canManage}<div class="alert small mb-1" role="status">Lecture seule : permission de gestion des réglages requise.</div>{/if}
      <div class="form-grid">
        {#each Object.entries(properties) as [name]}
          {#if typeOf(name) === "boolean"}
            <label class="row small"><input type="checkbox" checked={!!draft[name]} onchange={(e) => setDraft(name, (e.currentTarget as HTMLInputElement).checked)} /> {name}</label>
          {:else if secretFields[name]}
            <div class="field"><label for={`setting-${name}`}>{name} (secret en écriture seule)</label><input id={`setting-${name}`} class="input" type="password" placeholder="Laisser vide pour ne pas modifier" oninput={(e) => setDraft(name, (e.currentTarget as HTMLInputElement).value)} /></div>
          {:else}
            <div class="field">
              <label for={`setting-${name}`}>{name}</label>
              {#if typeOf(name) === "integer"}
                <input id={`setting-${name}`} class="input" type="number" value={draft[name] ?? ""} oninput={(e) => setDraft(name, Number((e.currentTarget as HTMLInputElement).value))} />
              {:else}
                <input id={`setting-${name}`} class="input mono" value={draft[name] ?? ""} oninput={(e) => setDraft(name, (e.currentTarget as HTMLInputElement).value)} />
              {/if}
              {#if properties[name]?.description}<p class="small muted">{properties[name].description}</p>{/if}
            </div>
          {/if}
        {/each}
      </div>
      <details class="mt-2">
        <summary class="small muted">JSON avancé</summary>
        <div class="form-grid mt-1">
          <textarea class="input mono advanced-json" bind:value={advancedJson} spellcheck="false" aria-label="JSON avancé"></textarea>
          {#if advancedError}<div class="alert alert-error" role="alert">{advancedError}</div>{/if}
          <div><button class="btn btn-sm" type="button" onclick={applyAdvanced}>Utiliser ce JSON</button></div>
        </div>
      </details>
    {/if}
  </section>
</div>
