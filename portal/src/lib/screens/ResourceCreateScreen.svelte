<script lang="ts">
  import ScreenHeader from "../components/ScreenHeader.svelte";
  let { ctrl }: { ctrl: any } = $props();
  const app = $derived(ctrl.app);
  const actions = $derived(ctrl.actions);
  const canWrite = $derived(actions.can("resourcesWrite"));
  let project = $state("");
  let group = $state("");
  let provider = $state("");
  let type = $state("");
  let name = $state("");
  let plan = $state("small");
  let exposure = $state("");
  let customHost = $state("");
  let spec = $state("{}");
  let createdUid = $state("");
  const selected = $derived((app.catalog || []).find((rt: any) => rt.provider === provider && rt.kind === type));
  const plans = $derived(selected?.plans || []);
  const groups = $derived((app.allGroups || []).filter((g: any) => g.project === project || g.projectUid === project));
  $effect(() => {
    if (!provider && app.catalog?.length) {
      const rt = app.catalog[0];
      provider = rt.provider;
      type = rt.kind;
      plan = rt.plans?.[0]?.name || "small";
    }
    if (!project && app.projects?.length) project = app.projects[0].name;
    if ((!group || !groups.some((g: any) => g.name === group)) && groups.length) group = groups[0].name;
  });
  function selectType(e: Event) {
    const value = (e.currentTarget as HTMLSelectElement).value;
    const idx = value.indexOf("/");
    provider = value.slice(0, idx);
    type = value.slice(idx + 1);
    const rt = (app.catalog || []).find((x: any) => x.provider === provider && x.kind === type);
    plan = rt?.plans?.[0]?.name || "small";
  }
  async function submit(e: Event) {
    e.preventDefault();
    createdUid = "";
    let effectiveSpec = spec;
    if (exposure || customHost.trim()) {
      try {
        const parsed = JSON.parse(spec || "{}");
        if (exposure) parsed.exposure = exposure;
        if (exposure === "public" && customHost.trim()) parsed.host = customHost.trim();
        effectiveSpec = JSON.stringify(parsed);
      } catch {
        // Laisse actions.createResource signaler le JSON invalide.
      }
    }
    const uid = await actions.createResource({ project, group, provider, type, name, plan, spec: effectiveSpec });
    if (uid) { createdUid = uid; name = ""; }
  }
</script>

<ScreenHeader eyebrow="Ressources" title="Créer une ressource" description="Choisissez un type, configurez l'essentiel puis créez la ressource." />

{#if !canWrite}
  <div class="alert">Permission insuffisante pour créer une ressource.</div>
{:else}
<form class="panel panel-pad form-grid" onsubmit={submit} style="max-width:760px">
  <div class="field">
    <label for="res-type">Type de ressource</label>
    <select id="res-type" class="input" value={`${provider}/${type}`} onchange={selectType}>
      {#each app.catalog || [] as rt}<option value={`${rt.provider}/${rt.kind}`}>{rt.name} · {rt.service || rt.provider} v{rt.serviceVersion || "2026.1"}</option>{/each}
    </select>
    {#if selected?.description}<p class="muted small">{selected.description}</p>{/if}
  </div>
  <div class="grid cols-2">
    <div class="field"><label for="res-project">Projet</label><select id="res-project" class="input" bind:value={project}>{#each app.projects || [] as p}<option value={p.name}>{p.name}</option>{/each}</select></div>
    <div class="field"><label for="res-group">Groupe de ressources</label><select id="res-group" class="input" bind:value={group}>{#each groups as g}<option value={g.name}>{g.name}</option>{/each}</select></div>
    <div class="field"><label for="res-name">Nom</label><input id="res-name" class="input mono" bind:value={name} required placeholder="orders" /></div>
    <div class="field"><label for="res-plan">Plan</label><select id="res-plan" class="input" bind:value={plan}>{#each plans as p}<option value={p.name}>{p.name}</option>{/each}</select></div>
    <div class="field"><label for="res-exposure">Exposition</label><select id="res-exposure" class="input" bind:value={exposure}>
      <option value="">Selon la spécification JSON</option>
      <option value="private">Privée</option>
      <option value="public">Publique</option>
    </select></div>
    {#if exposure === "public"}
      <div class="field"><label for="res-host">Domaine public personnalisé</label><input id="res-host" class="input mono" bind:value={customHost} placeholder="app.customer-a.example" />
        <p class="muted small">Le domaine doit pointer vers l’ingress MiniCloud et être unique sur la plateforme.</p></div>
    {/if}
  </div>
  {#if !app.projects?.length}<p class="alert">Créez d'abord un projet et un groupe de ressources dans Organisation.</p>{/if}
  <details>
    <summary class="small muted">Options avancées (spec JSON)</summary>
    <div class="field" style="margin-top:.75rem"><label for="res-spec">Spécification</label><textarea id="res-spec" class="input mono" style="min-height:180px" bind:value={spec} spellcheck="false"></textarea></div>
  </details>
  {#if createdUid}
    <div class="alert alert-ok" role="status">Ressource créée. <button class="link-btn" onclick={() => actions.openResource(createdUid)}>Ouvrir la ressource</button></div>
  {/if}
  <div class="row"><button class="btn btn-primary" type="submit" disabled={app.busy || !name.trim() || !type || !project || !group}>Créer la ressource</button><button class="btn" type="button" onclick={() => actions.navigate("/resources")}>Annuler</button></div>
</form>
{/if}
