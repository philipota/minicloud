# MiniCloud — Livraison 3 : accès par groupes, interfaces de service, Meet natif, KeyVault unifié et documentation — Design

**Statut :** proposé pour validation avant plan d'implémentation.
**Date :** 2026-12-31
**Contexte :** la Livraison 1 (UX, endpoints, Message Broker) et les correctifs 0.7.62/0.7.63 sont livrés. La présente livraison couvre les demandes issues de l'usage réel : bouton Meet, connexions automatiques, Git privé, modération lobby Meet, interfaces simples Chat/Broker, gestion fine des droits par groupes, unification réelle des KeyVaults, aides/QR/copie, documentation et schémas. La migration Tink Go fait l'objet d'une spec et d'un plan séparés.

## Intention

Rendre la plateforme utilisable par des utilisateurs non administrateurs sans exposer les interfaces d'administration brutes, tout en gardant un contrôle d'accès simple à administrer : les **groupes** portent les rôles plateforme et les rôles dans chaque application. Tous les secrets de la plateforme deviennent des **KeyVaults** visibles et manipulables dans une seule expérience cohérente, compatible avec le contrat Azure KeyVault existant.

## Objectifs

1. Corriger le bouton **Ouvrir MiniCloud Meet** dans Services MiniCloud (y compris lorsqu'on est déjà sur l'écran de détail).
2. Rendre toutes les entrées de service « Ouvrir MiniCloud … » connectées automatiquement lorsque l'application cible expose une entrée OIDC directe (Drive, Git, Gotify, etc.).
3. Rendre Forgejo **entièrement privé** : aucune page anonyme, tous les dépôts/organisations/utilisateurs existants et futurs privés.
4. Supprimer les accès implicites : permissions et rôles applicatifs attribués par les groupes ; aucun service partagé par défaut pour le groupe `users` ; le compte d'administration global reste admin de la plateforme et des applications.
5. Modérer le **lobby Meet depuis MiniCloud** : l'utilisateur ayant créé la réunion est modérateur, n'a pas à s'accepter lui-même, voit les invités en attente et peut les admettre ou les refuser ; les autres utilisateurs n'ont aucun droit de modération.
6. Nettoyer automatiquement les réunions et liens expirés de l'interface.
7. Fournir une **interface MiniCloud simple** pour Chat et Message Broker, avec lien vers l'interface d'administration uniquement pour les administrateurs, et des zones d'aide expliquant l'utilisation et la connexion des applications clientes (Android, desktop, web, clients MQTT/XMPP, WireGuard).
8. Unifier **réellement** les coffres plateforme et les KeyVaults de ressources dans un seul modèle KeyVault compatible Azure ; l'application web affiche tout comme des KeyVaults.
9. Faciliter la copie de toutes les URLs/valeurs et proposer des QR codes pertinents.
10. Ajouter dans la documentation GitHub Pages de beaux schémas des patrons d'intégration pour ops et développeurs.
11. Corriger le schéma « Plan logique » de l'administration qui reste sombre en thème clair.

## Non-objectifs

- Pas de migration Tink Go dans cette livraison (spec et plan dédiés).
- Pas de refonte du serveur Jitsi ni remplacement de son interface vidéo : Jitsi reste la salle vidéo, MiniCloud fournit la gestion et la modération.
- Pas de client de chat complet natif dans cette itération : interface simple + accès aux applications clientes/SSO.
- Pas de changement de thème par défaut (sombre).
- Pas de suppression des contrats API existants (`/api/v1/keyvault/...`, `/vault/sets`, endpoints Meet/Notify/Broker actuels).

## Décisions et comportements attendus

### 1. Bouton « Ouvrir MiniCloud Meet »

- Depuis `Plateforme > Services MiniCloud`, le clic ouvre l'écran de détail du service Meet (`/platform/services?service=meet`) et fait défiler/focalise la section **Réunions**.
- Si l'utilisateur est déjà sur cet écran, le clic ne doit pas être un no-op silencieux : il ramène/focalise la section Réunions avec un retour visible (scroll/focus), ou ouvre l'action contextuelle prévue.
- Un test navigateur/E2E clique depuis la liste et depuis le détail et vérifie l'URL, le titre et la présence du panneau Réunions. Les boutons de route partagent un helper unique qui applique la navigation et le focus.

### 2. Connexion automatique des services

