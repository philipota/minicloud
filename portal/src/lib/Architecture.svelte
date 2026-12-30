<script lang="ts">
  import FilterSelect from "./components/FilterSelect.svelte";
  type ArchNode = {
    id: string;
    kind: string;
    uid?: string;
    name: string;
    label?: string;
    subtitle?: string;
    provider?: string;
    type?: string;
    plan?: string;
    location?: string;
    exposure?: string;
    provisioningState?: string;
    health?: string;
    subscription?: string;
    subscriptionUid?: string;
    project?: string;
    resourceGroup?: string;
    projectUid?: string;
    groupUid?: string;
    tags?: Record<string, string>;
    outputs?: Record<string, any>;
    endpoints?: ArchEndpoint[];
  };
  type ArchEndpoint = { name: string; address: string; protocol?: string; visibility: string; tls?: boolean; source?: string };
  type ArchEdge = { id: string; from: string; to: string; kind: string; label?: string };
  type ArchGraph = {
    tenantUid: string;
    tenant: string;
    nodes: ArchNode[];
    edges: ArchEdge[];
    summary: Record<string, number>;
  };

  let {
    graph = null,
    loading = false,
    selectedId = "",
    mode = "logical",
    onModeChange,
    onSelect,
    onOpenResource,
    onOpenType,
    onOpenGroup,
    onRefresh,
  }: {
    graph?: ArchGraph | null;
    loading?: boolean;
    selectedId?: string;
    mode?: "logical" | "cloud";
    onModeChange: (mode: "logical" | "cloud") => void;
    onSelect: (id: string) => void;
    onOpenResource: (uid: string) => void;
    onOpenType: (provider: string, kind: string) => void;
    onOpenGroup: (project: string, group: string) => void;
    onRefresh?: () => void;
  } = $props();

  let query = $state("");
  let projectFilter = $state("all");
  let scale = $state(1);
  let tx = $state(0);
  let ty = $state(0);
  let svgEl: SVGSVGElement | undefined = $state();
  let dragging = false;
  let moved = false;
  let dragStart = { x: 0, y: 0, tx: 0, ty: 0 };

  const NODE_W = 224;
  const NODE_H = 88;
  const NODE_GAP = 12;
  const GROUP_W = 256;
  const GROUP_HEADER = 44;
  const GROUP_PAD = 16;
  const GROUP_GAP = 18;
  const GROUPS_PER_ROW = 4;
  const PROJECT_HEADER = 50;
  const PROJECT_PAD = 16;
  const PROJECT_GAP = 28;
  const TENANT_W = 226;
  const TENANT_H = 48;
  const MARGIN = 24;

  const projects = $derived((graph?.nodes ?? []).filter((n) => n.kind === "project").sort((a, b) => a.name.localeCompare(b.name, "fr")));
  const projectFilterOptions = $derived([
    { value: "all", label: "Tous les projets", keywords: "all tous" },
    ...projects.map((p) => ({ value: p.uid, label: p.name, keywords: `${p.uid || ""} ${p.subtitle || ""}` })),
  ]);
  const subscriptionName = $derived((graph?.nodes ?? []).find((n) => n.kind === "subscription")?.name || "default");
  const visibleEdges = $derived((graph?.edges ?? []).filter((e) => e.kind !== "contains"));
  const selectedNode = $derived.by(() => {
    if (!graph || !selectedId) return undefined;
    return graph.nodes.find((n) => n.id === selectedId || n.uid === selectedId);
  });
  const neighborIds = $derived.by(() => {
    const out = new Set<string>();
    if (!selectedNode) return out;
    for (const edge of visibleEdges) {
      if (edge.from === selectedNode.id) out.add(edge.to);
      if (edge.to === selectedNode.id) out.add(edge.from);
    }
    return out;
  });
  const activeEdgeIds = $derived.by(() => {
    const out = new Set<string>();
    if (!selectedNode) return out;
    for (const edge of visibleEdges) {
      if (edge.from === selectedNode.id || edge.to === selectedNode.id) out.add(edge.id);
    }
    return out;
  });
  const searchMatches = $derived.by(() => {
    const q = query.trim().toLowerCase();
    const out = new Set<string>();
    if (!q || !graph) return out;
    for (const node of graph.nodes) {
      const haystack = [
        node.name, node.uid, node.label, node.subtitle, node.kind, node.provider, node.type,
        node.plan, node.project, node.resourceGroup, node.provisioningState, node.health,
        ...Object.entries(node.tags || {}).flat(),
      ].filter(Boolean).join(" ").toLowerCase();
      if (haystack.includes(q)) out.add(node.id);
    }
    return out;
  });
  const layout = $derived.by(() => buildLayout(graph, projectFilter));
  const edgeLayouts = $derived.by(() => buildEdgeLayouts(visibleEdges, layout));
  const selectedConnections = $derived.by(() => {
    const out: { edge: ArchEdge; other: ArchNode }[] = [];
    if (!selectedNode || !graph) return out;
    for (const edge of visibleEdges) {
      if (edge.from === selectedNode.id || edge.to === selectedNode.id) {
        const otherId = edge.from === selectedNode.id ? edge.to : edge.from;
        const other = graph.nodes.find((n) => n.id === otherId);
        if (other) out.push({ edge, other });
      }
    }
    return out;
  });
  const selectedChildren = $derived.by(() => {
    if (!selectedNode || !graph) return [];
    if (selectedNode.kind === "tenant") return graph.nodes.filter((n) => n.kind === "project");
    if (selectedNode.kind === "project") return graph.nodes.filter((n) => n.kind === "resource_group" && n.projectUid === selectedNode.uid);
    if (selectedNode.kind === "resource_group") return graph.nodes.filter((n) => n.kind === "resource" && n.groupUid === selectedNode.uid);
    return [];
  });
  const selectedOutputs = $derived(Object.entries(selectedNode?.outputs || {}).slice(0, 8));
  const selectedTags = $derived(Object.entries(selectedNode?.tags || {}));
  const cloudProjects = $derived.by(() => buildCloudProjects(graph, projectFilter));
  const cloudFlow = $derived.by(() => {
    const all = cloudProjects.flatMap((p: any) => [...p.publicResources, ...p.privateResources]);
    return {
      edge: all.filter((n: ArchNode) => resourceZone(n) === "public").length,
      private: all.filter((n: ArchNode) => resourceZone(n) === "private").length,
    };
  });
  const cloudRegion = $derived.by(() => {
    const locations = [...new Set((graph?.nodes ?? []).filter((n) => n.kind === "resource").map((n) => n.location).filter(Boolean))] as string[];
    return locations.length ? locations.join(" / ") : "local";
  });

  function iconKind(provider = "", type = "") {
    if (provider === "cloud") return "cloud";
    if (provider === "compute") return "compute";
    if (provider === "sql" || provider === "db") return "database";
    if (provider === "storage") return "storage";
    if (provider === "security") return "security";
    if (provider === "messaging") return "messaging";
    if (provider === "network") return type === "vpn" ? "vpn" : "network";
    if (provider === "dev") return "git";
    if (provider === "notify") return "notify";
    if (provider === "web") return "web";
    return "service";
  }
  function iconPath(provider = "", type = "") {
    switch (iconKind(provider, type)) {
      case "compute": return "M4 5h16a1 1 0 0 1 1 1v10a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V6a1 1 0 0 1 1-1z M8 20h8 M12 17v3";
      case "database": return "M4 6c0-1.7 3.6-3 8-3s8 1.3 8 3-3.6 3-8 3-8-1.3-8-3z M4 6v6c0 1.7 3.6 3 8 3s8-1.3 8-3V6 M4 12v6c0 1.7 3.6 3 8 3s8-1.3 8-3v-6";
      case "storage": return "M4 7h16l-1.5 13h-13L4 7z M4 7l3-4h10l3 4 M9 12h6";
      case "security": return "M12 3l8 3v6c0 5-3.4 8.1-8 9-4.6-.9-8-4-8-9V6l8-3z M9.5 12l1.8 1.8 3.6-3.8";
      case "messaging": return "M4 6h16v12H4z M4 7l8 6 8-6";
      case "network": return "M12 3a9 9 0 100 18 9 9 0 000-18z M3 12h18 M12 3c3 3 3 15 0 18 M12 3c-3 3-3 15 0 18";
      case "vpn": return "M6 11h12v9H6z M8 11V8a4 4 0 018 0v3";
      case "git": return "M6 7a2 2 0 100-4 2 2 0 000 4z M6 21a2 2 0 100-4 2 2 0 000 4z M18 10a2 2 0 100-4 2 2 0 000 4z M6 7v10 M6 12c0-3 4-3 10-3";
      case "notify": return "M18 9a6 6 0 10-12 0c0 6-2 7-2 7h16s-2-1-2-7 M10 20a2 2 0 004 0";
      case "web": return "M4 5h16v14H4z M4 9h16 M7 7h.01 M10 7h.01";
      case "cloud": return "M7 18h10a4 4 0 000-8 6 6 0 00-11.5 2.5A3 3 0 006 18z";
      default: return "M7 18h10a4 4 0 000-8 6 6 0 00-11.5 2.5A3 3 0 006 18z";
    }
  }
  function hasEndpointVisibility(node: ArchNode, visibility: string) {
    return (node.endpoints || []).some((ep) => ep.visibility === visibility);
  }
  function endpointCount(node: ArchNode, visibility: string) {
    return (node.endpoints || []).filter((ep) => ep.visibility === visibility).length;
  }
  function endpointBadgeText(node: ArchNode, visibility: string) {
    const count = endpointCount(node, visibility);
    if (!count) return "";
    const label = visibility === "public" ? "PUBLIC" : "PRIVÉ";
    return count > 1 ? `${label} ×${count}` : label;
  }
  function endpointBadgeWidth(node: ArchNode, visibility: string) {
    return endpointBadgeText(node, visibility).length > 7 ? 62 : 52;
  }
  function endpointBadgeX(node: ArchNode, visibility: string, baseX: number) {
    if (visibility === "private" && hasEndpointVisibility(node, "public")) {
      return baseX + endpointBadgeWidth(node, "public") + 5;
    }
    return baseX;
  }
  function endpointCenterX(node: ArchNode, visibility: string, baseX: number) {
    return endpointBadgeX(node, visibility, baseX) + endpointBadgeWidth(node, visibility) / 2;
  }
  function endpointSummary(node: ArchNode) {
    const pub = endpointCount(node, "public");
    const priv = endpointCount(node, "private");
    return [pub ? `${pub} public${pub > 1 ? "s" : ""}` : "", priv ? `${priv} privé${priv > 1 ? "s" : ""}` : ""].filter(Boolean).join(" · ");
  }
  function resourceZone(node: ArchNode) {
    const exposure = String(node.exposure || "").toLowerCase();
    if (exposure === "public") return "public";
    if (exposure === "private") return "private";
    const key = `${node.provider || ""}/${node.type || ""}`;
    if (["compute/container-app", "web/static", "network/dns-zone", "network/vpn"].includes(key)) return "public";
    return "private";
  }
  function buildCloudProjects(g: ArchGraph | null, filterProject: string) {
    if (!g) return [];
    const byId = new Map(g.nodes.map((n) => [n.id, n]));
    const allProjects = g.nodes.filter((n) => n.kind === "project").sort((a, b) => a.name.localeCompare(b.name, "fr"));
    const selected = filterProject === "all" ? allProjects : allProjects.filter((p) => p.uid === filterProject || p.name === filterProject);
    return selected.map((project) => {
      const resources = g.nodes
        .filter((n) => n.kind === "resource" && n.projectUid === project.uid)
        .sort((a, b) => a.name.localeCompare(b.name, "fr"));
      const relations = (g.edges || [])
        .filter((e) => e.kind !== "contains")
        .map((edge) => ({ edge, source: byId.get(edge.from), target: byId.get(edge.to) }))
        .filter((r) => r.source && r.target && r.source.projectUid === project.uid && r.target.projectUid === project.uid);
      const groupCount = new Set(resources.map((r) => r.groupUid).filter(Boolean)).size;
      return {
        node: project,
        publicResources: resources.filter((r) => resourceZone(r) === "public"),
        privateResources: resources.filter((r) => resourceZone(r) === "private"),
        relations,
        groupCount,
      };
    });
  }

  function buildLayout(g: ArchGraph | null, filterProject: string) {
    const result: any = { width: 520, height: 220, tenant: null, projects: [], nodesById: {} };
    if (!g) return result;
    const nodes = g.nodes;
    const tenant = nodes.find((n) => n.kind === "tenant");
    const allProjects = nodes.filter((n) => n.kind === "project").sort((a, b) => a.name.localeCompare(b.name, "fr"));
    const filteredProjects = filterProject === "all" ? allProjects : allProjects.filter((p) => p.uid === filterProject || p.name === filterProject);
    const groupsFor = (project: ArchNode) => nodes.filter((n) => n.kind === "resource_group" && n.projectUid === project.uid).sort((a, b) => a.name.localeCompare(b.name, "fr"));
    const resourcesFor = (group: ArchNode) => nodes.filter((n) => n.kind === "resource" && n.groupUid === group.uid).sort((a, b) => a.name.localeCompare(b.name, "fr"));

    const projectDrafts = filteredProjects.map((project) => {
      const groups = groupsFor(project);
      const groupDrafts = groups.map((group) => {
        const resources = resourcesFor(group);
        const contentH = resources.length ? resources.length * NODE_H + (resources.length - 1) * NODE_GAP : 52;
        return { node: group, resources, w: GROUP_W, h: GROUP_HEADER + contentH + GROUP_PAD, contentH };
      });
      const rows: typeof groupDrafts[] = [];
      for (let i = 0; i < groupDrafts.length; i += GROUPS_PER_ROW) {
        rows.push(groupDrafts.slice(i, i + GROUPS_PER_ROW));
      }
      let contentW = 0;
      let contentH = 0;
      for (const row of rows) {
        const rowW = row.length * GROUP_W + Math.max(0, row.length - 1) * GROUP_GAP;
        const rowH = Math.max(...row.map((item) => item.h), 84);
        contentW = Math.max(contentW, rowW);
        contentH += rowH;
      }
      contentH += Math.max(0, rows.length - 1) * GROUP_GAP;
      if (!groups.length) { contentW = 300; contentH = 86; }
      const width = Math.max(420, contentW + PROJECT_PAD * 2);
      const height = PROJECT_HEADER + contentH + PROJECT_PAD;
      return { node: project, rows, groups: groupDrafts, contentW, contentH, w: width, h: height };
    });
    const frameWidth = Math.max(520, ...projectDrafts.map((p) => p.w));
    const canvasW = frameWidth + MARGIN * 2;
    let cursorY = MARGIN;

    if (tenant) {
      const tenantBox = { node: tenant, x: MARGIN, y: cursorY, w: TENANT_W, h: TENANT_H };
      result.tenant = tenantBox;
      result.nodesById[tenant.id] = tenantBox;
      cursorY += TENANT_H + 34;
    } else {
      cursorY += 20;
    }

    for (const draft of projectDrafts) {
      const projectX = MARGIN;
      const projectY = cursorY;
      const projectW = frameWidth;
      const groupLayouts: any[] = [];
      let rowY = projectY + PROJECT_HEADER;
      for (const row of draft.rows) {
        let colX = projectX + PROJECT_PAD;
        for (const g of row) {
          const groupLayout = {
            node: g.node,
            x: colX,
            y: rowY,
            w: g.w,
            h: g.h,
            resources: [] as any[],
          };
          let resY = rowY + GROUP_HEADER;
          for (const resNode of g.resources) {
            const item = { node: resNode, x: colX + GROUP_PAD, y: resY, w: NODE_W, h: NODE_H };
            groupLayout.resources.push(item);
            result.nodesById[resNode.id] = item;
            resY += NODE_H + NODE_GAP;
          }
          groupLayouts.push(groupLayout);
          result.nodesById[g.node.id] = { node: g.node, x: colX, y: rowY, w: g.w, h: g.h };
          colX += GROUP_W + GROUP_GAP;
        }
        const rowH = Math.max(...row.map((item) => item.h), 84);
        rowY += rowH + GROUP_GAP;
      }
      result.projects.push({
        node: draft.node,
        x: projectX,
        y: projectY,
        w: projectW,
        h: draft.h,
        groups: groupLayouts,
        empty: draft.groups.length === 0,
      });
      result.nodesById[draft.node.id] = { node: draft.node, x: projectX, y: projectY, w: projectW, h: draft.h };
      cursorY += draft.h + PROJECT_GAP;
    }
    result.width = Math.max(canvasW, 620);
    result.height = Math.max(cursorY - PROJECT_GAP + MARGIN, 240);
    return result;
  }

  function buildEdgeLayouts(edges: ArchEdge[], lay: any) {
    const out: any[] = [];
    for (const edge of edges) {
      const a = lay.nodesById[edge.from];
      const b = lay.nodesById[edge.to];
      if (!a || !b) continue;
      let sx = 0, sy = 0, txp = 0, typ = 0;
      if (a.x + a.w <= b.x) {
        sx = a.x + a.w; sy = a.y + a.h / 2; txp = b.x; typ = b.y + b.h / 2;
      } else if (b.x + b.w <= a.x) {
        sx = a.x; sy = a.y + a.h / 2; txp = b.x + b.w; typ = b.y + b.h / 2;
      } else if (a.y < b.y) {
        sx = a.x + a.w / 2; sy = a.y + a.h; txp = b.x + b.w / 2; typ = b.y;
      } else {
        sx = a.x + a.w / 2; sy = a.y; txp = b.x + b.w / 2; typ = b.y + b.h;
      }
      const bend = Math.max(36, Math.abs(txp - sx) * 0.45 + Math.abs(typ - sy) * 0.2);
      const horizontal = Math.abs(txp - sx) >= Math.abs(typ - sy);
      const c1x = horizontal ? sx + (txp >= sx ? bend : -bend) : sx;
      const c1y = horizontal ? sy : sy + (typ >= sy ? bend : -bend);
      const c2x = horizontal ? txp + (txp >= sx ? -bend : bend) : txp;
      const c2y = horizontal ? typ : typ + (typ >= sy ? -bend : bend);
      const midX = (sx + 3 * c1x + 3 * c2x + txp) / 8;
      const midY = (sy + 3 * c1y + 3 * c2y + typ) / 8;
      out.push({
        edge,
        path: `M ${sx} ${sy} C ${c1x} ${c1y}, ${c2x} ${c2y}, ${txp} ${typ}`,
        labelX: midX,
        labelY: midY - 7,
      });
    }
    return out;
  }

  function kindLabel(kind: string) {
    return kind === "tenant" ? "Tenant" : kind === "project" ? "Projet" : kind === "resource_group" ? "Resource group" : "Composant";
  }
  function toneFor(node?: ArchNode) {
    if (!node) return "neutral";
    const health = String(node.health || "").toLowerCase();
    const state = String(node.provisioningState || "").toLowerCase();
    if (state === "failed" || health === "degraded") return "danger";
    if (health === "healthy" && state === "succeeded") return "ok";
    if (state || health) return "warn";
    return "neutral";
  }
  function errorTone(tone: string) {
    return tone === "ok" ? "ok" : tone === "warn" ? "warn" : tone === "danger" ? "danger" : "";
  }
  function isSearchDim(id: string) {
    if (!query.trim()) return false;
    return !searchMatches.has(id) && !neighborIds.has(id) && selectedId !== id;
  }
  function frameAncestor(node: ArchNode) {
    if (!selectedNode) return false;
    if (node.kind === "project" && selectedNode.projectUid && selectedNode.projectUid === node.uid) return true;
    if (node.kind === "resource_group" && selectedNode.groupUid && selectedNode.groupUid === node.uid) return true;
    return false;
  }
  function truncate(value: string, max: number) {
    return value.length > max ? value.slice(0, max - 1) + "…" : value;
  }
  function formatValue(value: any) {
    if (value && typeof value === "object") return JSON.stringify(value);
    return String(value ?? "");
  }
  function projectResourceCount(project: ArchNode) {
    return (graph?.nodes ?? []).filter((n) => n.kind === "resource" && n.projectUid === project.uid).length;
  }
  function groupResourceCount(group: ArchNode) {
    return (graph?.nodes ?? []).filter((n) => n.kind === "resource" && n.groupUid === group.uid).length;
  }

  function selectNode(node: ArchNode) {
    onSelect(node.id);
  }
  function onNodeKeydown(event: KeyboardEvent, node: ArchNode) {
    if (event.key === "Enter" || event.key === " ") {
      event.preventDefault();
      selectNode(node);
    }
  }
  function handleProjectFilter(next: string) {
    projectFilter = next;
    scale = 1; tx = 0; ty = 0;
    if (selectedNode && projectFilter !== "all" && selectedNode.project && selectedNode.project !== projectFilter) {
      onSelect("");
    }
  }
  function clearSelection() {
    if (selectedId) onSelect("");
  }

  function clientToSvg(clientX: number, clientY: number) {
    if (!svgEl) return { x: 0, y: 0 };
    const ctm = svgEl.getScreenCTM();
    if (!ctm) return { x: 0, y: 0 };
    const pt = svgEl.createSVGPoint();
    pt.x = clientX;
    pt.y = clientY;
    const mapped = pt.matrixTransform(ctm.inverse());
    return { x: mapped.x, y: mapped.y };
  }
  function zoomAt(factor: number, pivotX: number, pivotY: number) {
    const next = Math.max(0.35, Math.min(2.8, scale * factor));
    tx = pivotX - (pivotX - tx) * (next / scale);
    ty = pivotY - (pivotY - ty) * (next / scale);
    scale = next;
  }
  function zoomCenter(factor: number) {
    if (!svgEl) return;
    const rect = svgEl.getBoundingClientRect();
    const pivot = clientToSvg(rect.left + rect.width / 2, rect.top + rect.height / 2);
    zoomAt(factor, pivot.x, pivot.y);
  }
  function resetView() {
    scale = 1; tx = 0; ty = 0;
  }
  function onWheel(event: WheelEvent) {
    event.preventDefault();
    if (!svgEl) return;
    const pivot = clientToSvg(event.clientX, event.clientY);
    zoomAt(event.deltaY < 0 ? 1.12 : 1 / 1.12, pivot.x, pivot.y);
  }
  function onPointerDown(event: PointerEvent) {
    const target = event.target as Element | null;
    if (target?.closest?.(".arch-node, .arch-frame-head, .arch-tenant")) return;
    dragging = true;
    moved = false;
    const start = clientToSvg(event.clientX, event.clientY);
    dragStart = { x: start.x, y: start.y, tx, ty };
    svgEl?.setPointerCapture(event.pointerId);
  }
  function onPointerMove(event: PointerEvent) {
    if (!dragging || !svgEl) return;
    const current = clientToSvg(event.clientX, event.clientY);
    if (Math.abs(current.x - dragStart.x) > 2 || Math.abs(current.y - dragStart.y) > 2) moved = true;
    tx = dragStart.tx + (current.x - dragStart.x);
    ty = dragStart.ty + (current.y - dragStart.y);
  }
  function endDrag(event: PointerEvent) {
    if (!dragging) return;
    dragging = false;
    if (svgEl?.hasPointerCapture(event.pointerId)) svgEl.releasePointerCapture(event.pointerId);
  }
  function onSvgClick(event: MouseEvent) {
    if (moved) { moved = false; return; }
    const target = event.target as Element | null;
    if (!target?.closest?.(".arch-node, .arch-frame-head, .arch-tenant")) clearSelection();
  }
