# Architecture Archify du portail

Le portail expose deux vues complémentaires sur `/architecture` :

- le schéma SVG natif **vue globale** (interactif, statuts et unités systemd en direct) ;
- la vue **Archify** complète (`/architecture/archify`), générée avec
  [Archify](https://github.com/tt-a1i/archify) v3.4.0 et embarquée dans l'image
  Go du portail (iframe same-origin + ouverture plein écran).

## Source et artefact

- Source typée : `docs/archify/arp-homelab.architecture.json` (composants,
  flux, frontières, cartes SSO/passkeys/proxys).
- Artefact HTML autonome : `portal/web/static/architecture-archify.html`
  (embarqué via `//go:embed static/*`).
- Le diagramme couvre : accès navigateurs/passkeys, Caddy, internal-tls,
  Authelia (OIDC + WebAuthn + forward_auth), LLDAP et son proxy SSO 17171,
  le portail et ses proxys SSO 17172, PostgreSQL, step-ca, les applications
  OIDC/headers (Forgejo, Vaultwarden, Sync-in, Gotify, wg-easy, Technitium,
  Silo), Artemis (MQTT + console SSO JAAS), CrowdSec, secrets machines,
  quadletman, portal-agent/systemd et sauvegardes.

## Régénérer l'artefact

Avec Node.js >= 18 et le CLI Archify (skill v3.4.0) :

```bash
node archify/bin/archify.mjs validate architecture docs/archify/arp-homelab.architecture.json --quality showcase --json
node archify/bin/archify.mjs deliver architecture docs/archify/arp-homelab.architecture.json portal/web/static/architecture-archify.html --quality showcase --json
```

`deliver` exécute la validation de schéma/layout, la livraison atomique et le
contrôle du HTML. `finalize` ajoute le `browser-check` Chrome/Chromium quand un
navigateur headless est disponible. Le source et l'artefact sont versionnés :
aucune installation Node n'est requise sur l'hôte pour servir le portail.
