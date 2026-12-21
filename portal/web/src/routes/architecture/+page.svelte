<script lang="ts">
  import { onMount } from "svelte";
  import { apiFetch, errorMessage, type ArchEdge, type ArchNode, type ArchitectureData } from "#lib/api";
  import { edgeTouches, neighborIds } from "#lib/architecture";
  import { safeURL } from "#lib/format";
  import { startPolling } from "#lib/poll";
  import EmptyState from "#lib/components/EmptyState.svelte";
  import ErrorPanel from "#lib/components/ErrorPanel.svelte";
  import Icon from "#lib/components/Icon.svelte";
  import Skeleton from "#lib/components/Skeleton.svelte";
  import StatusBadge from "#lib/components/StatusBadge.svelte";

  const archifyViews = {
    context: {
      label: "Contexte",
      src: "/architecture/archify/context",
      caption: "Contexte et frontières : acteurs, blocs Edge, Identité & PKI, Applications, Données et Exploitation.",
    },
    logical: {
      label: "Blocs logiques",
      src: "/architecture/archify/logical",
      caption: "Blocs logiques détaillés : Edge & TLS, Identité & SSO, Portail & proxys, Applications, Données, Messagerie et Exploitation.",
    },
    deployment: {
      label: "Déploiement détaillé",
      src: "/architecture/archify",
      caption: "Déploiement détaillé : SSO, passkeys, proxys LLDAP/Artemis, flux OIDC et TLS, composants et unités.",
    },
    sso: {
      label: "Flux SSO & passkeys",
      src: "/architecture/archify/sso",
      caption: "Séquence SSO : connexion passkey (UV = 2 facteurs), session portail OIDC, puis LLDAP UI et console Artemis via les proxys SSO.",
    },
  } as const;

  type ArchifyView = keyof typeof archifyViews;

  let arch = $state<ArchitectureData | null>(null);
  let loading = $state(true);
  let refreshing = $state(false);
  let error = $state("");
  let selectedId = $state("");
  let archifyView = $state<ArchifyView>("deployment");
  let scale = $state(1);
  let tx = $state(0);
  let ty = $state(0);
  let svgEl: SVGSVGElement | undefined = $state();

  let dragging = false;
  let moved = false;
  let startPoint = { x: 0, y: 0, tx: 0, ty: 0 };

  const layerLabels: Record<string, string> = {
    acces: "Accès",
    edge: "Edge & réseau",
    identity: "Identité & PKI",
    apps: "Applications",
    data: "Données & hôte",
  };

  const selectedNode = $derived<ArchNode | undefined>(arch?.nodes.find((node) => node.id === selectedId));
  const neighbors = $derived<Set<string>>(selectedId && arch ? neighborIds(arch.edges, selectedId) : new Set());
  const activeEdges = $derived<Set<ArchEdge>>(
    arch && selectedId ? new Set(arch.edges.filter((edge) => edgeTouches(edge, selectedId))) : new Set<ArchEdge>(),
  );
  const activeView = $derived(archifyViews[archifyView]);

  function applyTransform() {
    if (svgEl) {
      const viewport = svgEl.querySelector("#arch-viewport");
      if (viewport) viewport.setAttribute("transform", `translate(${tx} ${ty}) scale(${scale})`);
    }
  }

  function zoomAt(factor: number, clientX: number, clientY: number) {
    if (!svgEl) return;
    const rect = svgEl.getBoundingClientRect();
    const vb = svgEl.viewBox.baseVal;
    const next = Math.max(0.55, Math.min(2.6, scale * factor));
    const x = ((clientX - rect.left) / rect.width) * vb.width;
    const y = ((clientY - rect.top) / rect.height) * vb.height;
    tx = x - (x - tx) * (next / scale);
    ty = y - (y - ty) * (next / scale);
    scale = next;
    applyTransform();
  }

  function zoomCenter(factor: number) {
    if (!svgEl) return;
    const rect = svgEl.getBoundingClientRect();
    zoomAt(factor, rect.left + rect.width / 2, rect.top + rect.height / 2);
  }

  function resetView() {
    scale = 1;
    tx = 0;
    ty = 0;
    applyTransform();
  }

  function onwheel(event: WheelEvent) {
    event.preventDefault();
    zoomAt(event.deltaY < 0 ? 1.12 : 1 / 1.12, event.clientX, event.clientY);
  }

  function onpointerdown(event: PointerEvent) {
    const target = event.target as Element | null;
    if (target?.closest?.(".arch-node")) return;
    dragging = true;
    moved = false;
    startPoint = { x: event.clientX, y: event.clientY, tx, ty };
    svgEl?.setPointerCapture(event.pointerId);
  }

  function onpointermove(event: PointerEvent) {
    if (!dragging || !svgEl) return;
    const rect = svgEl.getBoundingClientRect();
    const vb = svgEl.viewBox.baseVal;
    const dx = ((event.clientX - startPoint.x) / rect.width) * vb.width;
    const dy = ((event.clientY - startPoint.y) / rect.height) * vb.height;
    if (Math.abs(event.clientX - startPoint.x) > 3 || Math.abs(event.clientY - startPoint.y) > 3) moved = true;
    tx = startPoint.tx + dx;
    ty = startPoint.ty + dy;
    applyTransform();
  }

  function endDrag(event: PointerEvent) {
    if (!dragging) return;
    dragging = false;
    if (svgEl?.hasPointerCapture(event.pointerId)) svgEl.releasePointerCapture(event.pointerId);
  }

  function onSvgClick(event: MouseEvent) {
    if (moved) {
      moved = false;
      return;
    }
    const target = event.target as Element | null;
    if (!target?.closest?.(".arch-node")) selectedId = "";
  }

  function selectNode(node: ArchNode) {
    selectedId = node.id;
    if (typeof window !== "undefined") {
      const url = new URL(window.location.href);
      url.searchParams.set("select", node.id);
      window.history.replaceState(null, "", url.pathname + url.search);
    }
  }

  function onNodeKeydown(event: KeyboardEvent, node: ArchNode) {
    if (event.key === "Enter" || event.key === " ") {
      event.preventDefault();
      selectNode(node);
    }
  }

  function nodeLedClass(node: ArchNode): string {
    if (node.unit) return `node-${node.unit_class || "muted"}`;
    if (node.health_id) return `node-${node.health_class || "muted"}`;
    return "node-muted";
  }

  function nodeTone(value: string | undefined): "ok" | "danger" | "warn" | "muted" {
    if (value === "ok" || value === "danger" || value === "warn") return value;
    return "muted";
  }

  async function load(force = false) {
    if (refreshing) return;
    if (force) refreshing = true;
    try {
      arch = await apiFetch<ArchitectureData>("/api/v1/architecture");
      error = "";
      selectedId = new URLSearchParams(window.location.search).get("select") || selectedId;
      queueMicrotask(applyTransform);
    } catch (err) {
      error = errorMessage(err, "Architecture indisponible.");
    } finally {
      loading = false;
      refreshing = false;
    }
  }

  onMount(() => {
    void load(false);
    return startPolling(() => load(false), 30_000);
  });