</script>

{#snippet cloudIcon(provider: string, type: string)}
  <svg class="cloud-icon" viewBox="0 0 24 24" aria-hidden="true"><path d={iconPath(provider || "", type || "")} /></svg>
{/snippet}

{#if loading && !graph}
  <div class="arch-layout">
    <div class="panel panel-pad"><div class="empty">Chargement de l'architecture…</div></div>
  </div>
{:else if !graph}
  <div class="panel panel-pad">
    <div class="empty">Architecture indisponible. <button class="btn btn-sm" onclick={() => onRefresh?.()}>Réessayer</button></div>
  </div>
{:else}
  <div class="arch-layout {selectedNode ? 'has-selection' : ''}" data-architecture>
    <section class="arch-panel panel" aria-label="Schéma interactif de l'architecture">
      <div class="arch-mode-bar">
        <div class="arch-mode-switch" role="group" aria-label="Style de représentation">
          <button class={mode === "logical" ? "active" : ""} aria-pressed={mode === "logical"} onclick={() => onModeChange("logical")}>Plan logique</button>
          <button class={mode === "cloud" ? "active" : ""} aria-pressed={mode === "cloud"} onclick={() => onModeChange("cloud")}>Vue cloud</button>
        </div>
        <span class="muted small">{mode === "cloud" ? "Représentation cloud : région, VPC/VNet, sous-réseaux public/privé et flux." : "Vue topologique interactive : zoom, déplacement, dépendances et inspection."}</span>
      </div>
      <div class="arch-toolbar">
        <div class="arch-toolbar-main">
          <div class="field arch-search-field">
            <label class="sr-only" for="arch-search">Rechercher dans l'architecture</label>
            <input id="arch-search" class="input" placeholder="Filtrer par nom, UUID, type, tag…" bind:value={query} autocomplete="off" />
          </div>
          <div class="field arch-filter-field">
            <label class="sr-only" for="arch-project">Filtrer par projet</label>
            <FilterSelect id="arch-project" ariaLabel="Filtrer par projet" placeholder="Tous les projets" bind:value={projectFilter} options={projectFilterOptions} onchange={(next) => handleProjectFilter(String(next))} />
          </div>
          <span class="arch-count muted small" aria-live="polite">{graph.summary.resources} composant{graph.summary.resources === 1 ? "" : "s"} · {graph.summary.projects} projet{graph.summary.projects === 1 ? "" : "s"} · {graph.summary.relations} dépendance{graph.summary.relations === 1 ? "" : "s"}</span>
        </div>
        <div class="arch-toolbar-actions">
          {#if onRefresh}<button class="btn btn-sm" onclick={() => onRefresh()} disabled={loading}>{loading ? "Chargement…" : "Rafraîchir"}</button>{/if}
          {#if mode === "logical"}
            <div class="arch-zoom" role="group" aria-label="Contrôles de zoom">
              <button class="btn btn-sm" aria-label="Zoom arrière" title="Zoom arrière" onclick={() => zoomCenter(1 / 1.2)}>−</button>
              <button class="btn btn-sm arch-zoom-label" title="Réinitialiser le zoom" onclick={resetView}>{Math.round(scale * 100)} %</button>
              <button class="btn btn-sm" aria-label="Zoom avant" title="Zoom avant" onclick={() => zoomCenter(1.2)}>+</button>
            </div>
          {/if}
        </div>
      </div>
      {#if mode === "logical"}
        <div class="arch-legend" aria-label="Légende">
          <span><i class="arch-legend-dot tone-ok"></i>Sain</span>
          <span><i class="arch-legend-dot tone-warn"></i>En cours / à vérifier</span>
          <span><i class="arch-legend-dot tone-danger"></i>Échec / dégradé</span>
          <span><i class="arch-legend-line"></i>Dépendance / secret</span>
          <span class="muted arch-legend-hint">Molette pour zoomer · glisser le fond pour déplacer · cliquer un composant</span>
        </div>
      {/if}
      {#if mode === "logical"}
      <div class="arch-canvas-wrap">
        <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
        <svg
          bind:this={svgEl}
          class="arch-svg"
          viewBox={`0 0 ${layout.width} ${layout.height}`}
          role="application"
          aria-label={`Architecture du tenant ${graph.tenant}`}
          onwheel={onWheel}
          onpointerdown={onPointerDown}
          onpointermove={onPointerMove}
          onpointerup={endDrag}
          onpointercancel={endDrag}
          onclick={onSvgClick}
          onkeydown={(event) => { if (event.key === "Escape") clearSelection(); }}
        >
          <defs>
            <pattern id="arch-grid-pattern" width="24" height="24" patternUnits="userSpaceOnUse">
              <path d="M 24 0 L 0 0 0 24" class="arch-grid-line"></path>
            </pattern>
            <marker id="arch-arrow" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse">
              <path d="M 0 0 L 10 5 L 0 10 z" class="arch-arrow-head"></path>
            </marker>
          </defs>
          <rect x="0" y="0" width={layout.width} height={layout.height} fill="url(#arch-grid-pattern)"></rect>
          <g transform={`translate(${tx} ${ty}) scale(${scale})`}>
            <g class="arch-frames">
              {#each layout.projects as p (p.node.id)}
                <rect
                  x={p.x}
                  y={p.y}
                  width={p.w}
                  height={p.h}
                  rx="14"
                  class={`arch-project-frame ${selectedId === p.node.id ? "is-selected" : ""} ${frameAncestor(p.node) ? "is-ancestor" : ""}`}
                ></rect>
                {#each p.groups as g (g.node.id)}
                  <rect
                    x={g.x}
                    y={g.y}
                    width={g.w}
                    height={g.h}
                    rx="11"
                    class={`arch-group-frame ${selectedId === g.node.id ? "is-selected" : ""} ${frameAncestor(g.node) ? "is-ancestor" : ""}`}
                  ></rect>
                {/each}
              {/each}
            </g>

            <g class="arch-edges">
              {#each edgeLayouts as item (item.edge.id)}
                <g class={`arch-edge-group edge-kind-${item.edge.kind} ${activeEdgeIds.has(item.edge.id) ? "is-active" : ""}`}>
                  <title>{item.edge.label || item.edge.kind}</title>
                  <path d={item.path} class="arch-edge" marker-end="url(#arch-arrow)"></path>
                  {#if activeEdgeIds.has(item.edge.id)}
                    <text x={item.labelX} y={item.labelY} class="arch-edge-label">{truncate(item.edge.label || item.edge.kind, 38)}</text>
                  {/if}
                </g>
              {/each}
            </g>

            <g class="arch-frame-heads">
              {#each layout.projects as p (p.node.id)}
                <g
                  class={`arch-frame-head arch-selectable ${selectedId === p.node.id ? "is-selected" : ""}`}
                  role="button"
                  tabindex="0"
                  aria-label={`Projet ${p.node.name}`}
                  onclick={(event) => { event.stopPropagation(); selectNode(p.node); }}
                  onkeydown={(event) => onNodeKeydown(event, p.node)}
                >
                  <text x={p.x + 18} y={p.y + 25} class="arch-frame-title">Projet · {truncate(p.node.name, 34)}</text>
                  <text x={p.x + 18} y={p.y + 41} class="arch-frame-sub">Souscription {p.node.subscription || subscriptionName} · {projectResourceCount(p.node)} composant{projectResourceCount(p.node) === 1 ? "" : "s"} · {p.groups.length} groupe{p.groups.length === 1 ? "" : "s"}</text>
                </g>
                {#each p.groups as g (g.node.id)}
                  <g
                    class={`arch-frame-head arch-group-head arch-selectable ${selectedId === g.node.id ? "is-selected" : ""}`}
                    role="button"
                    tabindex="0"
                    aria-label={`Resource group ${g.node.name}`}
                    onclick={(event) => { event.stopPropagation(); selectNode(g.node); }}
                    onkeydown={(event) => onNodeKeydown(event, g.node)}
                  >
                    <text x={g.x + 14} y={g.y + 22} class="arch-frame-title">Resource group · {truncate(g.node.name, 22)}</text>
                    <text x={g.x + 14} y={g.y + 38} class="arch-frame-sub">{groupResourceCount(g.node)} composant{groupResourceCount(g.node) === 1 ? "" : "s"}</text>
                  </g>
                  {#if !g.resources.length}
                    <text x={g.x + g.w / 2} y={g.y + GROUP_HEADER + 25} text-anchor="middle" class="arch-empty-label">Aucun composant</text>
                  {/if}
                {/each}
              {/each}
            </g>

            <g class="arch-nodes">
              {#each layout.projects as p (p.node.id)}
                {#each p.groups as g (g.node.id)}
                  {#each g.resources as item (item.node.id)}
                    <g
                      class={`arch-node tone-${toneFor(item.node)} ${selectedId === item.node.id ? "is-selected" : ""} ${neighborIds.has(item.node.id) ? "is-neighbor" : ""} ${isSearchDim(item.node.id) ? "is-dim" : ""} ${searchMatches.has(item.node.id) ? "is-match" : ""}`}
                      data-node-id={item.node.id}
                      role="button"
                      tabindex="0"
                      aria-label={`${item.node.name} — ${item.node.label || item.node.subtitle || ""} — ${item.node.provisioningState || ""} ${item.node.health || ""}${endpointSummary(item.node) ? " — endpoints " + endpointSummary(item.node) : ""}`}
                      onclick={(event) => { event.stopPropagation(); selectNode(item.node); }}
                      onkeydown={(event) => onNodeKeydown(event, item.node)}
                    >
                      <rect x={item.x} y={item.y} width={item.w} height={item.h} rx="11" class="arch-node-card"></rect>
                      <rect x={item.x + 12} y={item.y + 14} width="4" height={item.h - 28} rx="2" class="arch-node-bar"></rect>
                      <text x={item.x + 25} y={item.y + 21} class="arch-node-name">{truncate(item.node.name, 23)}</text>
                      <text x={item.x + 25} y={item.y + 37} class="arch-node-type">{truncate(item.node.subtitle || item.node.label || "", 29)}</text>
                      <text x={item.x + 25} y={item.y + 52} class="arch-node-meta">{item.node.plan || "—"} · {item.node.provisioningState || "Pending"}{item.node.health ? ` · ${item.node.health}` : ""}</text>
                      <circle cx={item.x + item.w - 16} cy={item.y + 16} r="5" class="arch-led"></circle>
                      {#if hasEndpointVisibility(item.node, "public") || hasEndpointVisibility(item.node, "private")}
                        <g class="arch-node-endpoints">
                          {#if hasEndpointVisibility(item.node, "public")}
                            <g class="arch-ep-badge public">
                              <title>{endpointSummary(item.node)}</title>
                              <rect x={endpointBadgeX(item.node, "public", item.x + 24)} y={item.y + 62} width={endpointBadgeWidth(item.node, "public")} height="16" rx="8"></rect>
                              <text x={endpointCenterX(item.node, "public", item.x + 24)} y={item.y + 73.5} text-anchor="middle">{endpointBadgeText(item.node, "public")}</text>
                            </g>
                          {/if}
                          {#if hasEndpointVisibility(item.node, "private")}
                            <g class="arch-ep-badge private">
                              <title>{endpointSummary(item.node)}</title>
                              <rect x={endpointBadgeX(item.node, "private", item.x + 24)} y={item.y + 62} width={endpointBadgeWidth(item.node, "private")} height="16" rx="8"></rect>
                              <text x={endpointCenterX(item.node, "private", item.x + 24)} y={item.y + 73.5} text-anchor="middle">{endpointBadgeText(item.node, "private")}</text>
                            </g>
                          {/if}
                        </g>
                      {/if}
                    </g>
                  {/each}
                {/each}
              {/each}
            </g>

            {#if layout.tenant}
              <g
                class={`arch-tenant arch-selectable ${selectedId === layout.tenant.node.id ? "is-selected" : ""}`}
                role="button"
                tabindex="0"
                aria-label={`Tenant ${layout.tenant.node.name}`}
                onclick={(event) => { event.stopPropagation(); selectNode(layout.tenant.node); }}
                onkeydown={(event) => onNodeKeydown(event, layout.tenant.node)}
              >
                <rect x={layout.tenant.x} y={layout.tenant.y} width={layout.tenant.w} height={layout.tenant.h} rx="11" class="arch-tenant-card"></rect>
                <text x={layout.tenant.x + 14} y={layout.tenant.y + 20} class="arch-tenant-title">Tenant · {truncate(layout.tenant.node.name, 24)}</text>
                <text x={layout.tenant.x + 14} y={layout.tenant.y + 36} class="arch-tenant-sub">{graph.summary.projects} projet{graph.summary.projects === 1 ? "" : "s"} · {graph.summary.resources} composant{graph.summary.resources === 1 ? "" : "s"}</text>
              </g>
            {/if}

            {#if !layout.projects.length}
              <text x={layout.width / 2} y={layout.height / 2 + 20} text-anchor="middle" class="arch-empty-label">Aucun projet dans le tenant.</text>
            {/if}
          </g>
        </svg>
      </div>
      {:else}
        <div class="cloud-board-wrap">
          <div class="cloud-flow" aria-label="Flux d'accès type cloud">
            <div class="cloud-flow-node external"><span class="cloud-flow-icon">{@render cloudIcon("cloud", "")}</span><div><strong>Internet / Utilisateurs</strong><span>Accès externe</span></div></div>
            <span class="cloud-flow-arrow">HTTPS/TLS →</span>
            <div class="cloud-flow-node ingress"><span class="cloud-flow-icon">{@render cloudIcon("network", "")}</span><div><strong>Ingress TLS partagé</strong><span>Routage & certificats</span></div></div>
            <span class="cloud-flow-arrow">Routage →</span>
            <div class="cloud-flow-node edge"><span class="cloud-flow-icon">{@render cloudIcon("compute", "")}</span><div><strong>Applications & Edge</strong><span>{cloudFlow.edge} composant{cloudFlow.edge === 1 ? "" : "s"}</span></div></div>
            <span class="cloud-flow-arrow">Privé →</span>
            <div class="cloud-flow-node data"><span class="cloud-flow-icon">{@render cloudIcon("sql", "")}</span><div><strong>Données & Services</strong><span>{cloudFlow.private} composant{cloudFlow.private === 1 ? "" : "s"}</span></div></div>
          </div>

          <div class="cloud-region">
            <div class="cloud-region-head">
              <div class="row" style="gap:.6rem;align-items:center">
                <span class="cloud-region-icon">{@render cloudIcon("cloud", "")}</span>
                <div>
                  <div class="cloud-boundary-title">Souscription {subscriptionName} · Région · {cloudRegion}</div>
                  <div class="cloud-boundary-sub">Tenant {graph.tenant} · {graph.summary.projects} projet{graph.summary.projects === 1 ? "" : "s"} · {graph.summary.resources} composant{graph.summary.resources === 1 ? "" : "s"}</div>
                </div>
              </div>
              <span class="cloud-zone-badge">Zone · {cloudRegion}</span>
            </div>

            <div class="cloud-projects">
              {#each cloudProjects as project (project.node.id)}
                <section class={`cloud-vpc ${selectedId === project.node.id || selectedNode?.projectUid === project.node.uid ? "is-active" : ""}`} aria-label={`VPC ${project.node.name}`}>
                  <header class="cloud-vpc-head">
                    <div>
                      <div class="cloud-boundary-title cloud-vpc-title"><span class="cloud-vpc-icon">{@render cloudIcon("cloud", "")}</span>VPC / VNet · {project.node.name}</div>
                      <div class="cloud-boundary-sub">Projet MiniCloud · {project.publicResources.length + project.privateResources.length} composant{project.publicResources.length + project.privateResources.length === 1 ? "" : "s"} · {project.groupCount} resource group{project.groupCount === 1 ? "" : "s"}</div>
                    </div>
                    <button class="cloud-inspect-btn" onclick={() => selectNode(project.node)}>Inspecter</button>
                  </header>

                  <div class="cloud-subnets">
                    <div class="cloud-subnet public">
                      <div class="cloud-subnet-head">
                        <span class="cloud-subnet-dot"></span>
                        <div><strong>Sous-réseau public · Edge</strong><span>{project.publicResources.length} composant{project.publicResources.length === 1 ? "" : "s"} exposé{project.publicResources.length === 1 ? "" : "s"}</span></div>
                      </div>
                      <div class="cloud-cards">
                        {#each project.publicResources as node (node.id)}
                          <button
                            class={`cloud-card kind-${iconKind(node.provider || "", node.type || "")} tone-${toneFor(node)} ${selectedId === node.id ? "is-selected" : ""} ${neighborIds.has(node.id) ? "is-neighbor" : ""} ${isSearchDim(node.id) ? "is-dim" : ""} ${searchMatches.has(node.id) ? "is-match" : ""}`}
                            onclick={() => selectNode(node)}
                            aria-label={`${node.name} — ${node.label || node.subtitle || ""} — ${node.provisioningState || "Pending"}`}
                          >
                            <span class="cloud-card-icon">{@render cloudIcon(node.provider || "", node.type || "")}</span>
                            <span class="cloud-card-body">
                              <strong class="cloud-card-name">{truncate(node.name, 26)}</strong>
                              <span class="cloud-card-type">{node.label || node.subtitle || ""}</span>
                              <span class="cloud-card-meta"><i class="cloud-status-dot"></i>{node.resourceGroup || ""} · {node.plan || "—"} · {node.provisioningState || "Pending"}</span>
                              {#if node.endpoints?.length}
                                <span class="cloud-card-endpoints">
                                  {#each node.endpoints as ep (ep.visibility + ":" + ep.name + ":" + ep.address)}
                                    <span class={`cloud-endpoint ${ep.visibility}`} title={`${ep.name}${ep.protocol ? " · " + ep.protocol : ""}${ep.tls ? " · TLS" : ""} · ${ep.address}`}>{ep.visibility === "public" ? "PUBLIC" : "PRIVÉ"}{#if ep.tls} · TLS{/if} · {truncate(ep.name, 12)}</span>
                                  {/each}
                                </span>
                              {/if}
                            </span>
                          </button>
                        {/each}
                        {#if !project.publicResources.length}<div class="cloud-subnet-empty">Aucun composant exposé dans ce projet.</div>{/if}
                      </div>
                    </div>

                    <div class="cloud-subnet private">
                      <div class="cloud-subnet-head">
                        <span class="cloud-subnet-dot"></span>
                        <div><strong>Sous-réseau privé · Services</strong><span>{project.privateResources.length} composant{project.privateResources.length === 1 ? "" : "s"} interne{project.privateResources.length === 1 ? "" : "s"}</span></div>
                      </div>
                      <div class="cloud-cards">
                        {#each project.privateResources as node (node.id)}
                          <button
                            class={`cloud-card kind-${iconKind(node.provider || "", node.type || "")} tone-${toneFor(node)} ${selectedId === node.id ? "is-selected" : ""} ${neighborIds.has(node.id) ? "is-neighbor" : ""} ${isSearchDim(node.id) ? "is-dim" : ""} ${searchMatches.has(node.id) ? "is-match" : ""}`}
                            onclick={() => selectNode(node)}
                            aria-label={`${node.name} — ${node.label || node.subtitle || ""} — ${node.provisioningState || "Pending"}`}
                          >
                            <span class="cloud-card-icon">{@render cloudIcon(node.provider || "", node.type || "")}</span>
                            <span class="cloud-card-body">
                              <strong class="cloud-card-name">{truncate(node.name, 26)}</strong>
                              <span class="cloud-card-type">{node.label || node.subtitle || ""}</span>
                              <span class="cloud-card-meta"><i class="cloud-status-dot"></i>{node.resourceGroup || ""} · {node.plan || "—"} · {node.provisioningState || "Pending"}</span>
                              {#if node.endpoints?.length}
                                <span class="cloud-card-endpoints">
                                  {#each node.endpoints as ep (ep.visibility + ":" + ep.name + ":" + ep.address)}
                                    <span class={`cloud-endpoint ${ep.visibility}`} title={`${ep.name}${ep.protocol ? " · " + ep.protocol : ""}${ep.tls ? " · TLS" : ""} · ${ep.address}`}>{ep.visibility === "public" ? "PUBLIC" : "PRIVÉ"}{#if ep.tls} · TLS{/if} · {truncate(ep.name, 12)}</span>
                                  {/each}
                                </span>
                              {/if}
                            </span>
                          </button>
                        {/each}
                        {#if !project.privateResources.length}<div class="cloud-subnet-empty">Aucun service privé dans ce projet.</div>{/if}
                      </div>
                    </div>
                  </div>

                  {#if project.relations.length}
                    <div class="cloud-relations">
                      <span class="cloud-relations-label">Dépendances explicites</span>
                      {#each project.relations as rel (rel.edge.id)}
                        <button class="cloud-relation-chip" onclick={() => rel.target && selectNode(rel.target)} title={rel.edge.label || ""}>
                          {truncate(rel.source?.name || "", 16)} → {truncate(rel.target?.name || "", 16)} · {rel.edge.label || rel.edge.kind}
                        </button>
                      {/each}
                    </div>
                  {/if}
                </section>
              {/each}
              {#if !cloudProjects.length}
                <div class="cloud-empty">Aucun projet dans le tenant.</div>
              {/if}
            </div>
          </div>
        </div>
      {/if}
    </section>

    <aside class="panel panel-pad arch-inspector" id="arch-details" aria-live="polite">
      {#if selectedNode}
        <p class="eyebrow">{kindLabel(selectedNode.kind)}</p>
        <h2>{selectedNode.name}</h2>
        <p class="muted small arch-inspector-sub">{selectedNode.label || selectedNode.subtitle || ""}{#if selectedNode.label && selectedNode.subtitle && selectedNode.label !== selectedNode.subtitle} · {selectedNode.subtitle}{/if}</p>
        {#if selectedNode.kind === "resource"}
          <div class="row arch-status-row">
            <span class={`tag ${errorTone(toneFor(selectedNode))}`}>{selectedNode.provisioningState || "Pending"}</span>
            <span class="tag">{selectedNode.health || "santé inconnue"}</span>
            {#if selectedNode.plan}<span class="tag">{selectedNode.plan}</span>{/if}
          </div>
          {#if selectedNode.endpoints?.length}
            <h3 class="arch-inspector-title">Endpoints</h3>
            <div class="endpoint-list">
              {#each selectedNode.endpoints as ep (ep.visibility + ":" + ep.name + ":" + ep.address)}
                <div class="endpoint-row">
                  <div class="row">
                    <span class={`ep-pill ${ep.visibility}`}>{ep.visibility === "public" ? "PUBLIC" : "PRIVÉ"}</span>
                    {#if ep.tls}<span class="tag">TLS</span>{/if}
                    <strong>{ep.name}</strong>
                    {#if ep.protocol && ep.protocol !== ep.name}<span class="small muted">{ep.protocol}</span>{/if}
                  </div>
                  <code class="endpoint-address">{ep.address}</code>
                </div>
              {/each}
            </div>
          {/if}
        {/if}
        <dl class="kv arch-kv">
          {#if selectedNode.uid}<dt>UUID</dt><dd class="mono">{selectedNode.uid}</dd>{/if}
          {#if selectedNode.kind === "resource"}
            <dt>Type</dt><dd><button class="link-btn mono small" onclick={() => onOpenType(selectedNode!.provider || "", selectedNode!.type || "")}>{selectedNode.provider}/{selectedNode.type}</button></dd>
            <dt>Souscription</dt><dd>{selectedNode.subscription || subscriptionName}</dd>
            <dt>Projet / groupe</dt><dd>{selectedNode.project} / {selectedNode.resourceGroup}</dd>
            <dt>Plan</dt><dd>{selectedNode.plan || "—"}</dd>
          {:else if selectedNode.kind === "project"}
            <dt>Souscription</dt><dd>{selectedNode.subscription || subscriptionName}</dd>
            <dt>Resource groups</dt><dd>{selectedChildren.length}</dd>
            <dt>Composants</dt><dd>{projectResourceCount(selectedNode)}</dd>
          {:else if selectedNode.kind === "resource_group"}
            <dt>Souscription</dt><dd>{selectedNode.subscription || subscriptionName}</dd>
            <dt>Projet</dt><dd>{selectedNode.project || "—"}</dd>
            <dt>Composants</dt><dd>{groupResourceCount(selectedNode)}</dd>
          {:else if selectedNode.kind === "tenant"}
            <dt>Projets</dt><dd>{graph.summary.projects}</dd>
            <dt>Composants</dt><dd>{graph.summary.resources}</dd>
          {/if}
        </dl>

        {#if selectedOutputs.length}
          <h3 class="arch-inspector-title">Sorties</h3>
          <dl class="kv arch-kv">
            {#each selectedOutputs as [key, value]}<dt>{key}</dt><dd class="mono small">{formatValue(value)}</dd>{/each}
          </dl>
        {/if}

        {#if selectedTags.length}
          <h3 class="arch-inspector-title">Tags</h3>
          <div class="row">{#each selectedTags as [key, value]}<span class="tag">{key}={value}</span>{/each}</div>
        {/if}

        {#if selectedConnections.length}
          <h3 class="arch-inspector-title">Connexions</h3>
          <div class="arch-connections">
            {#each selectedConnections as item (item.edge.id)}
              <button class="result-row arch-connection" onclick={() => selectNode(item.other)}>
                <span><strong>{item.other.name}</strong><div class="small muted">{item.edge.label || item.edge.kind}</div></span>
                <span class="mono small muted">{item.other.kind === "resource" ? item.other.provider + "/" + item.other.type : kindLabel(item.other.kind)}</span>
              </button>
            {/each}
          </div>
        {/if}

        {#if selectedChildren.length}
          <h3 class="arch-inspector-title">{selectedNode.kind === "tenant" ? "Projets" : selectedNode.kind === "project" ? "Resource groups" : "Composants"}</h3>
          <div class="arch-connections">
            {#each selectedChildren as child (child.id)}
              <button class="result-row arch-connection" onclick={() => selectNode(child)}>
                <span><strong>{child.name}</strong><div class="small muted">{child.kind === "resource" ? `${child.provider}/${child.type} · ${child.provisioningState || "Pending"}` : child.subtitle || kindLabel(child.kind)}</div></span>
                <span class="small muted">{child.kind === "resource" ? child.health || "" : ""}</span>
              </button>
            {/each}
          </div>
        {/if}

        <div class="row arch-inspector-actions">
          {#if selectedNode.kind === "resource" && selectedNode.uid}
            <button class="btn btn-primary btn-sm" onclick={() => onOpenResource(selectedNode!.uid!)}>Ouvrir le composant</button>
          {/if}
          {#if selectedNode.kind === "resource" && selectedNode.project && selectedNode.resourceGroup}
            <button class="btn btn-sm" onclick={() => onOpenGroup(selectedNode!.project!, selectedNode!.resourceGroup!)}>Voir le groupe</button>
          {:else if selectedNode.kind === "project" && selectedNode.name}
            <button class="btn btn-sm" onclick={() => onOpenGroup(selectedNode!.name!, "")}>Voir le projet</button>
          {:else if selectedNode.kind === "resource_group" && selectedNode.project && selectedNode.resourceGroup}
            <button class="btn btn-sm" onclick={() => onOpenGroup(selectedNode!.project!, selectedNode!.resourceGroup!)}>Voir le groupe</button>
          {/if}
        </div>
      {:else}
        <p class="eyebrow">Inspecteur</p>
        <h2>Détails</h2>
        <p class="muted small">Cliquez sur un composant, un groupe ou un projet du schéma pour afficher ses informations, ses sorties et ses connexions. Utilisez la molette pour zoomer et glissez le fond pour déplacer le plan.</p>
        <div class="arch-stats">
          <div><span class="arch-stat-value">{graph.summary.projects}</span><span class="muted small">projets</span></div>
          <div><span class="arch-stat-value">{graph.summary.groups}</span><span class="muted small">groupes</span></div>
          <div><span class="arch-stat-value">{graph.summary.resources}</span><span class="muted small">composants</span></div>
          <div><span class="arch-stat-value tone-ok-text">{graph.summary.healthy}</span><span class="muted small">sains</span></div>
          <div><span class="arch-stat-value tone-warn-text">{graph.summary.attention}</span><span class="muted small">à vérifier</span></div>
          <div><span class="arch-stat-value">{graph.summary.relations}</span><span class="muted small">dépendances</span></div>
          <div><span class="arch-stat-value tone-public-text">{graph.summary.publicEndpoints ?? 0}</span><span class="muted small">endpoints publics</span></div>
          <div><span class="arch-stat-value tone-private-text">{graph.summary.privateEndpoints ?? 0}</span><span class="muted small">endpoints privés</span></div>
        </div>
      {/if}
    </aside>
  </div>
{/if}
