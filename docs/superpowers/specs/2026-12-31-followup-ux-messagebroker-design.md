# MiniCloud — Livraison 1 : UX, endpoints, doc API et Message Broker — Design

**Statut :** proposé pour validation avant plan d'implémentation.
**Date :** 2026-12-31
**Contexte :** la PR #34 (sécurité/KeyVault/projection) et son follow-up #35 sont mergées sur `main`. La présente livraison couvre les demandes produit/UX/endpoints suivantes, **hors Tink-go** qui constitue la Livraison 2 séparée.

## Intention

Améliorer l'expérience quotidienne du portail, corriger des incohérences d'URL/API et exposer le broker Artemis comme un vrai service MiniCloud, sans casser les contrats publics existants ni les règles de sécurité de la PR #34 (aucun secret en clair, projection fichier, pas d'image dérivée).

## Objectifs

1. Mode clair complet (`dark` / `light` / `auto`, défaut `dark`).
2. Boutons d'accès uniformisés `Ouvrir MiniCloud <service>` (Gotify/ntfy → `Ouvrir MiniCloud Notify Gotify` / `Ouvrir MiniCloud Notify Ntfy`).
3. Corriger « Ouvrir MiniCloud Meet » qui tombe sur « réunion introuvable ou expirée ».
4. Renommer totalement MiniCloud Drive `files` → `drive` (`drive.<domain>`, DNS, OIDC, endpoints public/privé, sorties, textes, tests, docs).
5. DNS VPN : `1.1.1.3, 1.0.0.3, 94.140.14.15, 94.140.15.16`.
6. Corriger le doublon « v1 » dans `/api/docs`.
7. Exposer l'interface web Artemis via le service « MiniCloud Message Broker » sur `broker.<domain>`, avec bouton d'accès portail.
8. Mettre à jour documentation, schémas OpenAPI/SVG, textes et captures impactées + nouvelles, et publier GitHub Pages.

## Non-objectifs

- Pas de QR code Snikket (tâche retirée).
- Pas de migration Tink-go dans cette livraison (Livraison 2 dédiée).
- Pas de SSO MiniCloud devant Artemis dans cette première itération : accès à la console Artemis avec son login propre ; le SSO pourra être un follow-up.
- Pas de changement de thème par défaut : sombre conservé.
- Pas de refonte de navigation.

## Décisions validées

