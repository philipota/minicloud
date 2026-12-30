<script lang="ts">
  import { onMount } from "svelte";
  import ScreenHeader from "../components/ScreenHeader.svelte";
  import SectionTabs from "../components/SectionTabs.svelte";
  import ServiceAccessPanel from "../components/ServiceAccessPanel.svelte";
  import SharedAccountsPanel from "../components/service-detail/SharedAccountsPanel.svelte";
  import SharedServiceConfigPanel from "../components/service-detail/SharedServiceConfigPanel.svelte";
  import NotifyServicePanel from "../components/service-detail/NotifyServicePanel.svelte";
  import ChatServicePanel from "../components/service-detail/ChatServicePanel.svelte";
  import MeetServicePanel from "../components/service-detail/MeetServicePanel.svelte";
  import DriveServicePanel from "../components/service-detail/DriveServicePanel.svelte";
  import VpnServicePanel from "../components/service-detail/VpnServicePanel.svelte";
  import DbStudioPanel from "../components/service-detail/DbStudioPanel.svelte";
  import GitServicePanel from "../components/service-detail/GitServicePanel.svelte";
  let { ctrl }: { ctrl: any } = $props();
  const app = $derived(ctrl.app);
  const actions = $derived(ctrl.actions);
  const sharedServiceIds = ["chat", "meet", "drive", "vpn", "git", "gotify", "ntfy"];
  const selectedId = $derived(app.route?.service || "");
  const selected = $derived((app.platformServices || []).find((s: any) => s.id === selectedId));
  const selectedAccess = $derived((app.sharedAccess || []).find((a: any) => a.serviceId === selectedId));
  const isSharedService = $derived(sharedServiceIds.includes(selectedId));
  let selectedEndpoint = $state("");
  let lastSelectedId = "";

  onMount(() => {
    return () => actions.clearPlatformSecrets?.();
  });
  $effect(() => {
    const svc = selected;
    if (!svc) return;
    if (lastSelectedId !== svc.id) {
      lastSelectedId = svc.id;
      selectedEndpoint = svc.endpoints?.[0] || "";
    }
  });

  function accessAllowed(a: any) {
    return !!(a && (a.canUse || a.canCreate || a.canConnect || a.canManageOwn));
  }
  function accessLabel(a: any) {
    if (!a) return "Aucun accès";
    if (accessAllowed(a)) return "Accès autorisé";
    return "Permission requise";
  }
  function rightLabels(a: any) {
    const labels: { key: string; label: string }[] = [];
    if (a?.canUse) labels.push({ key: "use", label: "Utiliser" });
    if (a?.canCreate) labels.push({ key: "create", label: "Créer" });
    if (a?.canConnect) labels.push({ key: "connect", label: "Se connecter" });
    if (a?.canManageOwn) labels.push({ key: "own", label: "Gérer mes accès" });
    return labels;
  }
  const allowedLabel = $derived.by(() => accessLabel(selectedAccess));
  const rights = $derived.by(() => rightLabels(selectedAccess));
</script>

<ScreenHeader
  eyebrow="Plateforme · Services"
  title={selected?.name || "Service"}
  description={selected?.description || "Détail du service partagé MiniCloud."}
  actionLabel="Copier l'endpoint sélectionné"
  onaction={() => selectedEndpoint && actions.copy(selectedEndpoint, "Endpoint")}
  actionDisabled={!selectedEndpoint}
>
  <button class="btn btn-sm" onclick={() => actions.navigate("/platform/services")}>Retour aux services</button>
</ScreenHeader>

<SectionTabs items={[{"id": "platformServices", "label": "Services MiniCloud", "path": "/platform/services"}, {"id": "vpn", "label": "VPN", "path": "/vpn"}, {"id": "vault", "label": "Coffre", "path": "/vault"}, {"id": "platformMessagingDNS", "label": "Messagerie & DNS", "path": "/platform/messaging-dns"}, {"id": "platformActivity", "label": "Activité", "path": "/platform/activity"}, {"id": "platformSettings", "label": "Réglages", "path": "/platform/settings"}]} active="platformServices" onselect={(path) => actions.navigate(path)} />

