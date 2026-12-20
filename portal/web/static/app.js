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
