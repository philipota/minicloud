# Parcours architecte

Cette page résume les décisions et points de vigilance à traiter avant de
concevoir un déploiement MiniCloud. Pour le détail complet, lisez
[la vue d'ensemble architecturale](../architecture-overview.md) puis
[la référence technique](../architecture.md).

## 1. Cadre de conception

MiniCloud cible un **homelab / mini-cloud mono-hôte** avec un control plane Go
et des workloads conteneurisés. Avant de l'utiliser comme socle interne,
validez ces points :

| Question | Réponse MiniCloud |
| --- | --- |
| Quel est le modèle de tenancy ? | isolation logique par tenant, avec RBAC, identités, secrets et clients OIDC par tenant |
| Quel runtime ? | `local-systemd-podman` uniquement (pods + sidecars ; k3s non supporté) |
| Où vit l'état ? | base Ent SQLite / MariaDB / PostgreSQL managé local ou base externe (`*-external`), plus `state-dir` sur disque local |
| Quel niveau de disponibilité ? | redémarrage systemd, sauvegardes, rollback transactionnel ; **pas de HA active/active multi-nœuds** |
| Comment isoler les charges ? | pods séparés, secrets Podman/Kubernetes, volumes par ressource, identité managée et RBAC par scope |
| Comment exposer les services ? | ingress intégré avec TLS interne et ACME public, DNS autoritaire optionnel |
| Comment déclarer l'infrastructure ? | provider OpenTofu + exemple homelab en deux couches, API/CLI/portail pour le reste |

## 2. Topologies de référence

### 2.1 Hôte unique (recommandé pour démarrer)

```text
Utilisateurs
   │ HTTPS/HTTP
   ▼
[ Ingress MiniCloud : 80/443 ]───[ DNS autoritaire : 53 ]
   │
   ▼
[ minicloudd (API + portail + contrôleur) ]
   ├── base Ent locale (SQLite ou MariaDB/PostgreSQL managé)
   ├── state-dir (/var/lib/minicloud, 0700)
   └── Podman/systemd
         ├── pod ressource 1 : app + sidecar MSI + sidecar TLS
         ├── pod ressource 2 : ...
         └── bases managées locales éventuelles
```

Adapté aux homelabs, POC et équipes internes. Les sauvegardes et le rollback
sont la stratégie de continuité.

### 2.2 Control plane avec base externe

Pour séparer la base du serveur ou réutiliser un cluster MariaDB/PostgreSQL
existant, utilisez `--database postgresql-external`, `mariadb-external` ou
`tidb-external` avec un fichier DSN `0600`. MiniCloud reste **mono-nœud** :
la base externe est hors gestion (pas de backup/restauration automatique).
Planifiez la sauvegarde, la restauration et la bascule de la base côté
exploitant.

### 2.3 Runtime k3s — brouillon non supporté

Le mode k3s n'est pas implémenté dans le code actif et n'est pas supporté.
Les réflexions, analyses et pistes d'architecture (multi-nœuds, Traefik
`IngressRoute`, ServiceLB, Ceph, Silo, Artemis, HA) sont conservées dans le
[brouillon k3s multi-nœuds](../drafts/k3s-multinode.md), sans engagement de
compatibilité ni de calendrier.

## 3. Choix structurants à documenter

### Identité et accès

- Définir les **tenants**, souscriptions, projets et resource groups avant de
  choisir les rôles : le RBAC est hiérarchique sur ces portées.
- Préférer les **applications OIDC** (`authorization_code` + PKCE ou
  `client_credentials`/`private_key_jwt`) pour les intégrations utilisateur et
  les services principals pour l'automatisation.
- Pour les workloads : une identité managée **système** ou **user-assigned**
  selon le cycle de vie ; rattachements minimaux et rôles à moindre privilège
  (les rôles d'administration sont refusés aux identités managées).
- Définir une politique MFA pour les administrateurs et une rotation des secrets
  applicatifs (KeyVault unifié, Transit).

### Réseau, DNS et TLS

- Choisir `internalDomain` (défaut `home.lab`) et les zones DNS publiques.
- Décider de l'exposition : interne (PKI MiniCloud) ou publique (ACME
  HTTP-01/TLS-ALPN-01 ou DNS-01 sauvage multi-providers).
