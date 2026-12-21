# Portail ARP Cloud — frontend SvelteKit TypeScript Tailwind, backend Go

Date : 2026-12-21
Statut : brouillon à approuver

## Intention et pourquoi

Le portail actuel est un rendu SSR Go avec Pico CSS et du JavaScript vanilla.
Il fonctionne, mais son expérience reste celle d'un catalogue statique : barre
de navigation unique, tableau de bord long, filtres soumis par formulaire et
screenshots devenus obsolètes.

L'objectif est de donner au portail une expérience de **console cloud
mini-cloud** (vue d'ensemble, catalogue, détail ressource, architecture,
compte, états et actions) tout en conservant le backend Go comme unique
responsable de l'authentification OIDC, des sessions, du CSRF, de l'API REST,
des proxys SSO et des opérations `portal-agent`.

L'utilisateur a explicitement choisi : **backend Go, frontend Svelte/SvelteKit,
TypeScript et Tailwind CSS**.

## Objectifs

- Remplacer les templates Go et les assets `app.css`/`app.js`/Pico par une
  application **SvelteKit + Svelte 5 + TypeScript + Tailwind CSS** dans
  `portal/web/`.
- Conserver le backend Go : OIDC Authelia PKCE, sessions, CSRF, API REST
  `/api/v1`, actions/logs systemd via `portal-agent`, proxys SSO LLDAP et
  Artemis, service des artefacts Archify, healthchecks et image distroless.
- Compiler le frontend en SPA statique (`adapter-static`, fallback
  `index.html`) et l'embarquer dans le binaire Go : **aucun runtime Node en
  production**, un seul conteneur `portal`.
- Livrer une interface mini-cloud complète et responsive :
  - `/` : vue d'ensemble (KPIs services, santé, CPU/RAM/swap/disques, services
    à surveiller, accès rapides) ;
  - `/services` : catalogue avec recherche instantanée, filtres catégorie et
    statut, bascule grille/liste ;
  - `/services/{id}` : fiche ressource avec accès et exploitation ; logs et
    actions restent réservés aux admins (les non-admins voient la fiche en
    lecture seule sans logs ni actions), actions forcées dans une zone de
    danger avec confirmation ;
  - `/architecture` : schéma SVG interactif existant porté en Svelte/TS avec
    zoom, déplacement, sélection et panneau de détails, plus l'iframe Archify
    multi-niveaux ;
  - `/account` (nouvelle page) : identité, groupes/rôle, lien « Passkeys &
    MFA » Authelia, déconnexion, API/OpenAPI ;
  - page d'erreur SPA dédiée et page d'erreur Go minimale pour les échecs de
    flux OIDC/session.
- Améliorer l'UX : barre latérale persistante, barre supérieure avec fil
  d'Ariane et recherche globale (`Ctrl/Cmd+K`), thème sombre/clair mémorisé,
  rafraîchissement automatique de l'état (pause onglet caché), toasts, modales
  de confirmation accessibles, skeletons/états vides, focus clavier et
  contrastes AA.
- Mettre à jour la construction, la CI, les tests, la documentation et les
  captures d'écran de toutes les pages.

## Non-objectifs

- Ne pas réécrire en Node/SvelteKit le serveur OIDC, les sessions, les proxys
  SSO, l'agent d'opérations ou le stockage du catalogue.
- Ne pas ajouter de serveur SvelteKit Node en production, de conteneur
  supplémentaire ni de CDN externe.
- Ne pas ajouter d'écriture du catalogue depuis l'UI (catalogue en lecture
  seule), ni pgAdmin, ni changement au SSO Authelia/LLDAP/Artemis.
- Ne pas modifier les contrats d'API existants de manière cassante.

## Contraintes et anti-objectifs

- **Sécurité** : CSP stricte conservée pour l'application (`script-src 'self'`
  + hash SHA-256 du script inline de fallback SvelteKit calculé depuis
  `index.html` embarqué ; pas de `unsafe-inline`/`unsafe-eval` pour l'app).
  La dérogation CSP existante du seul viewer Archify est conservée. Cookies
  `HttpOnly`/`Secure`/`SameSite`, CSRF via `X-CSRF-Token`, contrôle d'origine
  et validation JSON restent côté Go.
- **Pas de secret** dans le frontend, les builds, les fixtures ou les logs.
- **Runtime minimal** : image finale distroless non-root inchangée ; Node
  n'est présent que dans les étapes de build locale/CI/Containerfile.
- **Go reste la source de vérité** pour l'auth, les données et les opérations ;
  SvelteKit ne fait que consommer `/api/v1` et les routes `/auth/*`.
