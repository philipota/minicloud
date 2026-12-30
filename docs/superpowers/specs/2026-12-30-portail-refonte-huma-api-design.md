# Refonte du portail MiniCloud, documentation OpenAPI Huma et correctif WireGuard

## Intention

Le portail a accumulé des écrans sans hiérarchie stable : navigation de 17 entrées, écran Services monolithique, tables peu adaptées au mobile et vocabulaire technique inégal. En parallèle, l'API n'expose qu'un OpenAPI minimal généré à partir des méthodes de routes, sans schémas ni interface de documentation. Enfin, le fichier WireGuard généré par le portail porte un nom trop long pour l'import Fedora/GNOME.

Le but est de rendre le portail simple à comprendre et agréable à utiliser, tout en faisant de l'API une surface documentée automatiquement à partir du code, avec Huma et sans Gin.

## Décisions actées

- Le backend reste en Go `net/http` avec `http.ServeMux`.
- **Huma v2** est ajouté avec l'adaptateur **`humago`** ; aucune migration vers Gin, Chi ou Echo.
- La documentation API est une **page séparée sur le même domaine**, `/api/docs`, servie hors du shell Svelte, avec un lien depuis le portail.
- OpenAPI 3.1 et les JSON Schemas sont générés par Huma à partir des types Go d'entrée/sortie des opérations enregistrées ; aucun fichier OpenAPI manuel, aucune annotation ou label Swagger.
- L'API reste en `/api/v1`. `/api/docs` affiche un sélecteur de version ; aujourd'hui il ne contient que `v1`, sans fausse version future.
- Le thème sombre actuel est conservé et raffiné ; les tokens deviennent la source unique des couleurs et espacements.
- Le correctif WireGuard consiste à produire un nom de fichier court et importable (`mc-xxxxxxxx.conf`) et à guider l'import Fedora/GNOME.

## Approches considérées

1. **Rangement ciblé** : conserver la structure et le rendu, corriger la navigation, le responsive et le nom WireGuard. Faible risque mais ne résout pas la surcharge des écrans.
2. **Refonte structurée** (retenue) : navigation en 5 sections, onglets contextuels, page Services + fiches service, composants partagés, tokens visuels et Huma pour l'API.
3. **Refonte complète** : approche 2 avec thème clair/sombre, migration Tailwind et réécriture du graphe d'architecture. Trop large pour le bénéfice immédiat.

Pour l'API, un générateur AST maison a été envisagé puis écarté : Huma fournit nativement le contrat OpenAPI et la validation à partir des types Go, sans annotations. Gin a été écarté : il n'apporte pas de bénéfice déterminant pour ce portail et ajouterait une couche de routage à migrer.

## Portail

### Navigation et routes

La barre latérale ne contient plus que 5 sections principales :

- **Accueil** (`/`)
- **Ressources** (`/resources`, `/resources/new`, `/resources/:uid`, `/resources/architecture`)
- **Organisation** (`/organization/subscriptions`, `/organization/projects`, `/organization/projects/:uid`)
- **Identité & accès** (`/identity/users`, `/groups`, `/applications`, `/roles`, `/managed-identities`)
- **Plateforme** (`/platform/services`, `/vpn`, `/vault`, `/platform/messaging-dns`, `/platform/activity`, `/platform/settings`)

Le compte et la sécurité restent dans le menu du compte en barre supérieure. Les sous-écrans d'une section sont présentés par des onglets contextuels en haut de la section, pas comme une liste permanente de 17 entrées. Les anciennes URL restent valides ou redirigées.

La barre supérieure ne répète plus le titre de l'écran : elle porte le fil d'Ariane de section, le sélecteur de souscription, la recherche globale et le menu compte. Chaque écran possède un seul titre `h1` dans son en-tête.

### Écrans

