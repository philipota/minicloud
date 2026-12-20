(() => {
  "use strict";

  const healthLabels = { up: "En ligne", down: "Hors ligne", unknown: "Non testé" };
  const unitLabels = { active: "Actif", inactive: "Arrêté", failed: "Échec", activating: "Activation", deactivating: "Arrêt", reloading: "Rechargement" };

  function applyHealth(items) {
    if (!Array.isArray(items)) return;
    let up = 0, down = 0, unknown = 0;
    for (const item of items) {
      if (!item || typeof item.id !== "string") continue;
      const status = ["up", "down", "unknown"].includes(item.status) ? item.status : "unknown";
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
  }

  function applyUnits(units) {
    if (!Array.isArray(units)) return;
    const byUnit = new Map(units.map((u) => [u.unit, u]));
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
      let cls = "muted";
      if (active === "active") cls = "ok";
      else if (active === "failed") cls = "danger";
      else if (active && !["inactive", "dead"].includes(active)) cls = "warn";
      el.textContent = label;
      el.className = `unit-state unit-${cls}`;
    }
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
