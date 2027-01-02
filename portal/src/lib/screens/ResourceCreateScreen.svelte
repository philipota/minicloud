<script lang="ts">
  import ScreenHeader from "../components/ScreenHeader.svelte";
  import FilterSelect from "../components/FilterSelect.svelte";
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
  let gitResource = $state("");
  let labels = $state("linux,podman,paas");
  let capacity = $state(1);
  let imageRef = $state("");
  let releaseRepo = $state("");
  let releaseForge = $state("");
  let releaseAsset = $state("release.json");
  let serviceConnectors = $state("");
  let probePath = $state("");
  let imagePullSecret = $state("");
  const selected = $derived((app.catalog || []).find((rt: any) => rt.provider === provider && rt.kind === type));
  const isPipelinesAgent = $derived(provider === "pipelines" && type === "agent");
  const isWorkload = $derived((provider === "compute" && type === "container-app") || (provider === "web" && type === "static"));
  const plans = $derived(selected?.plans || []);
  const groups = $derived((app.allGroups || []).filter((g: any) => g.project === project || g.projectUid === project));
  const typeOptions = $derived((app.catalog || []).map((rt: any) => ({
    value: `${rt.provider}/${rt.kind}`,
    label: `${rt.name} · ${rt.service || rt.provider} v${rt.serviceVersion || "2026.1"}`,
    keywords: `${rt.provider} ${rt.kind} ${rt.service || ""} ${rt.description || ""}`,
  })));
  const projectOptions = $derived((app.projects || []).map((p: any) => ({ value: p.name, label: p.name, keywords: p.uid || "" })));
  const groupOptions = $derived(groups.map((g: any) => ({ value: g.name, label: g.name, keywords: `${g.uid || ""} ${g.project || ""}` })));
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
  function selectType(value: any) {
    const next = String(value || "");
    const idx = next.indexOf("/");
    if (idx < 0) return;
    provider = next.slice(0, idx);
    type = next.slice(idx + 1);
    const rt = (app.catalog || []).find((x: any) => x.provider === provider && x.kind === type);
    plan = rt?.plans?.[0]?.name || "small";
  }
  async function submit(e: Event) {
    e.preventDefault();
    createdUid = "";
    let effectiveSpec = spec;
    if (exposure || customHost.trim() || isPipelinesAgent || isWorkload) {
      try {
        const parsed = JSON.parse(spec || "{}");
        if (exposure) parsed.exposure = exposure;
        if (exposure === "public" && customHost.trim()) parsed.host = customHost.trim();
        if (isPipelinesAgent) {
          if (gitResource.trim()) parsed.git = gitResource.trim();
          const parsedLabels = labels.split(",").map((x) => x.trim()).filter(Boolean);
          if (parsedLabels.length) parsed.labels = parsedLabels;
          parsed.capacity = Math.max(1, Number(capacity) || 1);
        }
        if (isWorkload) {
          if (imageRef.trim()) parsed.image = imageRef.trim();
          if (releaseRepo.trim()) {
            const release = typeof parsed.release === "object" && parsed.release ? parsed.release : {};
            release.forge = releaseForge.trim() || release.forge || "git";
            release.repository = releaseRepo.trim();
            release.asset = releaseAsset.trim() || release.asset || "release.json";
            parsed.release = release;
          }
          if (serviceConnectors.trim()) {
            try { parsed.serviceConnectors = JSON.parse(serviceConnectors); } catch { parsed.serviceConnectors = serviceConnectors.trim(); }
          }
          if (probePath.trim()) {
            const probes = typeof parsed.probes === "object" && parsed.probes ? parsed.probes : {};
            probes.path = probePath.trim();
            parsed.probes = probes;
          }
          if (imagePullSecret.trim()) parsed.imagePullSecret = imagePullSecret.trim();
        }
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
    <FilterSelect id="res-type" ariaLabel="Type de ressource" placeholder="Choisir un type…" value={`${provider}/${type}`} options={typeOptions} onchange={selectType} />
    {#if selected?.description}<p class="muted small">{selected.description}</p>{/if}
  </div>
  <div class="grid cols-2">
    <div class="field"><label for="res-project">Projet</label><FilterSelect id="res-project" ariaLabel="Projet" placeholder="Sélectionner un projet" bind:value={project} options={projectOptions} /></div>
    <div class="field"><label for="res-group">Groupe de ressources</label><FilterSelect id="res-group" ariaLabel="Groupe de ressources" placeholder="Sélectionner un groupe" bind:value={group} options={groupOptions} /></div>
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
  {#if isPipelinesAgent}
    <div class="panel panel-pad">
      <p class="eyebrow">MiniCloud Pipelines Agent (PaaS)</p>
      <div class="grid cols-2">
        <div class="field"><label for="res-agent-git">Ressource dev/git appariée</label><input id="res-agent-git" class="input mono" bind:value={gitResource} placeholder="git" /><p class="small muted">Un agent PaaS ne peut cibler que le dev/git du projet.</p></div>
        <div class="field"><label for="res-agent-capacity">Concurrence</label><input id="res-agent-capacity" class="input" type="number" min="1" max="64" bind:value={capacity} /></div>
        <div class="field"><label for="res-agent-labels">Labels</label><input id="res-agent-labels" class="input mono" bind:value={labels} placeholder="linux,podman,paas" /></div>
      </div>
    </div>
  {/if}
  {#if isWorkload}
    <div class="panel panel-pad">
      <p class="eyebrow">Contrat workload OCI</p>
      <div class="grid cols-2">
        <div class="field"><label for="res-workload-image">Image OCI épinglée (ou release)</label><input id="res-workload-image" class="input mono" bind:value={imageRef} placeholder="registry.home.lab/acme/prod/app@sha256:…" /><p class="small muted">Image et release sont mutuellement exclusives ; laisser vide si release est renseignée.</p></div>
        <div class="field"><label for="res-workload-pull">Secret de pull externe</label><input id="res-workload-pull" class="input mono" bind:value={imagePullSecret} placeholder="registry-pull" /></div>
        <div class="field"><label for="res-workload-forge">Release · forge</label><input id="res-workload-forge" class="input mono" bind:value={releaseForge} placeholder="git" /></div>
        <div class="field"><label for="res-workload-repo">Release · dépôt</label><input id="res-workload-repo" class="input mono" bind:value={releaseRepo} placeholder="owner/app" /></div>
        <div class="field"><label for="res-workload-asset">Release · asset</label><input id="res-workload-asset" class="input mono" bind:value={releaseAsset} placeholder="release.json" /></div>
        <div class="field"><label for="res-workload-probe">Probe readiness (chemin)</label><input id="res-workload-probe" class="input mono" bind:value={probePath} placeholder="/healthz" /></div>
      </div>
      <div class="field"><label for="res-workload-connectors">Service Connectors (JSON)</label><textarea id="res-workload-connectors" class="input mono" style="min-height:80px" bind:value={serviceConnectors} placeholder={"[{\"name\":\"db\",\"resource\":\"orders\"}]"} spellcheck="false"></textarea></div>
    </div>
  {/if}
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