- **Accueil** : périmètre actif, synthèse des ressources par état, opérations en échec à traiter en priorité, raccourcis vers les services accessibles, ressources et opérations récentes.
- **Ressources** : explorateur avec recherche, filtres et compteur ; vue liste/tables transformées en cartes sur mobile ; états vide, chargement et erreur homogènes ; architecture accessible par onglet.
- **Détail ressource** : fil d'Ariane corrigé, en-tête unique, onglets Vue d'ensemble, Actions, Secrets, Accès & identité, Activité ; les panneaux spécifiques à un service sont regroupés dans un encart d'accès clair.
- **Organisation** : onglets Souscriptions / Projets, tableaux compacts et actions secondaires dans un menu.
- **Identité & accès** : onglets Utilisateurs, Groupes, Applications, Rôles, Identités managées ; formulaires et panneaux latéraux harmonisés.
- **Plateforme / Services** : page hub avec cartes de services par catégorie, état d'accès et action principale (Ouvrir, SSO, Configurer) ; une **fiche service dédiée** `/platform/services/:id` remplace l'écran monolithique et regroupe endpoints, comptes, jetons, notifications, chat, meet, drive, VPN et DB Studio selon le service. `?service=` redirige vers la fiche.
- **VPN** : écran dédié conservé, accessible depuis Services et la navigation Plateforme ; pairs en cartes responsives, télémétrie lisible, configuration et aide d'import Fedora.
- **Coffre** : rattaché à Plateforme, nom et libellés clarifiés pour le distinguer des secrets de ressources.
- **Messagerie & DNS** : séparation en onglets Messagerie / DNS ; les avertissements techniques sont repliés dans une note informative.
- **Activité, Réglages, Compte** : formulaires et tableaux alignés sur le même système visuel ; réglages en lecture seule pour les rôles non autorisés.

### Système visuel et composants

Les tokens CSS existants sont complétés (surfaces, bordures, texte, accent, succès/avertissement/erreur, espacements, rayons, focus). Les couleurs et espacements codés en dur sont remplacés par ces tokens. Composants partagés : `PageHeader`, `SectionTabs`, `StatusTag`, `Panel`, `ResponsiveTable`/cartes, `EmptyState`, `ErrorState`, `LoadingState`, `ConfirmDialog`, `Drawer`.

Accessibilité et responsive : un seul `h1` par écran, focus visible, `aria-live` pour les retours, cibles tactiles 44 px, absence de débordement horizontal à 375 px, tableaux transformés en cartes ou zone de scroll clairement identifiée, `prefers-reduced-motion` respecté.

## API : Huma et documentation

### Intégration Huma

- Ajouter `github.com/danielgtaylor/huma/v2` et utiliser `humago.New` sur le `http.ServeMux` existant.
- Toutes les routes **`/api/v1`** sont migrées vers des opérations Huma typées ; les routes hors API (portail, OIDC/Identity, redirections, assets) restent en `net/http`.
- Les handlers Huma conservent les chemins, méthodes, codes HTTP et formes JSON existants pour ne pas casser portail, CLI, SDK et provider OpenTofu. La logique métier reste dans les services existants ; seule la couche HTTP est retypée.
- `routeMux`, `openAPIPaths`, `handleOpenAPI` et la carte `extra` sont remplacés par Huma comme source de vérité du contrat.
- Les erreurs Huma sont configurées pour conserver l'enveloppe `{"error":{"code","message","fields","requestId"}}` et la validation JSON stricte actuelle.
- Les routes catch-all (`{rest...}`, `{path...}`) et les alias de compatibilité sont enregistrés et testés pour conserver exactement les URLs publiques.
- Les schémas sont générés depuis les types Go de requête/réponse ; aucun commentaire `@Summary`, `@Router` ou fichier YAML manuel.
- Les contrats fixes sont typés concrètement. Les champs réellement libres (`json.RawMessage`, `map[string]any`, `spec`/`outputs` de ressources, payloads de credentials/coffre) restent documentés comme objet générique honnête, sans invention de structure ni réécriture des types métier dans cette passe.
- Les endpoints `/api/v1` non-JSON (exports Terraform `text/plain` avec `Content-Disposition`) sont enregistrés comme opérations Huma avec un format de réponse texte/binaire, pas comme exceptions hors OpenAPI.