- Les boutons « Ouvrir MiniCloud Drive » et « Ouvrir MiniCloud Git » passent par des relais MiniCloud (`GET /api/v1/tenants/{tenant}/shared-services/{drive|git}/sso`) :
  - vérification de la session et de la permission `shared/drive/use` ou `shared/git/use` ;
  - redirection vers l'entrée OIDC native de l'application (`https://drive.../api/auth/oidc/login`, `https://git.../user/oauth2/minicloud`) ;
  - l'application redirige vers MiniCloud Identity ; la session portail existante émet le code et revient connectée sans clic manuel.
- Même principe pour Gotify si l'entrée OIDC directe est retenue ; ntfy/Chat/Broker conservent leurs relais SSO à ticket.
- **Application des droits au niveau OIDC** : une application OIDC peut déclarer une `requiredPermission` (ex. `shared/drive/use`, `shared/git/use`, `shared/notify/use`). L'émetteur `/identity/{tenant}/v1/authorize` refuse la connexion si l'utilisateur ne possède pas cette permission. Retirer un droit depuis un groupe bloque donc aussi l'URL directe, pas seulement le bouton du portail.
- Les applications OIDC sans permission requise (portail, applications métier) restent inchangées.

### 3. Git entièrement privé

- Provider Forgejo : `REQUIRE_SIGNIN_VIEW=true`, explore réservé aux connectés, `DEFAULT_PRIVATE=private`, `FORCE_PRIVATE=true`, `DEFAULT_USER_VISIBILITY=private`, `DEFAULT_ORG_VISIBILITY=private`, création d'organisation désactivée par défaut si la politique l'exige.
- **Migration de l'existant** : lors d'un `Apply`/réconciliation Forgejo, tous les dépôts, organisations et utilisateurs existants sont passés en privé (API admin Forgejo ou base/CLI officielle) de façon idempotente. Un rapport de migration liste les entités modifiées sans exposer de secret.
- Un utilisateur non connecté ne voit ni page d'accueil Forgejo, ni `/explore`, ni `/users`, ni `/orgs`, ni dépôt ; il est redirigé vers la connexion.
- Un nouvel utilisateur n'a accès qu'aux dépôts privés auxquels il est autorisé ; les rôles `read`/`write`/`admin` proviennent des mappings groupe → rôle applicatif.

### 4. Groupes, rôles plateforme et rôles applicatifs

Modèle :

- **Groupes = seule unité d'affectation** : un utilisateur appartient à un ou plusieurs groupes ; un groupe reçoit des attributions déclaratives.
- **Rôle global d'administration** : le groupe `admins` reçoit le rôle plateforme `owner` (toutes les permissions) et le rôle `admin` dans chaque application intégrée. Le compte `homelab-user` est membre de `admins` et reste l'administrateur global de la plateforme et des applications.
- **Groupe `users` sans accès partagé par défaut** : aucune permission `shared/*` ni rôle applicatif par défaut. Les accès sont donnés par des groupes dédiés ou des rôles composites (ex. `chat-users`, `meet-users`, `drive-users`, `git-users`, `notify-users`, `vpn-users`, `dbstudio-users`, `broker-users`) ou par des rôles personnalisés.
- **Rôles applicatifs par service** :
  - Git/Forgejo : `read`, `write`, `admin` ;
  - Drive/Sync-in : `user`, `admin` ;
  - DBStudio : `user`, `admin` ;
  - Gotify : `user`, `admin` ;
  - Snikket/Chat : `user`, `admin` ;
  - ntfy : accès via permission + compte fédéré, admin réservé au groupe `admins` ;
  - Message Broker : `user` (interface simple) et `admin` (lien console Artemis) ;
  - Meet : `user` (créer/gérer ses réunions) et `admin` (configuration/administration du service).
- **Double porte d'entrée** : les permissions plateforme décident de l'affichage/API du portail ; les rôles applicatifs sont émis dans le claim OIDC `roles` et appliqués par l'application (ou par le contrôleur MiniCloud pour les services non-OIDC : broker, ntfy).
- **Liens d'administration** : les boutons « Administration Artemis », « Administration Snikket », etc. ne sont rendus et autorisés que si l'utilisateur a le rôle `admin` de l'application. Un utilisateur `user` ne voit que l'interface simple MiniCloud et ses instructions de connexion.
- Un fichier d'exemple homelab démontre la matrice (admin global + groupes par service), et les tests E2E vérifient qu'un utilisateur sans rôle n'accède pas au service, ni par le portail ni par l'URL directe OIDC.

### 5. Interfaces simples Chat et Message Broker

