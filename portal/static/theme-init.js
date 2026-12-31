// Applique le thème (dark/light/auto) avant le premier rendu pour éviter tout
// flash de thème. S'exécute de façon synchrone dans le <head>, sans dépendance.
// Aucune donnée sensible n'est manipulée ici : seule la clé `minicloud.theme`
// (préférence de thème) est lue.
(function () {
  var THEME_KEY = "minicloud.theme";
  var root = document.documentElement;
  var preference = "dark";
  try {
    var stored = localStorage.getItem(THEME_KEY);
    if (stored === "dark" || stored === "light" || stored === "auto") {
      preference = stored;
    }
  } catch (e) {
    preference = "dark";
  }

  var resolved = preference;
  if (preference === "auto") {
    try {
      resolved = window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches
        ? "dark"
        : "light";
    } catch (e) {
      resolved = "dark";
    }
  }

  root.setAttribute("data-theme", resolved);
})();