### Spécification et versions

- Huma génère OpenAPI 3.1 et JSON Schema pour chaque opération.
- Specs disponibles : `/api/v1/openapi.json`, `.yaml`, et variantes 3.0 si utiles aux clients.
- `info.version` utilise la version applicative réelle au lieu de la constante actuelle `0.1.0`.
- Un petit registre de versions dans le code déclare les versions disponibles (aujourd'hui `v1`) ; `/api/docs` lit ce registre et affiche un sélecteur. Ajouter une future version consistera à créer une instance Huma pour cette version, sans modifier la page docs.

### Interface `/api/docs`

- Page autonome sur le même domaine, hors shell Svelte, publique comme la spec OpenAPI.
- Huma fournit la spec ; Swagger UI est rendu via un renderer documentaire auto-hébergé (assets Swagger UI servis par MiniCloud et embarqués dans le binaire) afin de respecter la CSP `script-src 'self'` et de ne dépendre d'aucun CDN. Le renderer intégré Huma, qui charge unpkg, n'est pas utilisé tel quel.
- Bouton **Authorize** Bearer et prise en charge de la session existante pour `Try it out` ; pour les mutations avec cookie, le jeton CSRF nécessaire est expliqué/ajouté par l'interface.
- `/api/docs` et `/api/v1/openapi.json` restent accessibles sans connaître l'URL du portail.
- Un lien **Documentation API** est ajouté dans la section Plateforme et dans le menu Compte.

### Tests API

- Test vérifiant que chaque route `/api/v1` enregistrée apparaît dans l'OpenAPI avec les bonnes méthodes.
- Tests de schéma sur les opérations clés (auth, ressources, VPN, partagés, KeyVault, jobs, identité).
- Tests de compatibilité de l'enveloppe d'erreur, validation stricte, codes et formes JSON existants.
- Test CSP de `/api/docs` : aucune ressource externe.
- Test du sélecteur de version et du contenu documenté.

## WireGuard / Fedora

Cause racine : le nom `minicloud-<tenant>-<pair>.conf` dépasse 15 caractères avant `.conf`. `nm_conn_wireguard_import` échoue, puis GNOME parcourt les plugins VPN et affiche l'erreur du plugin SSH (`unknown SSH file extension, should be .sh`). Le contenu `.conf` est valide et sans clé pré-partagée.

- Nom de fichier déterministe et court : `mc-<8 hex>.conf`, soit 11 caractères avant `.conf`.
- Ajout d'une aide d'import dans l'écran VPN : Paramètres → Réseau → VPN → Importer depuis un fichier, ou `sudo nmcli connection import type wireguard file ~/Downloads/mc-xxxxxxxx.conf`, avec rappel que le nom doit rester court (attention au suffixe `(1)` ajouté par le navigateur).
- Tests unitaires sur la longueur et la forme du nom, test de validation de la config, vérification avec `nmcli`/`libnm` si disponible.

## Non-objectifs

- Pas de changement de fournisseur cloud, de modèle de services ou de rôles RBAC.
- Pas de migration vers Gin/Chi/Echo.
- Pas de thème clair dans cette passe.
- Pas de réécriture du graphe d'architecture.
- Pas de génération de clients SDK à partir de l'OpenAPI dans cette passe.

## Vérification

- `go test ./...`, `go vet ./...`, build CLI/provider/portail.
- Tests Huma OpenAPI, routes, erreurs, CSP et docs.
- `npm run check`, `npm test`, `npm run build` pour le portail.
- Vérification navigateur desktop/mobile des écrans clés et de `/api/docs`.
- Test réel WireGuard : téléchargement depuis le portail livré, import via `nmcli connection import type wireguard file`, contrôle du nom et du contenu sans affichage de secrets.
