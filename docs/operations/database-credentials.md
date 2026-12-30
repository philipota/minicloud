# Credentials de base de données courts

Les credentials DB sont des leases courts adossés à une ressource `postgresql` ou
`mariadb`. Le mot de passe est chiffré dans le coffre MiniCloud (`SecretRef`) et n'est
renvoyé qu'une fois, dans la réponse d'émission ou de rotation. L'audit, les listes,
les lectures de lease et les erreurs ne contiennent jamais le mot de passe.

## API

Routes scopées à la ressource :

- `POST /api/v1/tenants/{tenantUid}/projects/{project}/resourceGroups/{group}/providers/{provider}/{type}/{name}/credentials:issue`
  avec `{"user": "app", "ttlSeconds": 600}` (TTL par défaut 3600, bornes 30 à 86400 s).
- `GET .../credentials` : liste les leases (UID, utilisateur, statut, expiration,
  `secretRef`, dates) sans mot de passe.
- `GET .../credentials/{leaseUID}` : détail d'un lease (mêmes métadonnées, sans mot de
  passe) ; un lease d'une autre ressource ou d'un autre tenant répond `404`.
- `POST .../credentials/{leaseUID}/rotate` avec `{"ttlSeconds": 900}` (corps vide
  accepté, TTL par défaut 3600) : révoque l'ancien lease et l'utilisateur SQL puis
  émet/applique un nouveau mot de passe ; réponse `201` avec le nouveau lease et le
  mot de passe une seule fois. Un lease déjà révoqué répond `409`.
- `DELETE .../credentials/{leaseUID}` : révoque le lease et supprime l'utilisateur SQL.
- `POST /api/v1/credentials/cleanup` (alias `/api/v1/admin/credentials/cleanup` et
  `/api/v1/tenants/{tenantUid}/credentials/cleanup`) : déclenche une passe de nettoyage
  des leases expirés et répond `{"cleaned": n, "status": "Succeeded"}`.

Permissions : `credentials/issue` pour émettre, faire tourner ou révoquer ;
`resources/read` pour lister et lire un lease ; `settings/manage` pour le cleanup
HTTP. L'audit enregistre `credentials.issue`, `credentials.rotate`,
`credentials.revoke` et `credentials.cleanup` avec l'UID du lease et le nom
d'utilisateur, jamais le secret.

## Application au moteur et nettoyage

- À l'émission, le serveur crée le mot de passe, l'applique au moteur SQL via une
  connexion admin (PostgreSQL `CREATE/ALTER ROLE`, MariaDB `CREATE USER`/`ALTER USER`),
  puis persiste le lease. En cas d'échec, l'utilisateur et le lease sont nettoyés en
  best-effort.
- À la révocation, l'utilisateur SQL est supprimé avant la révocation du lease.
- La rotation est aussi disponible côté service via `credentials.Applier.Rotate` :
  l'ancien utilisateur SQL est révoqué, l'ancien lease/secret est marqué révoqué et
  supprimé, puis un nouveau lease/mot de passe est émis et appliqué. Le handler HTTP
  `POST .../credentials/{leaseUID}/rotate` expose ce parcours.
- Le contrôleur exécute `CleanupExpiredCredentials` à chaque passe (`RunOnce`) via
  `credentials.Broker`/`credentials.Applier` : les utilisateurs SQL expirés sont
  révoqués et les secrets/leases nettoyés. Le hook périodique
  `CredentialsCleanupHook`/`StartCredentialsCleanup` est testé, et le handler
  `POST /api/v1/credentials/cleanup` (et ses alias) permet une passe manuelle protégée
  par `settings/manage` ; cette passe vérifie le tenant appelant puis nettoie les
  leases expirés.
- Le mot de passe n'est jamais renvoyé après l'émission ou la rotation ; `GET
  .../credentials/{leaseUID}` renvoie uniquement les métadonnées du lease.

## CLI

La CLI couvre `list`, `issue` et `revoke` ; elle n'expose pas encore `GET` d'un lease,
`rotate` ni le cleanup HTTP.

```bash
# Lister par UID de ressource (ou par coordonnées --project/--group/--provider/--type/--name)
minicloudctl db credentials list --resource <resource-uid> --output table

# Émettre un credential court (le mot de passe est affiché dans cette commande)
minicloudctl db credentials issue --resource <resource-uid> --user app --ttl-seconds 600

# Révoquer (confirmation --yes requise en mode non interactif)
minicloudctl db credentials revoke --resource <resource-uid> --lease <lease-uid> --yes
```

## Portail

Dans **Ressources → ressource DB → Credentials DB**, un utilisateur autorisé peut
émettre un credential court (utilisateur + TTL), voir le mot de passe une seule fois,
copier sa valeur, lister les leases sans secret et révoquer un lease actif. Le portail
n'expose pas encore la rotation, la lecture d'un lease par UID ni le cleanup manuel.
Sans permission, l'onglet reste en lecture seule et signale `credentials/issue`.

