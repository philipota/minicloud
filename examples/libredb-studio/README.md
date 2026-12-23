# LibreDB Studio — composant plateforme externe

Ce répertoire fournit un déploiement de référence **externe** de
[LibreDB Studio](https://libredb.org/) en mode gouvernance pour MiniCloud. MiniCloud
ne démarre ni ne possède ce conteneur : l'opérateur le déploie sur le réseau
interne des bases, expose son URL via l'ingress MiniCloud et configure son
instance dans MiniCloud (`minicloud platform dbstudio config`).

Prérequis :

- PostgreSQL 15+ pour le schéma de gouvernance LibreDB (`bridge`) et le stockage
  interne de Studio ;
- image LibreDB Studio épinglée (`ghcr.io/libredb/libredb-studio:<version>`),
  multi-arch amd64/arm64 ;
- accès réseau interne de Studio vers PostgreSQL/MariaDB/TiDB et CA interne
  MiniCloud ;
- client OIDC `minicloud-dbstudio` créé par MiniCloud Identity et secret client
  récupéré via la commande de rotation MiniCloud.

Le fichier `docker-compose.yml` est un exemple de topologie locale. Il ne
contient aucun secret : copier `studio.env.example` en `.env`, renseigner les
valeurs hors dépôt et protéger le fichier (`0600`). Ne jamais committer `.env`,
le keyring privé ni les mots de passe.

Points de sécurité impératifs :

- `GOVERNANCE_PRIVATE_KEYS_FILE` pointe vers un keyring JSON monté en lecture
  seule (`0400`, uid `1001`) ;
- `JWT_SECRET`, `STORAGE_ENCRYPTION_KEY` et le secret client OIDC sont des
  secrets distincts, générés aléatoirement ;
- `NEXT_PUBLIC_AUTH_PROVIDER=oidc`, `ALLOW_CUSTOM_CONNECTIONS=false`,
  aucun `ADMIN_PASSWORD`/`USER_PASSWORD`/`LAUNCH_TOKEN_SECRET`/seed/sample,
  `LIBREDB_AGENT_ENABLED=false`, `LIBREDB_MCP_ENABLED=false`, aucun `LLM_*` ;
- `GOVERNANCE_ALLOWED_ENGINES=postgres,mysql` (MariaDB et TiDB passent par
  `mysql` côté LibreDB) ;
- les ports PostgreSQL/MariaDB/TiDB ne sont jamais publiés hors du réseau
  interne.

Voir [`docs/operations/libredb-studio.md`](../../docs/operations/libredb-studio.md)
pour la configuration complète, la rotation des clés, les sauvegardes et les
limites.