{#if !selected}
  <div class="empty">
    <p><strong>Service introuvable.</strong></p>
    <button class="btn" onclick={() => actions.navigate("/platform/services")}>Retour aux services</button>
  </div>
{:else}
  <p class="eyebrow">Inspecteur</p>
  <h2>{selected.name}</h2>
  <p class="muted small">{selected.description}</p>
  <div class="panel panel-pad">
    <dl class="kv">
      <dt>Identifiant</dt><dd class="mono">{selected.id}</dd>
      <dt>Catégorie</dt><dd>{selected.category}</dd>
      <dt>Portée</dt><dd>{selected.scope || "platform"}</dd>
      {#if selected.capabilities?.length}<dt>Capacités</dt><dd>{#each selected.capabilities as c}<span class="tag">{c}</span>{/each}</dd>{/if}
    </dl>
    <div class="section-head" style="margin-top:1rem">
      <h3>Endpoints</h3>
      {#if selected.endpointSource}<span class="tag">{selected.endpointSource}</span>{/if}
    </div>
    <div class="stack" style="gap:6px">
      {#each selected.endpoints || [] as endpoint}
        <button class="btn wrap" style={`justify-content:space-between;text-align:left;width:100%;${selectedEndpoint === endpoint ? "border-color:var(--accent)" : ""}`} onclick={() => (selectedEndpoint = endpoint)}>
          <span class="mono small">{endpoint}</span>
          {#if selectedEndpoint === endpoint}<span class="tag ok">Sélectionné</span>{/if}
        </button>
      {/each}
    </div>
    {#if selected.alternativeEndpoints?.length}
      <h3 style="margin-top:1rem">URLs alternatives</h3>
      <div class="stack" style="gap:6px">
        {#each selected.alternativeEndpoints as endpoint}
          <button class="btn wrap" style={`justify-content:space-between;text-align:left;width:100%;${selectedEndpoint === endpoint ? "border-color:var(--accent)" : ""}`} onclick={() => (selectedEndpoint = endpoint)}>
            <span class="mono small">{endpoint}</span>
            {#if selectedEndpoint === endpoint}<span class="tag ok">Sélectionné</span>{:else}<span class="tag">Alternative</span>{/if}
          </button>
        {/each}
      </div>
    {/if}
  </div>

  {#if ["chat", "meet", "drive", "vpn"].includes(selected.id)}
    <div style="margin-top:1rem">
      <ServiceAccessPanel {ctrl} service={selected.id} />
    </div>
  {/if}

  <div class="panel panel-pad" style="margin-top:1rem">
    <p class="eyebrow">Mon accès</p>
    <div class="row" style="justify-content:space-between;align-items:center">
      <span class="small">Droits effectifs pour {selected.name}</span>
      <span class={`tag ${accessAllowed(selectedAccess) ? "ok" : "warn"}`}>{allowedLabel}</span>
    </div>
    {#if rights.length}
      <div class="row" style="margin-top:.5rem">
        {#each rights as right}<span class="tag ok">{right.label}</span>{/each}
      </div>
    {/if}
  </div>

  <DbStudioPanel {ctrl} service={selected} />

  {#if isSharedService}
    <SharedAccountsPanel {ctrl} service={selected} />
  {/if}

  <GitServicePanel {ctrl} service={selected} endpoint={selectedEndpoint} />

  <NotifyServicePanel {ctrl} service={selected} />

  <ChatServicePanel {ctrl} service={selected} />

  <MeetServicePanel {ctrl} service={selected} />

  <DriveServicePanel {ctrl} service={selected} />

  {#if isSharedService}
    <SharedServiceConfigPanel {ctrl} service={selected} />
  {/if}

  <VpnServicePanel {ctrl} service={selected} />
{/if}