## Terraform / OpenTofu

```hcl
resource "minicloud_database_credential" "app" {
  project        = "prod"
  resource_group = "data"
  provider_type  = "db"
  type           = "postgresql"
  name           = "orders"
  user           = "app"
  ttl_seconds    = 600
}

data "minicloud_database_credentials" "orders" {
  resource_uid = <resource-uid>
}
```

`password` est `sensitive` et `Computed` ; il n'est renseigné qu'à la création et
jamais relu par le provider. Tous les champs d'identité/TTL sont `ForceNew` : changer
l'utilisateur ou le TTL recrée un lease. La destruction révoque le lease (idempotent).
La data source n'expose jamais de mot de passe. Le provider n'expose pas encore
`rotate` ni le cleanup manuel.

## Tests et adaptateurs

Les tests d'intégration `TestDatabaseCredentialLeasesWithFakeDBIntegration`
(`internal/integration/surfaces_test.go`),
`TestFinalConvergenceCredentialsHTTPRoutesRotationGetAndCleanup` et
`TestFinalConvergenceCredentialsBrokerRotationAndControllerCleanup`
(`internal/integration/final_convergence_test.go`) utilisent un provider DB et un
`credentials.DatabaseAdmin` factices pour vérifier l'émission, la rotation HTTP via
`Applier.Rotate`, la lecture sans secret, le cleanup HTTP/hook contrôleur,
l'application au moteur, l'absence de fuite dans les listes/l'audit et la révocation.
En exploitation, `CredentialDatabaseAdmin` est résolu depuis le provider de la
ressource (`postgresql`/`mariadb`) ; une erreur d'adaptateur ou de connexion renvoie
une erreur sanitisée sans mot de passe.

## Mode de credentials (`credentialMode`) dans les specs SQL

Les ressources `sql/postgresql` et `sql/mariadb` acceptent un champ optionnel
`credentialMode` par utilisateur déclaré (`spec.users[]`), de valeur `"static"`
(défaut) ou `"lease"` :

- `"static"` (défaut) : comportement historique inchangé — un mot de passe
  longue durée est généré et conservé dans une référence de secret (`user-<nom>`),
  ou repris depuis `passwordSecret` (référence KeyVault). Rien ne change pour les
  ressources existantes.
- `"lease"` : le provider émet un credential court via le broker `credentials`
  (TTL ≤ 24 h), l'applique au moteur SQL et suit l'UID du lease dans la sortie
  `sqlManagedLeases`. Aucun mot de passe longue durée n'est généré ni conservé en
  `secretRef`. Le lease est réutilisé d'un reconcile à l'autre sans rotation tant
  qu'il est actif. `credentialMode: "lease"` est incompatible avec
  `passwordSecret`.

À la rotation (`rotate-secret`) ou au retrait d'un utilisateur en mode `"lease"`,
l'ancien lease est révoqué et son matériel secret chiffré est supprimé ; un
nouveau lease court est émis et appliqué, et les bindings projetés sont rafraîchis
comme pour les autres secrets (contrat de projection :
[secret-projection.md](secret-projection.md)). Un changement de mode nettoie l'ancien matériel :
`static` → `lease` supprime l'ancienne référence de secret générée, et `lease` →
`static` révoque le lease actif avant de générer un mot de passe statique. Le
champ `passwordSecret` reste accepté pour la rétrocompatibilité mais est déprécié
pour les nouveaux déploiements : préférez `credentialMode: "lease"` pour les
applications, ou la passerelle de jetons MSI (`sql`, `cache`, `messaging`) pour les
clients qui la supportent.

## Limites connues

- Seuls les moteurs `postgresql` et `mariadb` disposent d'un adaptateur d'application
  admin ; les autres types de ressources ne peuvent pas émettre de credential.
- La rotation HTTP (`POST .../credentials/{leaseUID}/rotate`) révoque puis remplace
  le lease et le mot de passe de façon non atomique : en cas d'échec après révocation,
  l'ancien credential n'est plus utilisable et le remplacement est nettoyé en
  best-effort.
- Le nettoyage des leases expirés dépend de la boucle du contrôleur ou d'un appel
  explicite au cleanup HTTP ; sans contrôleur en cours d'exécution, un lease expiré
  reste visible avec le statut `active` jusqu'à la prochaine passe. Le cleanup HTTP
  vérifie `settings/manage` sur le tenant appelant mais exécute une passe globale des
  leases expirés.
- CLI, portail et Terraform n'exposent pas encore `GET` d'un lease, `rotate` ni le
  cleanup HTTP.
