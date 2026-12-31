<script lang="ts">
  import { onMount } from "svelte";
  import PageHeader from "../components/PageHeader.svelte";
  import SectionTabs from "../components/SectionTabs.svelte";
  import StatusTag from "../components/StatusTag.svelte";
  import CopyValue from "../components/CopyValue.svelte";
  import QrButton from "../components/QrButton.svelte";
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
  import MessageBrokerPanel from "../components/service-detail/MessageBrokerPanel.svelte";
  import { isResolvedEndpoint } from "../serviceAccess";
  let { ctrl }: { ctrl: any } = $props();
  const app = $derived(ctrl.app);
  const actions = $derived(ctrl.actions);
  const sharedServiceIds = ["chat", "meet", "drive", "vpn", "git", "gotify", "ntfy", "dbstudio", "broker"];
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
    const resolved = (svc.endpoints || []).find((endpoint: any) => isResolvedEndpoint(endpoint)) || "";
    if (lastSelectedId !== svc.id) {
      lastSelectedId = svc.id;
      selectedEndpoint = resolved;
    } else if (!selectedEndpoint || !isResolvedEndpoint(selectedEndpoint)) {
      selectedEndpoint = resolved;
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

<PageHeader
  eyebrow="Plateforme · Services"
  title={selected?.name || "Service"}
  description={selected?.description || "Détail du service partagé MiniCloud."}
  actionLabel="Copier l'endpoint sélectionné"
  onaction={() => selectedEndpoint && isResolvedEndpoint(selectedEndpoint) && actions.copy(selectedEndpoint, "Endpoint")}
  actionDisabled={!selectedEndpoint || !isResolvedEndpoint(selectedEndpoint)}
>
  <button class="btn btn-sm" onclick={() => actions.navigate("/platform/services")}>Retour aux services</button>
</PageHeader>

<SectionTabs items={[{"id": "platformServices", "label": "Services MiniCloud", "path": "/platform/services"}, {"id": "vpn", "label": "VPN", "path": "/vpn"}, {"id": "vault", "label": "Coffres & clés", "path": "/vault"}, {"id": "platformMessagingDNS", "label": "Messagerie & DNS", "path": "/platform/messaging-dns"}, {"id": "platformActivity", "label": "Activité", "path": "/platform/activity"}, {"id": "platformSettings", "label": "Réglages", "path": "/platform/settings"}]} active="platformServices" onselect={(path) => actions.navigate(path)} />

{#if !selected}
  <div class="empty">
    <p><strong>Service introuvable.</strong></p>
    <button class="btn" onclick={() => actions.navigate("/platform/services")}>Retour aux services</button>
  </div>
{:else}
  <div class="panel panel-pad">
    <p class="eyebrow">Inspecteur</p>
    <dl class="kv">
      <dt>Identifiant</dt><dd class="mono break">{selected.id}</dd>
      <dt>Catégorie</dt><dd>{selected.category}</dd>
      <dt>Portée</dt><dd>{selected.scope || "platform"}</dd>
      {#if selected.capabilities?.length}<dt>Capacités</dt><dd>{#each selected.capabilities as c (c)}<StatusTag status="ok" label={c} />{/each}</dd>{/if}
    </dl>
    <div class="section-head mt-2">
      <h3>Endpoints</h3>
      {#if selected.endpointSource}<StatusTag status="ok" label={selected.endpointSource} />{/if}
    </div>
    <div class="stack gap-0">
      {#each selected.endpoints || [] as endpoint (endpoint)}
        {#if isResolvedEndpoint(endpoint)}
          <button class={`btn wrap endpoint-option ${selectedEndpoint === endpoint ? "is-selected" : ""}`} onclick={() => (selectedEndpoint = endpoint)}>
            <span class="mono small break">{endpoint}</span>
            {#if selectedEndpoint === endpoint}<StatusTag status="ok" label="Sélectionné" />{/if}
          </button>
        {:else}
          <div class="endpoint-option endpoint-template small muted">
            <span>Endpoint non configuré (template)</span>
            <span class="mono break">{endpoint}</span>
          </div>
        {/if}
      {/each}
    </div>
    {#if selectedEndpoint && isResolvedEndpoint(selectedEndpoint)}
      <div class="row mt-1" style="justify-content:space-between;align-items:center">
        <div class="guide-connection">
          <CopyValue value={selectedEndpoint} label="Endpoint sélectionné" />
          <QrButton value={selectedEndpoint} label="Endpoint sélectionné" />
        </div>
      </div>
    {/if}
    {#if selected.alternativeEndpoints?.length}
      <h3 class="mt-2">URLs alternatives</h3>
      <div class="stack gap-0">
        {#each selected.alternativeEndpoints as endpoint (endpoint)}
          {#if isResolvedEndpoint(endpoint)}
            <button class={`btn wrap endpoint-option ${selectedEndpoint === endpoint ? "is-selected" : ""}`} onclick={() => (selectedEndpoint = endpoint)}>
              <span class="mono small break">{endpoint}</span>
              {#if selectedEndpoint === endpoint}<StatusTag status="ok" label="Sélectionné" />{:else}<StatusTag status="" label="Alternative" />{/if}
            </button>
          {:else}
            <div class="endpoint-option endpoint-template small muted">
              <span>Endpoint non configuré (template)</span>
              <span class="mono break">{endpoint}</span>
            </div>
          {/if}
        {/each}
      </div>
    {/if}
  </div>

  {#if isSharedService}
    <div class="mt-2">
      <ServiceAccessPanel {ctrl} service={selected.id} />
    </div>
  {/if}

  <div class="panel panel-pad mt-2">
    <p class="eyebrow">Mon accès</p>
    <div class="row justify-between items-center">
      <span class="small">Droits effectifs pour {selected.name}</span>
      <StatusTag status={accessAllowed(selectedAccess) ? "active" : "required"} label={allowedLabel} />
    </div>
    {#if rights.length}
      <div class="row mt-1">
        {#each rights as right (right.key)}<StatusTag status="ok" label={right.label} />{/each}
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

  <MessageBrokerPanel {ctrl} service={selected} />

  <MeetServicePanel {ctrl} service={selected} />

  <DriveServicePanel {ctrl} service={selected} />

  {#if isSharedService}
    <SharedServiceConfigPanel {ctrl} service={selected} />
  {/if}

  <VpnServicePanel {ctrl} service={selected} />
{/if}
