(() => {
  "use strict";

  const healthLabels = { up: "En ligne", down: "Hors ligne", unknown: "Non testé" };
  const unitLabels = { active: "Actif", inactive: "Arrêté", failed: "Échec", activating: "Activation", deactivating: "Arrêt", reloading: "Rechargement" };
  const lastHealth = new Map();
  const lastUnits = new Map();

  function unitClass(unit) {
    if (!unit) return "muted";
    const active = unit.active_state || "";
    if (active === "active") return "ok";
    if (active === "failed") return "danger";
    if (active && !["inactive", "dead"].includes(active)) return "warn";
    return "muted";
  }

  function refreshArchLeds() {
    for (const led of document.querySelectorAll("[data-node-led]")) {
      const node = led.closest(".arch-node");
      if (!node) continue;
      const unitName = node.dataset.unit || "";
      const healthId = node.dataset.healthId || "";
      let cls = "";
      if (unitName && lastUnits.size > 0) {
        cls = lastUnits.has(unitName) ? `node-${unitClass(lastUnits.get(unitName))}` : "node-muted";
      } else if (!unitName && healthId && lastHealth.size > 0) {
        const st = lastHealth.get(healthId) || "unknown";
        cls = `node-${st === "up" ? "ok" : st === "down" ? "danger" : "muted"}`;
      }
      if (cls) led.setAttribute("class", `arch-led ${cls}`);
    }
  }

  function applyHealth(items) {
    if (!Array.isArray(items)) return;
    let up = 0, down = 0, unknown = 0;
    for (const item of items) {
      if (!item || typeof item.id !== "string") continue;
      const status = ["up", "down", "unknown"].includes(item.status) ? item.status : "unknown";
      lastHealth.set(item.id, status);
      if (status === "up") up++;
      else if (status === "down") down++;
      else unknown++;
      for (const el of document.querySelectorAll(`[data-health-status="${CSS.escape(item.id)}"]`)) {
        el.textContent = healthLabels[status];
        el.className = `status status-${status === "up" ? "ok" : status === "down" ? "danger" : "muted"}`;
      }
    }
    for (const [name, value] of Object.entries({ up, down, unknown })) {
      const el = document.querySelector(`[data-stat="${name}"]`);
      if (el) el.textContent = String(value);
    }
    refreshArchLeds();
  }

  function applyUnits(units) {
    if (!Array.isArray(units)) return;
    const byUnit = new Map(units.map((u) => [u.unit, u]));
    for (const [name, unit] of byUnit) lastUnits.set(name, unit);
    for (const el of document.querySelectorAll("[data-unit-for]")) {
      const unit = byUnit.get(el.dataset.unit);
      if (!unit) {
        el.textContent = "Agent indisponible";
        el.className = "unit-state unit-muted";
        continue;
      }
      const active = unit.active_state || "";
      const label = active === "active" && unit.sub_state && unit.sub_state !== "running"
        ? `Actif (${unit.sub_state})`
        : (unitLabels[active] || active || "Inconnu");
      el.textContent = label;
      el.className = `unit-state unit-${unitClass(unit)}`;
    }
    refreshArchLeds();
  }

  function humanBytes(value) {
    if (!Number.isFinite(value)) return "—";
    const units = ["B", "KiB", "MiB", "GiB", "TiB"];
    let n = value;
    let i = 0;
    while (n >= 1024 && i < units.length - 1) {
      n /= 1024;
      i++;
    }
    return `${i === 0 ? Math.round(n) : n.toFixed(2)} ${units[i]}`;
  }

  function setProgress(selector, percent) {
    const el = document.querySelector(selector);
    if (!el) return;
    const pct = Math.max(0, Math.min(100, Number(percent) || 0));
    el.value = pct;
  }

  function applySystem(info) {
    if (!info) return;
    const cpu = info.cpu || {};
    const mem = info.memory || {};
    const cpuEl = document.querySelector("[data-system-cpu]");
    if (cpuEl) cpuEl.textContent = `${Number(cpu.percent || 0).toFixed(1)} %`;
    setProgress(".metric-card progress[value]", cpu.percent);
    const ramEl = document.querySelector("[data-system-ram]");
    if (ramEl) ramEl.textContent = `${Number(mem.percent || 0).toFixed(1)} %`;
    const ramDetail = document.querySelector("[data-system-ram-detail]");
    if (ramDetail) ramDetail.textContent = `${humanBytes(mem.used_bytes)} / ${humanBytes(mem.total_bytes)} utilisés`;
    const swapEl = document.querySelector("[data-system-swap]");
    if (swapEl) swapEl.textContent = `${Number(mem.swap_percent || 0).toFixed(1)} %`;
    const swapDetail = document.querySelector("[data-system-swap-detail]");
    if (swapDetail) swapDetail.textContent = `${humanBytes(mem.swap_used_bytes)} / ${humanBytes(mem.swap_total_bytes)}`;
    const ramCard = document.querySelector("[data-system-ram]")?.closest(".metric-card");
    if (ramCard) ramCard.querySelector("progress").value = Math.max(0, Math.min(100, Number(mem.percent) || 0));
    const swapCard = document.querySelector("[data-system-swap]")?.closest(".metric-card");
    if (swapCard) swapCard.querySelector("progress").value = Math.max(0, Math.min(100, Number(mem.swap_percent) || 0));
    const cpuCard = document.querySelector("[data-system-cpu]")?.closest(".metric-card");
    if (cpuCard) cpuCard.querySelector("progress").value = Math.max(0, Math.min(100, Number(cpu.percent) || 0));
    for (const disk of info.disks || []) {
      const card = document.querySelector(`[data-disk-mount="${CSS.escape(disk.mount)}"]`);
      if (!card) continue;
      const pct = Math.max(0, Math.min(100, Number(disk.percent) || 0));
      const pctEl = card.querySelector("[data-disk-percent]");
      if (pctEl) pctEl.textContent = `${pct.toFixed(1)} %`;
      const bar = card.querySelector("progress");
      if (bar) bar.value = pct;
      const usedEl = card.querySelector("[data-disk-used]");
      if (usedEl) usedEl.textContent = humanBytes(disk.used_bytes);
      const totalEl = card.querySelector("[data-disk-total-text]");
      if (totalEl) totalEl.textContent = humanBytes(disk.total_bytes);
    }
  }

  function setupArchitecture() {
    const root = document.querySelector("[data-architecture]");
    if (!root) return;
    const svg = document.getElementById("architecture-svg");
    const viewport = document.getElementById("arch-viewport");
    const details = document.getElementById("arch-details");
    if (!svg || !viewport || !details) return;

    const layerLabels = { acces: "Accès", edge: "Edge & réseau", identity: "Identité & PKI", apps: "Applications", data: "Données & hôte" };
    let scale = 1, tx = 0, ty = 0;
    const minScale = 0.55, maxScale = 2.6;
    const applyTransform = () => viewport.setAttribute("transform", `translate(${tx} ${ty}) scale(${scale})`);
    const zoomAt = (factor, clientX, clientY) => {
      const rect = svg.getBoundingClientRect();
      const vb = svg.viewBox.baseVal;
      const next = Math.max(minScale, Math.min(maxScale, scale * factor));
      const x = ((clientX - rect.left) / rect.width) * vb.width;
      const y = ((clientY - rect.top) / rect.height) * vb.height;
      tx = x - (x - tx) * (next / scale);
      ty = y - (y - ty) * (next / scale);
      scale = next;
      applyTransform();
    };
    const resetView = () => { scale = 1; tx = 0; ty = 0; applyTransform(); };

    for (const btn of root.querySelectorAll("[data-arch-zoom]")) {
      btn.addEventListener("click", () => {
        const action = btn.dataset.archZoom;
        if (action === "in") {
          const rect = svg.getBoundingClientRect();
          zoomAt(1.2, rect.left + rect.width / 2, rect.top + rect.height / 2);
        } else if (action === "out") {
          const rect = svg.getBoundingClientRect();
          zoomAt(1 / 1.2, rect.left + rect.width / 2, rect.top + rect.height / 2);
        } else {
          resetView();
        }
      });
    }
    svg.addEventListener("wheel", (event) => {
      event.preventDefault();
      zoomAt(event.deltaY < 0 ? 1.12 : 1 / 1.12, event.clientX, event.clientY);
    }, { passive: false });

    let dragging = false, moved = false;
    let start = { x: 0, y: 0, tx: 0, ty: 0 };
    svg.addEventListener("pointerdown", (event) => {
      if (event.target.closest && event.target.closest(".arch-node")) return;
      dragging = true;
      moved = false;
      start = { x: event.clientX, y: event.clientY, tx, ty };
      svg.setPointerCapture(event.pointerId);
    });
    svg.addEventListener("pointermove", (event) => {
      if (!dragging) return;
      const rect = svg.getBoundingClientRect();
      const vb = svg.viewBox.baseVal;
      const dx = ((event.clientX - start.x) / rect.width) * vb.width;
      const dy = ((event.clientY - start.y) / rect.height) * vb.height;
      if (Math.abs(event.clientX - start.x) > 3 || Math.abs(event.clientY - start.y) > 3) moved = true;
      tx = start.tx + dx;
      ty = start.ty + dy;
      applyTransform();
    });
    const endDrag = (event) => {
      if (!dragging) return;
      dragging = false;
      if (svg.hasPointerCapture && svg.hasPointerCapture(event.pointerId)) svg.releasePointerCapture(event.pointerId);
    };
    svg.addEventListener("pointerup", endDrag);
    svg.addEventListener("pointercancel", endDrag);

    const nodes = Array.from(root.querySelectorAll(".arch-node"));
    const edges = Array.from(root.querySelectorAll(".arch-edge-group"));

    const clearSelection = () => {
      root.classList.remove("has-selection");
      for (const n of nodes) n.classList.remove("is-selected", "is-neighbor");
      for (const e of edges) e.classList.remove("is-active");
      details.replaceChildren();
      const h2 = document.createElement("h2");
      h2.textContent = "Détails";
      const p = document.createElement("p");
      p.className = "muted";
      p.textContent = "Cliquez sur un composant du schéma pour afficher son rôle, ses accès, son unité et son état.";
      details.append(h2, p);
    };

    const addField = (dl, label, value, link) => {
      const dt = document.createElement("dt");
      dt.textContent = label;
      const dd = document.createElement("dd");
      if (link) {
        const a = document.createElement("a");
        a.href = link.href;
        a.textContent = value;
        if (link.external) { a.target = "_blank"; a.rel = "noopener noreferrer"; }
        dd.appendChild(a);
      } else {
        dd.textContent = value;
      }
      dl.append(dt, dd);
    };

    const safeURL = (value) => {
      try {
        const u = new URL(value);
        return u.protocol === "https:" || u.protocol === "http:" ? u.toString() : "";
      } catch (_) {
        return "";
      }
    };

    const selectNode = (node) => {
      const d = node.dataset;
      root.classList.add("has-selection");
      for (const n of nodes) n.classList.remove("is-selected", "is-neighbor");
      for (const e of edges) e.classList.remove("is-active");
      node.classList.add("is-selected");
      const neighbors = new Set();
      for (const edge of edges) {
        if (edge.dataset.edgeFrom === d.nodeId || edge.dataset.edgeTo === d.nodeId) {
          edge.classList.add("is-active");
          neighbors.add(edge.dataset.edgeFrom === d.nodeId ? edge.dataset.edgeTo : edge.dataset.edgeFrom);
        }
      }
      for (const n of nodes) {
        if (n !== node && neighbors.has(n.dataset.nodeId)) n.classList.add("is-neighbor");
      }
      details.replaceChildren();
      const h2 = document.createElement("h2");
      h2.textContent = d.label || d.nodeId;
      const sub = document.createElement("p");
      sub.className = "muted";
      sub.textContent = d.subtitle || "";
      const layer = document.createElement("span");
      layer.className = "badge";
      layer.textContent = layerLabels[d.layer] || d.layer || "";
      const role = document.createElement("p");
      role.textContent = d.role || "";
      const dl = document.createElement("dl");
      if (d.unit) addField(dl, "Unité systemd", d.unit);
      if (d.unit) addField(dl, "État systemd", d.unitLabel || "Inconnu");
      if (d.healthId) addField(dl, "Santé HTTP", d.healthLabel || "Non testé");
      const pub = safeURL(d.urlPublic);
      if (pub) addField(dl, "URL publique", pub, { href: pub, external: true });
      const internal = safeURL(d.urlInternal);
      if (internal) addField(dl, "URL interne", internal, { href: internal, external: true });
      details.append(h2, sub, layer, role, dl);
      if (d.serviceExists === "true" && d.serviceId) {
        const link = document.createElement("a");
        link.href = `/services/${encodeURIComponent(d.serviceId)}`;
        link.setAttribute("role", "button");
        link.textContent = "Voir le service →";
        details.appendChild(link);
      }
    };

    for (const node of nodes) {
      node.addEventListener("click", (event) => {
        event.stopPropagation();
        selectNode(node);
      });
      node.addEventListener("keydown", (event) => {
        if (event.key === "Enter" || event.key === " ") {
          event.preventDefault();
          selectNode(node);
        }
      });
    }
    svg.addEventListener("click", (event) => {
      if (moved) { moved = false; return; }
      if (!(event.target.closest && event.target.closest(".arch-node"))) clearSelection();
    });
    resetView();
  }

  function setupArchifyLevels() {
    const section = document.querySelector("[data-archify-section]");
    if (!section) return;
    const frame = section.querySelector("iframe.archify-frame");
    const full = section.querySelector("[data-archify-full]");
    const caption = section.querySelector("[data-archify-caption]");
    const buttons = Array.from(section.querySelectorAll("[data-archify-view]"));
    if (!frame || buttons.length === 0) return;
    const select = (button) => {
      for (const other of buttons) {
        const active = other === button;
        other.setAttribute("aria-pressed", active ? "true" : "false");
        other.classList.toggle("secondary", active);
        other.classList.toggle("outline", !active);
      }
      frame.src = button.dataset.src;
      if (full) full.href = button.dataset.src;
      if (caption && button.dataset.caption) caption.textContent = button.dataset.caption;
    };
    for (const button of buttons) {
      button.addEventListener("click", () => select(button));
    }
  }

  async function fetchJSON(path) {
    const res = await fetch(path, { credentials: "same-origin", headers: { Accept: "application/json" } });
    if (res.status === 401) {
      window.location.href = "/auth/login";
      throw new Error("non authentifié");
    }
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    return res.json();
  }

  document.addEventListener("DOMContentLoaded", () => {
    for (const form of document.querySelectorAll("form[data-confirm]")) {
      form.addEventListener("submit", (event) => {
        if (!window.confirm(form.dataset.confirm || "Confirmer cette action ?")) {
          event.preventDefault();
        }
      });
    }

    setupArchitecture();
    setupArchifyLevels();

    const refreshButton = document.querySelector("[data-status-refresh]");
    if (refreshButton) {
      const refresh = async (force) => {
        refreshButton.setAttribute("aria-busy", "true");
        try {
          const snapshot = await fetchJSON(force ? "/api/v1/status?refresh=1" : "/api/v1/status");
          applyHealth(snapshot.items);
          try {
            const units = await fetchJSON("/api/v1/units");
            applyUnits(units.units);
          } catch (_) {
            // L'agent d'opérations est optionnel ; les statuts HTTP restent affichés.
          }
          try {
            const info = await fetchJSON("/api/v1/system");
            applySystem(info);
          } catch (_) {
            // Les métriques système sont optionnelles si l'agent est indisponible.
          }
        } catch (err) {
          console.error("refresh failed", err);
        } finally {
          refreshButton.removeAttribute("aria-busy");
        }
      };
      refreshButton.addEventListener("click", () => refresh(true));
      refresh(false);
    }
  });
})();
