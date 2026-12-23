# Correction des limites — MiniCloud Database Studio

> Analyse critique de l'intégration LibreDB 2.5.0 du 2026-12-23 et plan de
> correction exécuté sur la branche `2026-12-21-portal-sveltekit-cloud`.

## Limites critiques identifiées

1. **Reprovisionnement permanent des credentials** : la réconciliation comparait
   le JSON compact désiré au texte `jsonb` PostgreSQL stocké (espaces/ordre des
   clés différents). Chaque passe créait un nouveau mot de passe et une nouvelle
   enveloppe scellée pour toutes les connexions.
2. **Utilisateurs SQL read-only orphelins** : la suppression d'une base/connexion
   ou le changement d'identité d'une connexion ne révoquait pas l'ancien compte
   `mc_ro_<hash>`. La désactivation du service laissait les anciens grants dans
   le schéma de gouvernance.
3. **Client OIDC géré incomplet** : le client `minicloud-dbstudio` n'avait pas de
   service principal lié, pouvait être supprimé via la route générique
   applications, et la mise à jour de l'URI de redirection ne préservait pas
   explicitement le hash du secret ; les tests de rôles `user`/`admin` étaient
   partiels.
4. **Conformité SQL du contrat non vérifiée** : les colonnes, grants, triggers
   `NOTIFY` et défauts de vues (`query_events_v1.contract_version`) n'étaient pas
   contrôlés contre `contract-v1.json`.
5. **Accès portail des utilisateurs autorisés** : `status` exigeait uniquement
   `settings/read`, empêchant un rôle personnalisé disposant seulement de
   `shared/dbstudio/use` d'afficher le bouton d'ouverture ; le portail ne listait
   pas les connexions SQL autorisées.
6. **Détails opérationnels** : `resync` ouvrait un publisher inutile avant de
   déléguer au reconciler ; l'état `disabled` pouvait apparaître comme
   `not_configured` ; `oidcClientId` fourni par un appelant pouvait dériver de la
   valeur réelle ; l'image de l'exemple compose n'était pas épinglée.
7. **Nettoyage en mode désactivé sans clé de scellement** : le nettoyage
   (projection vide, sans scellement) échouait si la clé publique sealer était
   absente/invalide, laissant des grants publiés.

## Plan de correction exécuté

- **Réconciliation et cycle de vie** (`internal/dbstudio/reconciler.go`,
  `reconciler_state.go`) : comparaison logique des définitions, état non secret
  `dbstudio-state:<tenantUID>` (connexion → ressource/base/username), révocation
  best-effort des comptes obsolètes avec retry sans bloquer la publication,
  persistance de l'état avant `Apply`, désactivation fail-closed (projection vide
  + révocation des sessions et comptes, y compris sans clé sealer valide).
- **OIDC** (`internal/store/oauth.go`, tests store/serveur) : création
  transactionnelle client + service principal, idempotence/race-safe, backfill
  du lien manquant, préservation du secret lors d'un changement de redirect URI,
  protection de `minicloud-dbstudio` contre la suppression, test du flux OIDC
  avec rôle `user`.
- **Contrat SQL** (`internal/dbstudio/contract_migrations.go`,
  `migrations_test.go`, `examples/libredb-studio/governance.sql`) : défaut
  `query_events_v1.contract_version = 1` et test manifeste vérifiant objets,
  colonnes, défauts, contraintes, grants exacts et triggers `libredb_bridge`.
- **API/surfaces** (`internal/server/dbstudio_handlers.go`, portail) : `status`
  autorisé avec `settings/read` **ou** `shared/dbstudio/use` (diagnostics
  réservés aux admins), `access` aligné, `resync` direct via le reconciler,
  `oidcClientId` normalisé, panneau portail avec liste des connexions autorisées
  et bouton d'ouverture.
- **Exploitation/documentation** (`examples/libredb-studio/`, docs) : image
  épinglée 2.5.0, `no-new-privileges`/uid 1001, note TLS production vs compose
  isolé, procédure `client-secret`, limites de révocation documentées, entrée
  `database-studio` dans la matrice d'administration.

## Limites résiduelles assumées

- L'exécution PostgreSQL réelle de la migration et le flux E2E avec un conteneur
  LibreDB restent conditionnés à `MINICLOUD_TEST_GOVERNANCE_DSN` / un
  environnement externe (pas de PostgreSQL disponible dans cet environnement).
- La correction de périmètre « déployer comme les autres services » ajoute la
  ressource managée `dbstudio/studio` (provider `internal/providers/dbstudio.go`),
  la base `sql/postgresql` de gouvernance dans le HCL homelab, la découverte
  automatique du DSN via `secretRefs.governanceDsn` et les tests provider. Les
  essais réels de conteneurs restent soumis à l'environnement d'exécution.
- Une ressource SQL **externe** supprimée hors MiniCloud ne peut plus être
  contactée pour révoquer son compte read-only : révocation manuelle requise
  (documentée).
- TiDB n'est pas une base client : il est réservé à la base de travail externe
  du control plane MiniCloud (`--database tidb-external`). DB Studio ne projette
  que PostgreSQL et MariaDB (`sql/mariadb`, `sql/mysql` comme alias interne) ;
  tout support TiDB côté clients/Studio a été retiré (projection, admin
  read-only, capacités du service plateforme et documentation).