- **Archify** : les sources `docs/archify/` et les artefacts HTML versionnés
  `portal/web/static/architecture-archify*.html` restent la référence ; le
  routeur Go continue de servir `/architecture/archify[/{view}]`.

## Approches considérées

1. **Go SSR + Pico + vanilla JS** — première proposition, non retenue par
   l'utilisateur qui veut Svelte/SvelteKit.
2. **SvelteKit avec `adapter-node` comme serveur séparé** — rejeté : ajoute un
   runtime Node, un service/conteneur ou un proxy supplémentaire, complique
   les cookies OIDC et les proxys SSO, et éloigne du modèle rootless/distroless.
3. **SvelteKit statique (`adapter-static`, SPA) + TypeScript + Tailwind CSS,
   embarqué dans le binaire Go (retenu)** — le frontend garde un vrai cadre
   applicatif moderne et un build TypeScript/Tailwind, mais le déploiement
   reste un binaire Go unique. Le backend Go expose déjà presque tout le
   nécessaire ; seuls quelques endpoints/ métadonnées UI sont ajoutés.

## Architecture retenue

### Séparation des responsabilités

- **Go (`portal/`)** :
  - `/auth/login`, `/auth/callback`, `POST /auth/logout` : flux OIDC Authelia
    inchangé, cookie de session et redirection vers `/`.
  - `/api/v1/*` : API REST existante, plus les ajouts nécessaires à l'UI
    (voir ci-dessous).
  - `/architecture/archify` et `/architecture/archify/{view}` : service des
    artefacts Archify avec leur CSP dédiée.
  - `/healthz`, `/readyz`.
  - Service des assets SvelteKit embarqués (`/_app/immutable/*`, fichiers
    statiques, `index.html`).
  - Garde d'accès sur les routes UI : sans session, redirige vers
    `/auth/login` ; les assets publics restent accessibles pour charger la
    page de connexion/erreur.
  - `renderErrorPage` Go minimal pour les erreurs OIDC/session (statut HTTP
    exact), stylé via une feuille statique locale ; les erreurs SPA utilisent
    `+error.svelte`.
- **SvelteKit (`portal/web/`)** :
  - SPA avec `ssr = false` et `adapter-static` (`fallback: 'index.html'`) :
    aucune donnée sensible rendue côté serveur SvelteKit, tout passe par
    l'API Go avec le cookie de session.
  - Types TypeScript stricts pour `User`, `Service`, `StatusResult`,
    `SystemInfo`, `UnitStatus`, `LogsResult`, `ArchitectureData`, erreurs API.
  - Client API centralisé : `credentials: 'same-origin'`, `Accept:
    application/json`, redirection `/auth/login` sur 401, lecture du jeton
    CSRF via `/api/v1/me`, gestion de l'enveloppe d'erreur
    `{error: {code, message, fields}}`.

### Arborescence cible

```text
portal/web/
  package.json, package-lock.json
  svelte.config.js        # adapter-static, fallback index.html
  vite.config.ts          # SvelteKit + Tailwind CSS
  tsconfig.json
  src/
    app.html
    app.css               # Tailwind + tokens thème/cloud console
    lib/
      api.ts              # client REST, CSRF, types
      format.ts           # bytes, dates, états, classes
      stores/             # thème, toasts, session/me, rafraîchissement
      components/         # shell, sidebar, topbar, cartes, modales, logs, SVG
    routes/
      +layout.ts          # ssr = false / prerender = false
      +layout.svelte      # shell cloud + chargement /api/v1/me
      +page.svelte        # vue d'ensemble
      +error.svelte       # erreur SPA
      services/+page.svelte
      services/[id]/+page.svelte
      architecture/+page.svelte
      account/+page.svelte
  static/
    architecture-archify*.html   # artefacts Archify versionnés (inchangés)
    openapi.yaml
    error.css                    # styles de la page d'erreur Go minimale
  build/                         # généré, ignoré par Git
  embed.go                       # //go:embed all:build + error.html
  error.html                     # template Go minimal des erreurs OIDC/session
```

Les anciens `templates/*.html`, `static/app.css`, `static/app.js`,
`static/pico.min.css` et `PICO-LICENSE.md` sont supprimés. `portal/web/static/`
reste le dossier `static` de SvelteKit pour conserver les chemins source
Archify et OpenAPI attendus par les tests et outillage.

### API et backend Go

- Conserver `/api/v1/me`, `/api/v1/services`, `/api/v1/services/{id}`,
  `/api/v1/status`, `/api/v1/system`, `/api/v1/units`,
  `/api/v1/units/{unit}/action`, `/api/v1/units/{unit}/logs`,
  `/api/v1/openapi.yaml`.
