# Credentials de base de données courts

Les credentials DB sont des leases courts adossés à une ressource `postgresql` ou
`mariadb`. Le mot de passe est chiffré dans le coffre MiniCloud (`SecretRef`) et n'est
renvoyé qu'une fois, dans la réponse d'émission. L'audit, les listes et les erreurs ne
contiennent jamais le mot de passe.

## API

Routes scopées à la ressource :

- `POST /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/providers/{provider}/{type}/{name}/credentials:issue`
  avec `{"user": "app", "ttlSeconds": 600}` (TTL par défaut 3600, bornes 30 à 86400 s).
- `GET .../credentials` : liste les leases (UID, utilisateur, statut, expiration,
  `secretRef`, dates) sans mot de passe.
- `DELETE .../credentials/{leaseUID}` : révoque le lease et supprime l'utilisateur SQL.

Permissions : `credentials/issue` pour émettre et révoquer, `resources/read` pour
lister. L'audit enregistre `credentials.issue` et `credentials.revoke` avec l'UID du
lease et le nom d'utilisateur, jamais le secret.

## Application au moteur et nettoyage

- À l'émission, le serveur crée le mot de passe, l'applique au moteur SQL via une
  connexion admin (PostgreSQL `CREATE/ALTER ROLE`, MariaDB `CREATE USER`/`ALTER USER`),
  puis persiste le lease. En cas d'échec, l'utilisateur et le lease sont nettoyés en
  best-effort.
- À la révocation, l'utilisateur SQL est supprimé avant la révocation du lease.
- Le contrôleur exécute `CleanupExpiredCredentials` à chaque passe (`RunOnce`) via
  `credentials.Broker`/`credentials.Applier` : les utilisateurs SQL expirés sont
  révoqués et les secrets/leases nettoyés. Il n'existe pas de route HTTP de nettoyage
  manuel.
- Le mot de passe n'est jamais renvoyé après l'émission ; il n'existe ni route de
  rotation/renouvellement dédiée ni route `GET .../credentials/{leaseUID}`.

## CLI

```bash
# Lister par UID de ressource (ou par coordonnées --project/--group/--provider/--type/--name)
minicloud db credentials list --resource <resource-uid> --output table

# Émettre un credential court (le mot de passe est affiché dans cette commande)
minicloud db credentials issue --resource <resource-uid> --user app --ttl-seconds 600

# Révoquer (confirmation --yes requise en mode non interactif)
minicloud db credentials revoke --resource <resource-uid> --lease <lease-uid> --yes
```

## Portail

Dans **Ressources → ressource DB → Credentials DB**, un utilisateur autorisé peut
émettre un credential court (utilisateur + TTL), voir le mot de passe une seule fois,
copier sa valeur, lister les leases sans secret et révoquer un lease actif. Sans
permission, l'onglet reste en lecture seule et signale `credentials/issue`.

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
La data source n'expose jamais de mot de passe.

## Tests et adaptateurs

Le test d'intégration `TestDatabaseCredentialLeasesWithFakeDBIntegration`
(`internal/integration/surfaces_test.go`) utilise un provider DB et un
`credentials.DatabaseAdmin` factices pour vérifier l'émission, l'application du mot de
passe, l'absence de fuite dans la liste/l'audit et la révocation. En exploitation,
`CredentialDatabaseAdmin` est résolu depuis le provider de la ressource
(`postgresql`/`mariadb`) ; une erreur d'adaptateur ou de connexion renvoie une erreur
sanitisée sans mot de passe.

## Limites connues

- Seuls les moteurs `postgresql` et `mariadb` disposent d'un adaptateur d'application
  admin ; les autres types de ressources ne peuvent pas émettre de credential.
- La rotation se fait par révocation puis nouvelle émission (pas de route atomique).
- Le nettoyage des leases expirés dépend du boucle du contrôleur ; sans contrôleur en
  cours d'exécution, un lease expiré reste visible avec le statut `active` jusqu'à la
  prochaine passe.
