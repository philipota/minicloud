# MiniCloud — Sécurité edge et Mail SaaS (spécification consolidée)

- **Date** : 2026-12-28
- **Statut** : spécification enregistrée ; **sécurité edge active**, **mail / email interne reporté**
- **Contraintes actées** :
  - aucune licence Enterprise, commerciale ou payante ;
  - uniquement des composants open source ;
  - aucune opération manuelle pour déployer/configurer l'edge ;
  - E2EE stricte si le mail est repris : le serveur ne doit jamais détenir de clé privée.

## 1. Décisions actives et reportées

### Actif — sécurité edge pragmatique

1. **Phase 1 : une seule couche Corvus** comme edge public, MiniCloud ingress en écoute interne.
2. **Jetgate** reste un POC/phase ultérieure (version 0.0.1, pas d'audit indépendant).
3. **Double couche** Jetgate public → Corvus interne → MiniCloud ingress : cible différée après validation Jetgate ; **POC Jetgate abandonné pour le moment (2026-12-28)**.
4. Protection anti-DDoS L3/L4 : prérequis fournisseur externe.
5. Pas de CrowdSec/fail2ban dans la première itération ; Stalwart/Corvus fournissent déjà rate limits/bans côté applicatif.
6. Pas de changement du modèle utilisateur (username/UUID) dans cette phase.

### Reporté — mail SaaS et email interne

Sont reportés ensemble :

- service plateforme `mail` et comptes mail automatiques ;
- email interne obligatoire par utilisateur ;
- username immuable / login par pseudo ou UUID ;
- Stalwart Community, Bulwark, `mail-web-router` ;
- OIDC mail, DKIM/SPF/DMARC, domaines personnalisés ;
- OpenPGP PQC/ECC hybride et gestion des clés côté client ;
- chiffrement au repos public-key et LUKS des volumes mail ;
- messagerie externe / réputation IP.

La suite du document conserve ces décisions pour ne pas les perdre lors de la reprise.

---

## 2. Sécurité edge — spécification active

### 2.1 Architecture phase 1 (pragmatique)

```text
Internet
  → anti-DDoS fournisseur
  → Corvus (public 80/443, TLS/ACME, WAF, rate limits, bans IP,
            bot challenge, waiting room, console admin privée)
  → MiniCloud ingress interne (routage host, timeouts, limites, headers)
  → services MiniCloud et applications PaaS
```

### 2.2 Composant Corvus

| Élément | Valeur |
|---|---|
| Image | `ghcr.io/corvus-gateway/gateway:<version épinglée>` |
| Ports publics | `80/tcp`, `443/tcp`, `443/udp` si HTTP/3 |
| Console admin | `:9443` loopback/privée uniquement |
| Volume | `/data` : SQLite, certificats, secrets, cache ; sauvegardé/chiffré |
| Bootstrap | `CORVUS_SETUP_TOKEN_FILE` généré par MiniCloud, `POST /api/setup`, session admin, token API `cvs_…` stocké dans KeyVault |
| Config | sync via API REST ; déploiements versionnés + rollback |
| Durcissement | Pod rootless (`keep-id`, compte `app`), `read_only`, `cap_drop: ALL`, `no-new-privileges`, tmpfs ; ports publics hauts 8080/8443, admin/health en loopback |
| Secrets | setup token, mot de passe admin, token API, credentials DNS/ACME dans KeyVault |

### 2.3 Bootstrap et synchronisation sans opération manuelle

1. MiniCloud génère setup token + mot de passe admin dans KeyVault.
2. Démarrage Corvus durci, volume `/data` persistant.
3. Job `edge-bootstrap` :
   - attend `GET /api/status` (`setup_required=true`) ;
   - `POST /api/setup` ;
   - création du token API `cvs_…` via session admin ;
   - stockage token dans KeyVault.
4. Job `edge-sync` :
   - lit l'état désiré MiniCloud : hosts, upstreams, certificats/ACME, WAF, rate limits, exceptions, bans, waiting rooms ;
   - pousse les changements via l'API ;
   - utilise `/api/deployments` et rollback automatique ;
   - recalcule la dérive périodiquement.
5. Job `edge-health` : statut, certificats, bans, erreurs upstream, métriques.
6. Endpoints session-only Corvus (`/api/settings/network`, `/api/users`, `/api/tokens`, `/api/backup`) : utilisés uniquement par le bootstrap/rotation automatisé via login admin KeyVault ; jamais par un token API.

### 2.4 Politiques de sécurité

- TLS géré par Corvus/ACME ; redirection HTTP→HTTPS.
- WAF actif sur le trafic HTTP public.
- Rate limits par host/route ; bot challenge/waiting room sur UIs navigateur uniquement.
- Autoban IP persistant ; export/consultation via API.
- Bypass explicites et générés depuis une source unique MiniCloud :
  - `/api`, `/identity`, OAuth/OIDC, callbacks ;
  - `/healthz`, métriques internes ;
  - webhooks, Git smart HTTP, API ntfy/Gotify, uploads/streams ;
  - endpoints machine-to-machine.
- Ne pas casser les clients CLI/OpenTofu/mobile.
- Seuils par défaut et exceptions documentés ; tests de non-régression.

### 2.5 Chaîne IP et en-têtes

- Déclarer Corvus comme unique proxy de confiance de l'ingress interne.
- Propager l'IP client réelle via `X-Forwarded-For`/PROXY protocol selon configuration validée.
- Ne jamais appliquer un ban à l'IP interne de Corvus.
- Propager `X-Request-ID` de Corvus → ingress → services → audit.
- `trusted_proxies` strict, rejet des en-têtes falsifiés.

### 2.6 MiniCloud ingress interne

- Écoute privée/loopback ou réseau interne uniquement ; ports 80/443 publics libérés pour Corvus.
- Conserver :
  - routage host ;
  - timeouts (`ReadHeaderTimeout`, ajouter `ReadTimeout`/`WriteTimeout`/`IdleTimeout` selon trafic) ;
  - limites de taille / `MaxBytesReader` ;
  - en-têtes de sécurité ;
  - healthchecks.
- Pas de double WAF/challenge dans cette phase.

### 2.7 Exploitation et sauvegarde

- Volume `/data` Corvus sur stockage chiffré ; backup chiffré séparé.
- Métriques Prometheus/health exposées seulement en interne.
- Logs JSON Corvus redacted, conservés sur volume chiffré.
- Break-glass : compte admin de secours généré et stocké KeyVault, console privée.
- Procédure de rollback : déploiement précédent Corvus ou retour ingress public temporaire.

### 2.8 Critères d'acceptation sécurité phase 1

- Corvus démarre, est bootstrappé et synchronisé sans console ni token manuel.
- Un hôte public passe via Corvus → ingress interne → application.
- API/CLI/OIDC/Git/mobile/webhooks fonctionnent sans faux blocage.
- Attaque SQLi/traversée/scan bloquée/loggée par Corvus.
- Ingress interne non joignable directement depuis Internet.
- Secrets absents des specs, logs, outputs et sauvegardes non chiffrées.
- Rollback testé sur config invalide.
- Health/metrics surveillent Corvus et la chaîne.

---

## 3. Cible différée — double couche Jetgate + Corvus

```text
Internet → anti-DDoS → Jetgate public (TLS/ACME, CRS, rate limits, TCP/TLS mail)
         → Corvus interne (bot challenge, waiting room, autoban, WAF complémentaire)
         → MiniCloud ingress interne → applications
```

- Jetgate : binaire Rust `blackshrub/jetgate`, config `jetgate.conf` générée, `jetgate check`/reload atomique, certificats exposés au mail, forwarding TCP/TLS mail, CRS 4.32.0.
- Corvus : propriétaire unique bot challenge/waiting room/autoban ; WAF complémentaire.
- Un seul propriétaire par fonction : TLS, WAF, rate limits, bans, challenge.
- Jetgate uniquement après POC : version 0.0.1, sans audit indépendant.
- Tests de parité, propagation IP, bans Corvus → Jetgate, rollback par étage.
- Double couche logique ≠ haute disponibilité sur un seul hôte.

---

## 4. Cible différée — Mail SaaS et email interne

### 4.1 Principes

- Service plateforme `mail`, URL utilisateur **`https://mail.minicloud.ar-philipot.fr`**.
- Backend partagé **Stalwart Community** (AGPL-3.0 uniquement ; pas de fonctions Enterprise).
- Frontend **Bulwark** (AGPL-3.0) par tenant derrière `mail-web-router` ; Kolumba (MIT) ou lilmail (MIT/Apache) en alternatives.
- WebUI Stalwart = administration privée uniquement, pas webmail utilisateur.
- Chaque utilisateur humain reçoit une boîte et une adresse interne.
- E2EE stricte : le serveur ne détient jamais de clé privée et ne peut pas lire les messages.
- Chiffrement du stockage LUKS2 + chiffrement public-key Stalwart en défaut.
- Aucune opération manuelle.

### 4.2 Identité et adresses

- `Principal.UID` UUIDv7 immuable.
- `Principal.Username` unique par tenant, immuable, email-safe.
- `Principal.Name` display name modifiable.
- `Principal.Email` email de contact conservé.
- Adresse interne principale : `username@<tenantMailDomain>`.
- Alias technique immuable : `<userUid>@<tenantMailDomain>`.
- Domaine par défaut : `mail.<tenantUid>.<domainePlateforme>` ; domaines personnalisés vérifiés.
- Login MiniCloud : UID, username, email de contact, email interne ; ambiguïté refusée ; rate limiting identifiant+IP ; UUID accepté seulement pour compte local.

### 4.3 Stalwart Community et multi-tenant

- Stalwart Community n'inclut pas multi-tenancy native, SCIM, stockage shardé, télémétrie live.
- Instance partagée en soft multi-tenant par domaines/comptes/ACL, avec validation stricte MiniCloud.
- Si isolation native exigée : instance Community par tenant, sans licence payante.
- Pas de SCIM : provisioning via API admin Stalwart/adaptateur `MailAdapter`.
- Stockage Community : SQLite/RocksDB/PostgreSQL/S3.

### 4.4 OpenPGP E2EE et PQC/ECC

- Aucune clé privée sur Stalwart/MiniCloud/backups/logs.
- Génération/import côté client (Bulwark/app-lock) ; clé publique dans Stalwart, WKD, DNS `OPENPGPKEY`.
- Algorithmes par défaut OpenPGP v6 :
  - chiffrement : ML-KEM-768 + X25519 ;
  - signature : ML-DSA-65 + Ed25519 ;
  - variante haute sécurité : ML-KEM-1024+X448 / ML-DSA-87+Ed448.
- Stalwart `encryptionAtRest` activé avec clé publique, `encryptOnAppend=true`, jamais de clé privée.
- Messages déjà GPG inchangés ; anciens messages clairs : migration explicite.
- Boîte `pending_key` jusqu'à enregistrement clé publique ; pas de livraison en clair.
- Repli classique externe explicite/visible ; pas de downgrade silencieux en mode PQC requis.
- Limites : recherche/antispam/index corps, récupération de clé impossible sans export utilisateur, interopérabilité PQC limitée.

### 4.5 Chiffrement stockage et sauvegardes

- LUKS2 par défaut sur volumes MiniCloud, Stalwart, Corvus, Jetgate, Bulwark et backups.
- Déverrouillage TPM2/Clevis ou KMS/attestation + clé de récupération hors serveur.
- Backups chiffrés séparément ; pas de clé privée OpenPGP dans backups serveur.
- `/tmp`/swap protégés ; logs sans contenu de mail.
- Tester restauration : volume chiffré seul → messages illisibles ; clé utilisateur + backup → lisibles côté client.

### 4.6 Réputation email et IP particulière

- Mail **interne** : pas de dépendance réputation publique.
- Mail **externe** depuis IP résidentielle : port 25 souvent bloqué, PTR/rDNS non maîtrisé, IP dynamique, PBL/plages résidentielles → envoi direct peu fiable.
- MX entrant possible sur IP fixe correctement configurée ; envoi sortant recommandé via smarthost/relais sur IP fixe propre.
- Modes explicites `mail.internal_only` et `mail.external`.
- SPF/DKIM/DMARC/MTA-STS/TLS-RPT/PTR requis en externe.

### 4.7 Jobs mail futurs

`directory-sync-shared`, `mail-backfill`, `mail-dns-sync`, `mail-cert-sync`, `mail-cleanup`, `mail-health`, en plus de `edge-bootstrap/sync/health/bans-sync`.

---

## 5. Analyse des licences — contrainte open source uniquement

| Composant | Licence | Usage retenu |
|---|---|---|
| MiniCloud | MIT | OK |
| Corvus | Apache-2.0 | OK |
| Jetgate | Apache-2.0 | OK |
| Stalwart Community | AGPL-3.0 | OK open source ; **aucune fonction Enterprise/SELv3** |
| Stalwart WebUI | AGPL-3.0 | OK, admin privé |
| Bulwark | AGPL-3.0 | OK open source ; vérifier exception app store provisoire |
| Kolumba | MIT | Alternative |
| lilmail | MIT/Apache-2.0 | Alternative |
| docker-mailserver | MIT | Alternative historique |
| CrowdSec | MIT | Optionnel ; licences Hub à vérifier |
| fail2ban | GPLv2 | Externe uniquement |
| OWASP CRS | Apache-2.0 | OK |
| ntfy | Apache-2.0/GPLv2 | OK service séparé |
| Gotify | MIT | OK |

Obligations pratiques :

- ajouter `THIRD_PARTY_NOTICES.md` et conserver licences/NOTICE ;
- ne pas copier de code AGPL/GPL dans MiniCloud MIT ;
- distribuer Stalwart/Bulwark comme services séparés avec sources/licence ;
- ne jamais activer de clé/licence Enterprise ;
- vérifier les licences des collections CrowdSec/règles tierces avant distribution ;
- valider juridiquement les obligations AGPL avant packaging commercial.

---

## 6. Analyse critique enregistrée

- **Mail reporté** : évite de coupler la livraison sécurité à un chantier identité/mail/OIDC/PGP lourd.
- **Corvus seul d'abord** : pragmatique, réduit le risque Jetgate 0.0.1 et la complexité double couche.
- **Points de vigilance sécurité** :
  - session-only API Corvus à automatiser proprement ;
  - dépendance circulaire MiniCloud ↔ Corvus (prévoir break-glass/rollback) ;
  - propagation IP de confiance ;
  - seuils WAF/rate limits à calibrer sans casser CLI/API/OIDC ;
  - anti-DDoS fournisseur hors code ;
  - pas de CrowdSec/fail2ban intégré initialement.
- **Points de vigilance mail futur** :
  - Stalwart Community non multi-tenant natif/SCIM ;
  - Bulwark par tenant coûteux ; PQC hybride OpenPGP à valider côté client ;
  - perte de clé E2EE irrécupérable ;
  - recherche/antispam limités ;
  - réputation IP résidentielle ;
  - AGPL/Enterprise exclus.

---

## 7. Plan d'implémentation pragmatique

### Phase S1 — Socle edge Corvus (prochaine)

1. Définir l'état désiré edge minimal (hosts/upstreams, politiques par défaut, exceptions).
2. Ajouter le runtime/permissions nécessaires pour déployer Corvus (ports 80/443, volume `/data`, durcissement).
3. Jobs `edge-bootstrap`, `edge-sync`, `edge-health` + stockage secrets KeyVault.
4. Passer MiniCloud ingress en écoute interne ; rendre Corvus public.
5. Politiques WAF/rate limits/bans/bot challenge par profil ; bypass API/CLI/OIDC/Git/webhooks.
6. IP de confiance, `X-Request-ID`, audit/logs, métriques, rollback.
7. Tests charge/faux positifs/rollback.

### Phase S2 — Durcissements complémentaires

- timeouts/limites ingress interne ;
- métriques/alerting ;
- backup chiffré Corvus ;
- ~~POC Jetgate isolé (sans exposition production)~~ — **abandonné pour le moment (décision 2026-12-28)** ; Jetgate reste hors production et seul l'adaptateur réservé fail-closed est conservé.

### Phase S3 — Double couche (si POC validé)

- Jetgate public + Corvus interne ;
- sync bans/parité politiques ;
- migration progressive host par host.

### Hors plan d'implémentation actif

Tout ce qui concerne **mail, email interne, Stalwart, Bulwark, OpenPGP, OIDC mail, DNS/DKIM/SPF/DMARC mail, domaines mail, chiffrement des volumes mail et réputation IP** est explicitement **hors du plan d'implémentation actif**.

Ces éléments restent documentés dans les sections précédentes uniquement comme réflexion différée ; ils ne constituent pas des phases à engager dans le plan sécurité.