- Ajouter `GET /api/v1/architecture` (auth requise) retournant
  `ArchitectureData` décoré avec l'état santé/systemd, pour que la page
  Svelte rende le SVG sans templates Go.
- Ajouter si nécessaire des métadonnées UI optionnelles non cassantes :
  `protected` sur le détail service et/ou `agent_enabled` pour distinguer
  agent désactivé et erreur. Les tests Go couvrent ces champs.
- Conserver `POST /services/{id}/action` (compatibilité/tests) même si l'UI
  Svelte utilise l'API JSON avec CSRF. Les opérations restent réservées aux
  admins et audit-ées.
- `GET /` et les routes UI connues (`/services`, `/services/{id}`,
  `/architecture`, `/account`) servent le shell SvelteKit si session valide,
  sinon redirigent vers `/auth/login`. Les assets `/_app/*` et fichiers
  statiques sont servis sans auth avec `Cache-Control` adapté (immutable pour
  les assets hashés, no-cache pour `index.html`).
- Les chemins inconnus hors API/auth renvoient le shell SPA avec statut 404
  ou l'erreur SPA appropriée ; `/api/*` inconnu reste un JSON 404.

### Pages et comportements

- **Shell** : barre latérale avec marque ARP Cloud, sections « Pilotage »
  (Vue d'ensemble, Services, Architecture) et « Compte » (Mon compte,
  Passkeys & MFA, Déconnexion) ; barre supérieure avec fil d'Ariane, bouton
  de rafraîchissement, indicateur « dernière mise à jour », thème et menu
  utilisateur ; version mobile en tiroir avec overlay et fermeture clavier.
- **Vue d'ensemble `/`** : tuiles Services / En ligne / Hors ligne / Non
  testés ; panneau santé système (CPU, RAM, swap, disques) ; liste des
  services en anomalie ou non testés ; raccourcis catégories/services ;
  bouton « Rafraîchir l'état » avec état occupé et rafraîchissement auto 30 s
  (pause si onglet caché).
- **Services `/services`** : recherche instantanée (nom, description, tags),
  filtres catégorie et statut, bascule grille/liste, compteur de résultats,
  URL synchronisée ou état local simple, cartes avec catégorie, statut santé,
  état systemd, tags, action primaire « Ouvrir » (URL publique) et lien
  « Gérer » vers la fiche ; fallback URL interne si pas de publique.
- **Fiche service `/services/{id}`** : fil d'Ariane, statut santé/systemd,
  bouton primaire « Ouvrir » ; onglets ou sections Accès, Exploitation,
  Logs ; URLs copiables, healthcheck, tags, version/dates ; pour les admins
  boutons Démarrer/Redémarrer/Recharger/Arrêter, zone « Actions forcées »
  repliable avec avertissement et modale de confirmation ; logs terminal
  rafraîchissables/copiables réservés aux admins (l'API logs reste
  admin-only, les non-admins ne voient ni logs ni actions) ; gestion propre
  des erreurs 404/403/503.
- **Architecture `/architecture`** : portage du SVG interactif existant
  (zoom molette/boutons, pan, sélection nœud/arêtes, panneau détails avec
  liens et état) + iframe Archify avec sélecteur Contexte / Blocs logiques /
  Déploiement détaillé / Flux SSO & passkeys et lien plein écran.
- **Mon compte `/account`** : carte identité (nom, username, groupes, badge
  admin), carte sécurité avec lien Passkeys & MFA vers Authelia, bouton
  déconnexion avec CSRF, liens API REST/OpenAPI.
- **Thème** : sombre par défaut, bascule clair/sombre persistée
  (`localStorage`), variables CSS/Tailwind cohérentes, pas de flash bloquant
  déraisonnable.
- **Recherche globale** : palette `Ctrl/Cmd+K` listant les services (filtrage
  clavier, navigation, Échap, focus trap/restauration) ; bouton dans la
  topbar.
- **Accessibilité** : landmarks, labels ARIA, `aria-live` pour états/toasts,
  focus visible, cibles tactiles, respect `prefers-reduced-motion`, contrastes
  suffisants.

### Build, déploiement et CI

- **Node/npm** : Node 22 LTS + npm, `package-lock.json` versionné ; Node
  uniquement pour dev, CI et étape de build conteneur.
- **Containerfile** multi-stage :
  1. stage `node:22-bookworm-slim` : `npm ci` puis `npm run build` dans
     `portal/web` ;
  2. stage `golang:1.27-bookworm` : copie du build SvelteKit dans
     `portal/web/build`, `go build` ;
  3. runtime distroless non-root inchangé, sans Node.
- `scripts/build_portal.sh` continue d'appeler `podman build` sur le même
  contexte ; la construction frontend est intégrée au Containerfile.