| Sujet | Décision |
|---|---|
| Mode clair | sombre / clair / auto, défaut sombre |
| Boutons | `Ouvrir MiniCloud <service>` partout ; Gotify/ntfy : `Ouvrir MiniCloud Notify Gotify` et `Ouvrir MiniCloud Notify Ntfy` |
| Meet | « Ouvrir MiniCloud Meet » ouvre l'écran de gestion des réunions `/platform/services?service=meet` |
| Drive | renommage total `files` → `drive`, sans dépendance interne ; nettoyage des références `files` |
| VPN DNS | `1.1.1.3, 1.0.0.3, 94.140.14.15, 94.140.15.16` (ordre exact) |
| Message Broker | nom `MiniCloud Message Broker`, domaine `broker.<domain>`, console Artemis avec login propre ; adossé à la ressource `messaging/broker` existante (pas d'auto-provisioning) |
| Comptes Artemis | comptes par utilisateur provisionnés automatiquement comme Chat/Meet, avec affichage/rotation du mot de passe dans le portail |
| Drive | renommage total `files` → `drive` sans conservation du volume `files` ni redirection `files` → `drive` (recréation propre) |
| Docs/captures | refaire les captures impactées + nouvelles, pas les captures inchangées |

## Approches considérées

1. **Une seule PR monolithique** pour toutes les demandes : rapide à ouvrir mais mélange UI, renommage Terraform/DNS, nouvelle exposition réseau et docs ; risque de régression et revue difficile. Rejetée.
2. **Livraison 1 en plusieurs lots/commits sur une branche dédiée**, avec un plan ordonné et tests à chaque lot, puis Livraison 2 Tink séparée. Retenue.
3. Remettre Tink dans la même livraison : rejetée par décision utilisateur (seconde livraison).

## Détail par sujet

### 1. Mode clair

- Introduire des tokens sémantiques CSS dans `portal/src/app.css` (`--bg`, `--surface`, `--text`, statuts, etc.) et une palette claire complète.
- Sélecteur `dark` (défaut), `light`, `auto` (`prefers-color-scheme`). Préférence persistée localement, appliquée avant le rendu pour éviter le flash ; attribut racine `data-theme`.
- Bascule accessible dans la barre supérieure / menu compte.
- Auditer les couleurs codées en dur dans les composants et SVG, garantir les contrastes, mettre à jour les tests de design tokens.
- Nouvelles captures claires/sombres pour les écrans clés.

### 2. Boutons « Ouvrir »

- Centraliser les libellés dans `serviceAccess.ts` à partir du registre des services.
- Supprimer les variantes `SSO ...`, `... (SSO)`, `Ouvrir le portail ...` pour l'action principale ; conserver les boutons secondaires spécifiques (Copier, Détails, etc.).
- Libellés : `Ouvrir MiniCloud Chat`, `Ouvrir MiniCloud Meet`, `Ouvrir MiniCloud Drive`, `Ouvrir MiniCloud VPN`, `Ouvrir MiniCloud Git`, `Ouvrir MiniCloud Database Studio`, `Ouvrir MiniCloud Notify Gotify`, `Ouvrir MiniCloud Notify Ntfy`, `Ouvrir MiniCloud Message Broker`.
- Tests de non-régression sur toutes les cibles `serviceAccessTarget`.

### 3. Bug Meet

- Cause probable : le bouton ouvre la racine brute `https://meet.<domain>/`, alors que welcome/prejoin sont désactivés ; Jitsi tombe sur une salle inexistante → `/auth/meet` renvoie 404.
- Correctif : cible `route` vers `/platform/services?service=meet` pour l'action principale ; on conserve les liens invité/modérateur générés par MiniCloud. Vérification live après déploiement.

### 4. Drive `drive.<domain>`

- Renommer le service et la ressource : `files` → `drive` (nom ressource, nom du drive, host `drive.<domain>`, enregistrement DNS, redirection OIDC `https://drive.<domain>/api/auth/oidc/callback`, endpoints public/privé, sorties, tags, textes UI, docs, tests).
- Décision : **recréation propre** ; aucune conservation du volume `files` ni redirection `files` → `drive`. Supprimer les anciens enregistrements DNS/route/OIDC `files` et recréer la ressource `drive` avec le nom interne `drive`.
- Nettoyer toutes les références `files.*` résiduelles ; mettre à jour le homelab, l'edge/ingress, les exemples, tests et docs.

### 5. DNS VPN

- Mettre à jour la configuration homelab et le défaut documenté avec `1.1.1.3, 1.0.0.3, 94.140.14.15, 94.140.15.16`.
- Mettre à jour tests de génération WireGuard, exemples/docs ; noter que les clients existants doivent retélécharger leur `.conf`.
- Vérifier que `normalizeDNS` accepte les quatre entrées et que la config générée contient la ligne `DNS = ...` exacte.

### 6. Doublon v1 `/api/docs`

- La page rend le `<option>v1</option>` côté serveur et `docs.js` l'ajoute une seconde fois.
- Générer les options une seule fois (côté JS ou serveur), conserver le sélecteur et ajouter un test interdisant le doublon.

### 7. MiniCloud Message Broker (Artemis web)

- Ajouter le service plateforme `broker` / nom **MiniCloud Message Broker**, domaine `broker.<domain>`, **adossé à la ressource `messaging/broker` existante** : résolution de l'endpoint console depuis la ressource du tenant ; si le tenant n'a pas de ressource `messaging/broker`, le service est « indisponible » (pas de provisioning automatique).
- Exposer la console web Artemis (port console du conteneur) via TLS/ingress/edge, sans exposer de secret ; authentification par le login Artemis.
- **Comptes par utilisateur** : provisionner automatiquement des comptes Artemis console par utilisateur MiniCloud actif, sur le modèle des comptes Chat/Meet (création/révocation/désactivation synchronisées), avec mot de passe généré affiché via `SecretReveal` et rotation depuis le portail MiniCloud ; aucun compte si aucune ressource broker n'existe.
- Ajouter l'action portail `Ouvrir MiniCloud Message Broker` et l'entrée dans `SHARED_SERVICE_ORDER` / registre / docs.
- Mettre à jour outputs/console URL, tests de routage/endpoint, et vérifier l'accès live.

### 8. Documentation, schémas, captures et GitHub Pages

- Mettre à jour les pages concernées (shared-services, architecture, administration, inventaire, compatibilité, guide produit), `mkdocs.yml`.
- Régénérer l'OpenAPI depuis les types Go, mettre à jour les diagrammes SVG/Mermaid impactés.
- Refaire les captures impactées et ajouter les nouvelles (thème clair/sombre, Drive `drive.*`, Message Broker, doc API corrigée).
- Vérifier `mkdocs build --strict` et le déploiement `pages.yml` après merge sur `main`.

## Livraison 2 (hors périmètre immédiat)

Migration ciblée vers `github.com/tink-crypto/tink-go/v2` pour les primitives applicatives maîtrisées (AEAD/MAC/signature/keysets), avec migration compatible des données et conservation documentée de `crypto/x509`/PKI, argon2, TLS, WireGuard, age, TOTP, WebAuthn et formats wire.

## Vérification

- Tests Go unitaires/intégration par lot, `go vet`, `gofmt`.
- Tests portail (`npm test`, `npm run check`, `npm run build`) et tests UI/theme/accessibilité.
- `./scripts/ci_local.sh`, `mkdocs build --strict`, `graphify update .`.
- Validation visuelle navigateur en thème sombre et clair, desktop/mobile.
- Déploiement release + E2E homelab (dont bouton Meet, Drive `drive.<domain>`, VPN DNS, Message Broker, API docs).