- Identifier les flux entrants (80/443, 53 UDP/TCP, 8443 API si exposée) et
  les flux sortants (ACME, DDNS, registres d'images).

### Données, sauvegardes et chiffrement

- Choisir le moteur de base du control plane et la stratégie de sauvegarde
  (archive age ou dépôt content-addressed).
- Définir RPO/RTO et tester une **restauration** : `minicloudctl system restore`
  ou `backup-repo restore`.
- Classer les secrets : KeyVault unifié (coffres plateforme/ressources/internes), Transit, chiffrement de
  configuration, enveloppe post-quantique ; ne jamais stocker de secret dans
  Git ou le state OpenTofu non protégé.

### Catalogues et services

- Vérifier les contrats réellement supportés dans
  [la matrice de conformité](../reference/resource-conformance-matrix.md) et
  [la matrice SDK](../compatibility/cloud-sdk-matrix.md).
- Les services de compatibilité partielle (KeyVault REST, Blob REST,
  messaging HTTP bridge, SQL token validation) ont des limites explicites à
  intégrer dans les choix d'architecture.
- TiDB est réservé à la base de travail externe du control plane ; ce n'est
  pas une ressource cliente ni une base exposée dans DB Studio.

## 4. Frontières de sécurité

Modélisez les flux suivants :

1. **Clients → API/portail** : TLS, authentification, RBAC, CSRF, limitation
   de taille.
2. **Control plane → runtime** : secrets Podman/Kubernetes, fichiers `0600`,
   certificats PKI montés uniquement dans les sidecars.
3. **Pod → sidecar MSI** : endpoint local uniquement ; le pod peut demander
   un jeton pour les identités qui lui sont rattachées. Une application
   compromise peut donc demander les jetons des identités du pod : limiter
   les rattachements, imposer le moindre privilège et utiliser des ressources
   séparées pour isoler des charges.
4. **API → base** : privilège minimal du compte de base, DSN `0600`, aucun
   secret en clair dans les logs.
5. **Validation hors ligne** : un JWT MSI validé hors ligne reste accepté
   jusqu'à expiration ; utiliser l'introspection ou une TTL courte.

## 5. Check-list d'architecture

- [ ] Tenants, souscriptions, projets et groupes de ressources définis.
- [ ] Modèle de rôles et groupes documenté, moindre privilège vérifié.
- [ ] Flux OIDC (utilisateur, application, service principal, MSI) et
      politiques MFA/rotation définis.
- [ ] Base du control plane, sauvegardes, RPO/RTO et test de restauration
      validés.
- [ ] Nommage DNS, certificats, exposition publique/interne et flux réseau
      arrêtés.
- [ ] Politique de secrets et de chiffrement (KeyVault unifié / Coffres & clés, Transit, PQ)
      définie.
- [ ] Limites de compatibilité et de scalabilité acceptées formellement.
- [ ] Plan d'exploitation (logs, alertes, mises à jour, rollback) et
      propriétaires désignés.
- [ ] Licences et conformité : MiniCloud est sous MIT ; vérifier les licences
      des images et dépendances tierces utilisées par les workloads.

## 6. Documents liés

- [Vue d'ensemble architecturale](../architecture-overview.md)
- [Référence technique détaillée](../architecture.md)
- [Guide d'installation](../tutorials/installation.md)
- [Guide d'exploitation](../tutorials/operations.md)
- [Compatibilité SDK cloud](../compatibility/cloud-sdk-matrix.md)
- [MSAL et identité](../compatibility/msal-cloud-identity.md)
- [Spécification PKI/TLS/DNS/MSI](../superpowers/specs/2026-12-23-minicloud-pki-tls-dns-msi.md)

## Schémas de référence

- [Patrons d'intégration et schémas ops/dev](../architecture-patterns.md) : architecture/flux requête, identité et groupes/rôles/OIDC, comptes partagés/`directory-sync`, KeyVault/projection/rotation/audit et patrons par service.