- `scripts/ci_local.sh` exécute avant les tests Go : `npm ci`,
  `npm run check` (svelte-check), `npm test` (Vitest), `npm run build` dans
  `portal/web` si Node/npm sont présents ; en CI GitHub, ajouter
  `actions/setup-node@v4` (Node 22, cache npm) puis laisser le script partagé
  tout vérifier. En local sans Node, le script signale clairement le prérequis
  ou échoue selon la convention retenue (à trancher en implémentation au plus
  près de la CI existante).
- `.gitignore` et `.graphifyignore` ignorent `portal/web/node_modules/`,
  `portal/web/build/` et `portal/web/.svelte-kit/` ; un `.gitkeep` dans
  `build/` permet à `go:embed all:build` de compiler sur un clone neuf, et la
  documentation précise que `go test` complet nécessite un build frontend.
- `Makefile` : cibles pratiques `web-install`, `web-check`, `web-build`
  (ou équivalent) et `help` mis à jour ; hooks prek existants conservés.
- **CSP** : Go calcule au démarrage le hash SHA-256 des scripts inline de
  `index.html` et l'ajoute à `script-src 'self'` ; styles par classes/CSS
  compilé Tailwind, pas de style inline dans les templates Svelte (ou
  vérification navigateur stricte). Les autres en-têtes de sécurité restent
  appliqués à toutes les réponses.

### Tests et vérification

- **Frontend** : `svelte-check` TypeScript strict ; tests Vitest sur la
  logique `$lib` (client API/401/CSRF, formatage, filtres/recherche, mapping
  états, palette) et composants clés si le coût reste raisonnable.
- **Go** : adapter les tests serveur existants (suppression des assertions
  SSR, conservation OIDC/logout/CSRF/API/unités/logs admin-only/Archify),
  ajouter tests API architecture, service du shell SPA authentifié/redirection,
  assets embarqués, CSP avec hash, routes inconnues. `go test ./...` passe
  après build frontend.
- **Python** : mettre à jour `tests/test_portal.py` (Containerfile multi-stage
  Node→Go, package.json/lock, Makefile/CI, dépendances frontend) et vérifier
  `tests/test_archify.py` (chemins `portal/web/static/architecture-archify*`).
- **Validation navigateur** : captures Playwright de toutes les pages et d'un
  état mobile, vérification absence d'erreurs console/CSP ; script de captures
  documenté, non ajouté à la CI pour rester sous la limite de 10 minutes.
- **CI complète** : `./scripts/ci_local.sh`, `prek run --all-files --stage
  pre-push`, `scan-secrets`, `graphify update .` après modifications.

### Captures d'écran

Remplacer les captures obsolètes du portail et livrer dans `docs/screenshots/` :

- `portal-overview.png` (`/`) ;
- `portal-services.png` (`/services`) ;
- `portal-service-detail.png` (`/services/git`, admin avec logs/actions) ;
- `portal-architecture.png` (`/architecture`, schéma + Archify) ;
- `portal-account.png` (`/account`) ;
- `portal-error.png` (page 404 SPA) ;
- `portal-mobile.png` (vue mobile, par ex. `/services` ou `/`) ;
- optionnel : `portal-light.png` pour montrer le thème clair ;
- conserver/regénérer les captures Archify multi-niveaux si le wrapper ou les
  libellés changent.

Supprimer les anciennes captures devenues trompeuses (`portal-service-form.png`,
etc.) et mettre à jour les références documentaires.

### Documentation

- `portal/README.md` : stack Go + SvelteKit/TS/Tailwind, commandes de dev,
  build, tests, structure, captures.
- `README.md` : description du portail, prérequis Node pour développer/CI,
  build conteneur inchangé côté usage.
- `docs/architecture.md` et libellés du nœud portail dans
  `portal/internal/server/architecture.go` / sources Archify : mentionner
  l'UI SvelteKit embarquée + API Go, régénérer les artefacts Archify si les
  sources changent.
- `docs/screenshots/` : nouvelles captures et références.

## Ce qui reste à décider par le constructeur

- Versions exactes SvelteKit/Svelte/Tailwind/Vitest et plugins, figées par
  `package-lock.json` au moment de l'implémentation.
- Découpage fin des composants Svelte et des tokens CSS/Tailwind, dans le
  respect de la direction console cloud sombre/clair et de l'accessibilité.
- Bibliothèque d'icônes locale (SVG inline ou paquet bundlé, jamais de CDN).
- Stratégie exacte des tests composants frontend et du script de captures
  Playwright, sans dépasser le budget CI de 10 minutes.
- Détails d'implémentation CSP pour les scripts inline SvelteKit et gestion
  des erreurs OIDC/session côté Go.
