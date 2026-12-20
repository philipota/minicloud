# Applications externes — contrat de déploiement

Les applications métier ne sont pas dans ce dépôt platform/infra. Leur code
vit dans des dépôts séparés et peut être dans n'importe quel langage.

## Contrat

Une application externe est décrite par :

| Élément | Règle |
|---|---|
| **Image** | Image Podman locale (`localhost/<app>:<version>`) ou registre OCI, version épinglée |
| **Réseau** | `homelab-net` (ou compartiment quadletman), pas de pod obligatoire |
| **Ports** | Aucun `PublishPort` hôte ; Caddy fait `reverse_proxy https://<app>.<INTERNAL_DOMAIN>:443` avec `tls_trust_pool` step-ca |
| **TLS interne** | Endpoint HTTPS avec certificat ECDSA P-256 signé par step-ca (aligné Let's Encrypt aujourd'hui ; ML-DSA-87 quand LE passera au PQ) ; l'app expose la TLS nativement ou un sidecar terminateur TLS est utilisé |
| **OIDC** | `issuer = https://auth.ar-philipot.fr` ; client déclaré dans Authelia ; secret dans Podman secret / vaultwarden-secrets-api |
| **Secrets** | Aucune valeur dans le dépôt ; noms de secrets + référence vaultwarden-secrets-api avec clé à scope |
| **Données** | Volume dédié sous `~/.local/share/arp-homelab/<app>/` avec `:Z` |
| **Ressources** | `MemoryMax`, `CPUQuota` définis |
| **Certificats** | Montage du bundle `/etc/arp-homelab/ca/step-ca-root.crt` + renouvellement automatique |
| **PostgreSQL** | Si base : `sslmode=verify-full`, `PGSSLROOTCERT` vers le bundle step-ca, base/utilisateur dédiés |
| **Stockage objet S3** | Optionnel : API Silo `https://s3.home.lab` (cert step-ca, clé d'accès/secret dédiée créée dans la console `https://silo.ar-philipot.fr`, aucun bucket anonyme par défaut) |

## Exemple minimal

Voir `apps/_template/app.env.example`. Aucun fichier de ce dossier ne doit
contenir de secret réel.

## Roadmap

1. Build de l'image dans le dépôt de l'application.
2. Déclaration runtime dans quadletman (compartiment) ou Quadlet généré.
3. Ajout de la route Caddy + client OIDC Authelia.
4. Injection des secrets via vaultwarden-secrets-api avec une clé API à scope.
5. Si l'application a besoin de stockage objet : créer un bucket et une clé S3
   dédiée dans Silo (`s3.home.lab` en interne, `s3.ar-philipot.fr` en public),
   monter le bundle step-ca et ne jamais utiliser le compte root Silo.
