# Architecture Archify du portail

Le portail expose sur `/architecture` :

- le schéma SVG natif **vue globale** (interactif, statuts et unités systemd en direct) ;
- la vue **Archify** à plusieurs niveaux d'abstraction, générée avec
  [Archify](https://github.com/tt-a1i/archify) v3.4.0 et embarquée dans l'image
  Go du portail (iframe same-origin + sélecteur de niveau + plein écran).

## Niveaux d'architecture

| Niveau | Route | Source | Artefact | Contenu |
|---|---|---|---|---|
| Contexte | `/architecture/archify/context` | `arp-homelab-context.architecture.json` | `architecture-archify-context.html` | Acteurs et blocs logiques : Edge, Identité & PKI, Applications, Données, Exploitation, hors-site |
| Blocs logiques | `/architecture/archify/logical` | `arp-homelab-logical.architecture.json` | `architecture-archify-logical.html` | Blocs logiques détaillés : Edge & TLS, Identité & SSO, Annuaire & PKI, Portail & proxys, Applications, Données/S3, Messagerie, Exploitation |
| Déploiement détaillé | `/architecture/archify/deployment` (et `/architecture/archify`) | `arp-homelab.architecture.json` | `architecture-archify.html` | 23 composants et flux SSO, passkeys, proxys LLDAP/Artemis, OIDC et TLS |
| Flux SSO & passkeys | `/architecture/archify/sso` | `arp-homelab-sso.sequence.json` | `architecture-archify-sso.html` | Séquence : passkey UV = 2FA, portail OIDC, LLDAP UI 17171, console Artemis 17172 |

Toutes les sources et artefacts sont versionnés ; les artefacts HTML sont
copiés dans le build SvelteKit puis embarqués dans le binaire Go via
`//go:embed all:build` et servis par `/architecture/archify` avec une CSP
dédiée (viewer autonome, aucune ressource distante).

## Régénérer les artefacts

Avec Node.js >= 18 et le CLI Archify (skill v3.4.0) :

```bash
node archify/bin/archify.mjs validate architecture docs/archify/arp-homelab-context.architecture.json --quality showcase --json
node archify/bin/archify.mjs deliver architecture docs/archify/arp-homelab-context.architecture.json portal/web/static/architecture-archify-context.html --quality showcase --json
node archify/bin/archify.mjs deliver architecture docs/archify/arp-homelab-logical.architecture.json portal/web/static/architecture-archify-logical.html --quality showcase --json
node archify/bin/archify.mjs deliver architecture docs/archify/arp-homelab.architecture.json portal/web/static/architecture-archify.html --quality showcase --json
node archify/bin/archify.mjs deliver sequence docs/archify/arp-homelab-sso.sequence.json portal/web/static/architecture-archify-sso.html --quality showcase --json
```

`deliver` exécute la validation de schéma/layout, la livraison atomique et le
contrôle du HTML. `finalize` ajoute le `browser-check` Chrome/Chromium quand un
navigateur headless est disponible. Aucune installation Node n'est requise sur
l'hôte pour servir le portail.