- **MiniCloud Chat** :
  - panneau natif : état du compte, JID, mot de passe applicatif (révélation/rotation via `SecretReveal`), serveur/domaine, WebSocket/endpoints, copie/QR ;
  - zone « Se connecter » : applications Android (Snikket), desktop (Gajim/Conversations/etc.), web, étapes et rappels de sécurité ;
  - bouton utilisateur pour ouvrir le web Chat via SSO ; bouton « Administration Snikket » uniquement pour les admins, via le mécanisme d'administration autorisé.
- **MiniCloud Message Broker** :
  - panneau natif : état du courtier, compte console, nom d'utilisateur, révélation/rotation du mot de passe, adresses MQTT/MQTT over WebSocket/AMQP, copie/QR, guide de connexion (clients MQTT Android/desktop, `mosquitto_pub/sub`, exemples de topics/files) ;
  - résumé des files/topics/addresses utiles à l'utilisateur (selon permission), sans exposer la console brute ;
  - bouton « Administration Artemis » uniquement pour les admins, qui ouvre la console Artemis avec le SSO court à ticket ;
  - les utilisateurs standards n'ont pas besoin de la console Artemis et ne voient pas le lien.

### 6. Meet : modération native du lobby et expiration

- **Modération native** :
  - le backend Meet embarqué (Prosody + module miniCloud + persistent_lobby) expose une API interne de lobby par salle : liste des invités en attente, admission, refus ;
  - le créateur MiniCloud d'une réunion est le modérateur propriétaire : il rejoint la salle directement en modérateur et **n'a pas à s'accepter lui-même** ;
  - le panneau Meet affiche au modérateur la liste des invités en attente (nom/nick, date de demande, action **Admettre** / **Refuser**) avec mise à jour automatique et rafraîchissement manuel ;
  - un invité ne peut ni voir la file d'administration, ni s'auto-admettre, ni admettre un autre invité ; un autre utilisateur que le propriétaire reçoit `403` sur les endpoints de modération ;
  - en cas d'adaptateur Meet externe sans capacité lobby, le panneau affiche un état honnête « modération native indisponible » et propose le lien modérateur Jitsi en repli ;
  - les tests couvrent le module Prosody (harness Lua/Go) et le parcours réel : réunion avec lobby, invité accepté, invité refusé, invité en attente, modérateur non-propriétaire refusé, propriétaire jamais auto-bloqué, révocation/expiration.