</script>

<div class="page-head">
  <div>
    <p class="eyebrow">Topologie</p>
    <h1>Architecture</h1>
    <p class="muted">Vue interactive du mini-cloud : accès, edge, identité/PKI, applications, données et hôte.</p>
  </div>
  <div class="head-actions">
    <button type="button" class="btn btn-secondary" onclick={() => load(true)} disabled={refreshing} aria-busy={refreshing}>
      {#if refreshing}<span class="spinner" aria-hidden="true"></span>{:else}<Icon name="refresh" />{/if}
      Rafraîchir
    </button>
    <a class="btn btn-secondary" href="/architecture/archify" target="_blank" rel="noopener noreferrer">
      Vue Archify <Icon name="external" />
    </a>
  </div>
</div>

{#if loading}
  <div class="architecture-layout">
    <div class="panel panel-pad"><Skeleton className="h-[32rem] w-full" /></div>
    <div class="panel panel-pad"><Skeleton className="h-5 w-32" /><div class="mt-4 space-y-2"><Skeleton className="h-3 w-full" /><Skeleton className="h-3 w-4/5" /></div></div>
  </div>
{:else if error}
  <ErrorPanel message={error} title="Architecture indisponible" onretry={() => load(true)} />
{:else if arch}
  <div class={`architecture-layout ${selectedId ? "has-selection" : ""}`} data-architecture>
    <section class="arch-canvas" aria-label="Schéma d'architecture">
      <div class="arch-toolbar" role="group" aria-label="Zoom">
        <button type="button" class="btn btn-secondary btn-sm" aria-label="Zoom arrière" onclick={() => zoomCenter(1 / 1.2)}>−</button>
        <button type="button" class="btn btn-secondary btn-sm" aria-label="Réinitialiser le zoom" onclick={resetView}>100 %</button>
        <button type="button" class="btn btn-secondary btn-sm" aria-label="Zoom avant" onclick={() => zoomCenter(1.2)}>+</button>
      </div>
      <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
      <svg
        bind:this={svgEl}
        id="architecture-svg"
        class="arch-svg"
        viewBox={`0 0 ${arch.width} ${arch.height}`}
        role="application"
        aria-label="Architecture globale du système"
        onwheel={onwheel}
        onpointerdown={onpointerdown}
        onpointermove={onpointermove}
        onpointerup={endDrag}
        onpointercancel={endDrag}
        onclick={onSvgClick}
        onkeydown={(event) => { if (event.key === "Escape") selectedId = ""; }}
      >
        <defs>
          <marker id="arch-arrow" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse">
            <path d="M 0 0 L 10 5 L 0 10 z" class="arch-arrow-head"></path>
          </marker>
        </defs>
        <g id="arch-viewport" transform={`translate(${tx} ${ty}) scale(${scale})`}>
          {#each arch.layers as layer (layer.id)}
            <g class="arch-layer">
              <rect x={layer.x} y={layer.y} width={layer.w} height={layer.h} rx="16"></rect>
              <text x={layer.x} y={layer.y} dx="14" dy="24">{layer.label}</text>
            </g>
          {/each}
          <g class="arch-edges">
            {#each arch.edges as edge, index (`${edge.from}-${edge.to}-${index}`)}
              <g class={`arch-edge-group edge-kind-${edge.kind} ${activeEdges.has(edge) ? "is-active" : ""}`} data-edge-from={edge.from} data-edge-to={edge.to}>
                <title>{edge.label}</title>
                <path class="arch-edge" d={edge.path} marker-end="url(#arch-arrow)"></path>
                <text class="arch-edge-label" x={edge.mid_x} y={edge.mid_y}>{edge.label}</text>
              </g>
            {/each}
          </g>
          <g class="arch-nodes">
            {#each arch.nodes as node (node.id)}
              <g
                class={`arch-node ${selectedId === node.id ? "is-selected" : ""} ${neighbors.has(node.id) ? "is-neighbor" : ""}`}
                data-node-id={node.id}
                tabindex="0"
                role="button"
                aria-label={`${node.label} — ${node.subtitle}`}
                onclick={(event) => { event.stopPropagation(); selectNode(node); }}
                onkeydown={(event) => onNodeKeydown(event, node)}
              >
                <rect x={node.x} y={node.y} width={node.w} height={node.h} rx="12"></rect>
                <text class="arch-node-title" x={node.x} y={node.y} dx="14" dy="24">{node.label}</text>
                <text class="arch-node-sub" x={node.x} y={node.y} dx="14" dy="43">{node.subtitle}</text>
                {#if node.unit || node.health_id}
                  <circle
                    class={`arch-led ${nodeLedClass(node)}`}
                    cx="0"
                    cy="0"
                    r="5"
                    transform={`translate(${node.x} ${node.y}) translate(${node.w - 17} 16)`}
                  ></circle>
                {/if}
              </g>
            {/each}
          </g>
        </g>
      </svg>
    </section>

    <aside class="panel arch-inspector panel-pad" id="arch-details" aria-live="polite">
      {#if selectedNode}
        <p class="eyebrow mb-1">{layerLabels[selectedNode.layer] || selectedNode.layer}</p>
        <h2>{selectedNode.label}</h2>
        <p class="muted m-0 text-sm">{selectedNode.subtitle}</p>
        <p class="mt-3 mb-3 text-sm">{selectedNode.role}</p>
        <div class="flex flex-wrap gap-1.5">
          {#if selectedNode.health_id}
            <StatusBadge tone={nodeTone(selectedNode.health_class)} label={`HTTP : ${selectedNode.health_label || "Non testé"}`} />
          {/if}
          {#if selectedNode.unit}
            <StatusBadge tone={nodeTone(selectedNode.unit_class)} label={`systemd : ${selectedNode.unit_label || "Inconnu"}`} />
          {/if}
        </div>
        <dl class="kv mt-3">
          {#if selectedNode.unit}
            <dt>Unité systemd</dt>
            <dd><code class="mono text-xs">{selectedNode.unit}</code></dd>
          {/if}
          {#if safeURL(selectedNode.url_public)}
            <dt>URL publique</dt>
            <dd><a href={safeURL(selectedNode.url_public)} target="_blank" rel="noopener noreferrer">{safeURL(selectedNode.url_public)}</a></dd>
          {/if}
          {#if safeURL(selectedNode.url_internal)}
            <dt>URL interne</dt>
            <dd><a href={safeURL(selectedNode.url_internal)} target="_blank" rel="noopener noreferrer">{safeURL(selectedNode.url_internal)}</a></dd>
          {/if}
        </dl>
        {#if activeEdges.size > 0}
          <div class="mt-3">
            <p class="eyebrow mb-1.5">Connexions</p>
            <div class="flex flex-wrap gap-1.5">
              {#each [...activeEdges] as edge, index (`${edge.from}-${edge.to}-${index}`)}
                <button
                  type="button"
                  class="btn btn-secondary btn-sm"
                  onclick={() => {
                    const other = arch?.nodes.find((n) => n.id === (edge.from === selectedNode?.id ? edge.to : edge.from));
                    if (other) selectNode(other);
                  }}
                >
                  {edge.from === selectedNode.id ? `${edge.to} · ${edge.label}` : `${edge.from} · ${edge.label}`}
                </button>
              {/each}
            </div>
          </div>
        {/if}
        {#if selectedNode.service_exists && selectedNode.service_id}
          <a class="btn btn-primary btn-sm mt-4" href={`/services/${encodeURIComponent(selectedNode.service_id)}`}>Voir le service →</a>
        {:else}
          <p class="meta mt-3">Non lié à un service du catalogue.</p>
        {/if}
      {:else}
        <p class="eyebrow mb-1">Inspecteur</p>
        <h2>Détails</h2>
        <p class="muted m-0 text-sm">Cliquez sur un composant du schéma pour afficher son rôle, ses accès, son unité et son état. Utilisez les boutons ou la molette pour zoomer, et faites glisser le fond pour vous déplacer.</p>
      {/if}
    </aside>
  </div>

  <section class="section mt-5" aria-label="Architecture interactive Archify">
    <div class="panel">
      <div class="panel-header">
        <div>
          <h2>Vue Archify complète</h2>
          <span class="meta">{activeView.caption}</span>
        </div>
        <a class="text-xs font-semibold" href={activeView.src} target="_blank" rel="noopener noreferrer">Ouvrir en plein écran ↗</a>
      </div>
      <div class="panel-pad">
        <nav class="archify-levels mt-0" aria-label="Niveaux d'abstraction de l'architecture">
          {#each Object.entries(archifyViews) as [key, view]}
            <button
              type="button"
              class="btn btn-secondary btn-sm"
              data-archify-view={key}
              aria-pressed={archifyView === key ? "true" : "false"}
              onclick={() => (archifyView = key as ArchifyView)}
            >
              {view.label}
            </button>
          {/each}
        </nav>
        <iframe class="archify-frame" src={activeView.src} title={`Architecture interactive Archify — ${activeView.label}`} loading="lazy"></iframe>
      </div>
    </div>
  </section>
{:else}
  <EmptyState icon="architecture" title="Architecture vide" message="Aucune donnée d'architecture n'est disponible." />
{/if}
