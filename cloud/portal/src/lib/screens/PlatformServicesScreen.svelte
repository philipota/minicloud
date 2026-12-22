<script lang="ts">
  import ScreenHeader from "../components/ScreenHeader.svelte";
  let { ctrl }: { ctrl: any } = $props();
  const app = $derived(ctrl.app);
  const actions = $derived(ctrl.actions);
  let selectedId = $state("");
  let selectedEndpoint = $state("");
  const categories = $derived.by(() => {
    const map = new Map<string, any[]>();
    for (const svc of app.platformServices || []) {
      const key = svc.category || "Autres";
      if (!map.has(key)) map.set(key, []);
      map.get(key)!.push(svc);
    }
    return Array.from(map.entries());
  });
  const selected = $derived((app.platformServices || []).find((s: any) => s.id === selectedId));
  $effect(() => {
    if (!selectedId && app.platformServices?.length) {
      selectedId = app.platformServices[0].id;
      selectedEndpoint = app.platformServices[0].endpoints?.[0] || "";
    }
  });
  function selectService(svc: any) {
    selectedId = svc.id;
    selectedEndpoint = svc.endpoints?.[0] || "";
  }
</script>

<ScreenHeader eyebrow="Plateforme" title="Services MiniCloud" description="Services communs partagés hors souscription et leurs points d'accès." actionLabel="Copier l'endpoint sélectionné" onaction={() => selectedEndpoint && actions.copy(selectedEndpoint, "Endpoint")} actionDisabled={!selectedEndpoint} />

<div class="grid cols-2">
  <section class="panel panel-pad">
    <h2>Services communs</h2>
    {#if !categories.length}<div class="empty">Aucun service commun.</div>{/if}
    <div class="stack">
      {#each categories as [category, services]}
        <div>
          <p class="eyebrow">{category}</p>
          <div class="stack" style="gap:6px">
            {#each services as svc}
              <button class="result-row btn wrap" style={`text-align:left;justify-content:space-between;width:100%;${selectedId === svc.id ? "border-color:var(--accent)" : ""}`} onclick={() => selectService(svc)}>
                <span><strong>{svc.name}</strong><div class="small muted">{svc.description}</div></span>
                <span class="tag">{svc.shared ? "Partagé" : "Service"}</span>
              </button>
            {/each}
          </div>
        </div>
      {/each}
    </div>
  </section>
  <section class="panel panel-pad">
    {#if !selected}
      <div class="empty">Sélectionnez un service pour voir ses endpoints.</div>
    {:else}
      <p class="eyebrow">Inspecteur</p>
      <h2>{selected.name}</h2>
      <p class="muted small">{selected.description}</p>
      <dl class="kv">
        <dt>Identifiant</dt><dd class="mono">{selected.id}</dd>
        <dt>Catégorie</dt><dd>{selected.category}</dd>
        <dt>Portée</dt><dd>{selected.scope || "platform"}</dd>
        {#if selected.capabilities?.length}<dt>Capacités</dt><dd>{#each selected.capabilities as c}<span class="tag">{c}</span>{/each}</dd>{/if}
      </dl>
      <h3 style="margin-top:1rem">Endpoints</h3>
      <div class="stack" style="gap:6px">
        {#each selected.endpoints || [] as endpoint}
          <button class="btn wrap" style={`justify-content:space-between;text-align:left;width:100%;${selectedEndpoint === endpoint ? "border-color:var(--accent)" : ""}`} onclick={() => (selectedEndpoint = endpoint)}>
            <span class="mono small">{endpoint}</span>
            {#if selectedEndpoint === endpoint}<span class="tag ok">Sélectionné</span>{/if}
          </button>
        {/each}
      </div>
    {/if}
  </section>
</div>