- **Réunions expirées** :
  - l'API liste par défaut uniquement les réunions actives (option explicite pour inclure les expirées côté admin) ;
  - le portail masque automatiquement la carte du lien créé et les liens de réunion dès `expiresAt` (timer + vérification à l'affichage), sans attendre un rechargement ;
  - un job/nettoyage idempotent purge les réunions expirées ou les marque expirées selon le contrat existant ;
  - tests API + portail (horloge simulée) + E2E.

### 7. KeyVault unifié (backend réel + écran unique)

- **Un seul concept** : tout coffre de secrets est un **KeyVault**. Le modèle reprend la logique Azure KeyVault : vault, secrets versionnés, clés, certificats, attributs/tags, versions, activation/désactivation, opérations.
- **Sources unifiées** :
  - les ressources `security/keyvault` existantes deviennent des KeyVaults de type `resource` ;
  - les coffres plateforme (`/vault/sets`) deviennent des KeyVaults de type `platform` (et les secrets internes plateforme sont des secrets de ces KeyVaults) ;
  - les secrets de ressources, de services fédérés et de projection utilisent le même dépôt KeyVault et le même service de chiffrement/version/audit.
- **Compatibilité Azure** : les routes `/api/v1/keyvault/{vault}/secrets|keys|certificates...`, les formes de réponse, les versions, ETag/conditions et les noms de vaults restent compatibles. Les routes `/api/v1/tenants/{tenant}/vault/sets...` restent des alias de compatibilité qui opèrent sur les KeyVaults (un set devient un vault ; ses entrées deviennent des secrets versionnés).
- **Racine de stockage unique** : le dépôt `keyvault` (base transactionnelle + chiffrement via `secrets.Service`/maître) devient la source de vérité ; les anciennes tables/refs sont migrées par une migration idempotente, sans écrasement silencieux en cas de conflit (rapport des noms/uids en conflit, pas des valeurs). Les références `secret://<vault>/<name>` restent résolues par une façade compatible.
- **Écran « Coffres & clés »** :
  - une seule liste de tous les KeyVaults (plateforme + ressources) avec type, source, nombre de secrets/clés/certificats, version, mise à jour et santé ;
  - fiche KeyVault avec onglets **Secrets**, **Clés**, **Certificats**, **Historique**, **Accès** ;
  - actions révéler/rotation/créer/supprimer selon permissions (`vault/read`, `vault/write`, `vault/reveal`, portée ressource/tenant), valeurs jamais listées ;
  - les écrans existants ResourceDetail/KeyVault et `/vault` convergent vers cette même expérience ; les tests vérifient qu'aucun secret n'apparaît en liste/audit/logs et que les permissions sont respectées.
- **Sécurité** : chiffrement et rotation de clé maître conservés, audit de toutes les lectures/écritures sans valeurs, projection de secrets et services plateforme inchangés du point de vue contrat.

### 8. Copie, QR et guides d'utilisation

- Composant réutilisable `CopyValue` : bouton copier avec icône/label, feedback « Copié », fallback si Clipboard API indisponible, focus clavier, lecture sur mobile. Application systématique aux URLs, endpoints, JID, identifiants, noms de ressources, liens de réunion et commandes/exemples.
- Composant `QrButton`/modale QR pour les URLs, liens de réunion, endpoints et configurations. Pas de QR par défaut pour les mots de passe/jetons (risque de fuite par capture) ; les QR WireGuard/TOTP existants sont conservés. Un QR de secret ne peut être proposé que sur action explicite avec avertissement.
- Chaque panneau de service ajoute une zone **« Comment l'utiliser / me connecter »** : prérequis, applications clientes Android/iOS/desktop/web, exemples de commandes, bonnes pratiques de sécurité, rappel des droits. Les contenus sont structurés par service et réutilisables dans la documentation.

### 9. Documentation, schémas et thème

- Ajouter des schémas GitHub Pages / MkDocs pour ops et développeurs :
  - architecture générale et flux requête (utilisateur → Corvus → ingress TLS → control plane/ressource) ;
  - identité et autorisations : utilisateur → groupes → rôles plateforme + rôles applicatifs → OIDC → application, avec admin global ;
  - cycle de vie des comptes partagés et jobs `directory-sync` (y compris comptes par utilisateur et audiences) ;
  - KeyVault unifié → projection secret-sync → application, avec rotation et audit ;
  - patrons d'intégration par service (Chat, Meet, Drive, Git, Notify, Broker, VPN, DBStudio) avec clients et points de connexion.
- Schémas en Mermaid/SVG documentés, contraste correct clair/sombre, `mkdocs build --strict`.
- Corriger `Architecture.svelte` / styles `.arch-*` : remplacer les couleurs sombres codées en dur par des tokens sémantiques de thème, vérifier le « Plan logique » en clair et sombre avec tests visuels.

## Contraintes

- Deux dépôts : produit (`philipota/minicloud`) pour le code, les contrats, les docs génériques et les plans ; homelab pour la configuration de déploiement, les tfvars locaux, les tests E2E et les scripts d'exploitation. Ne jamais committer de secrets, tfvars locaux, fichiers `.env` ou locks non suivis.
- Compatibilité API et migration des données ; pas de suppression destructive sans sauvegarde/rollback.
- Aucun secret dans les URLs, logs, audits, listes ou réponses non autorisées.
- Les tests de comportement réels (navigateur/E2E/XMPP/API) sont obligatoires pour Meet lobby, Git privé, KeyVault, RBAC et connexions automatiques.

## Vérification

- Tests Go unitaires/intégration par lot, `go test ./...`, `go vet`, `gofmt`.
- Tests portail (`npm test`, `npm run check`, `npm run build`) + vérification navigateur clair/sombre, mobile/desktop.
- `mkdocs build --strict`, `graphify update .`.
- E2E homelab : bouton Meet (liste + détail), auto-SSO Drive/Git, Git anonyme privé + migration, droits par groupes et refus directs OIDC, lobby Meet réel (propriétaire accepte/refuse, invité en attente, non-propriétaire 403, propriétaire non auto-bloqué), réunions expirées disparues, interfaces Chat/Broker et liens admin réservés, KeyVault unifié visible et compatible Azure, copie/QR, thème clair du plan logique.

## Risques et points de vigilance

- La modération lobby dépend du comportement exact de `persistent_lobby` Jitsi/Prosody : prévoir un spike et des tests réels avant de figer l'API.
- L'unification KeyVault touche la projection de secrets et les refs existantes : migrer par étapes, doubler lecture/écriture contrôlée et conserver les alias jusqu'à validation.
- Les rôles applicatifs et permissions plateforme ne doivent pas diverger : le mapping groupe → rôles doit être déclaratif et testé pour chaque service.
