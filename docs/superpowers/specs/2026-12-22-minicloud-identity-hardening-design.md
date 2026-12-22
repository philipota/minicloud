# MiniCloud — durcissement Identity, MFA et sessions

Date : 2026-12-22

## Intention

Poursuivre l’amélioration de MiniCloud à partir de la base de connaissances
(Keycloak, Authelia, webapp-template, Vaultwarden, KeePassDX, etc.) en ajoutant
une MFA TOTP native, une révocation de sessions et une meilleure résilience du
login, sans imposer de date d’expiration aux secrets stockés.

## Décisions

- Migration additive `0010_mfa_security.sql` :
  - `principals.security_stamp` pour invalider les sessions web ;
  - `principal_mfa` pour l’état MFA par principal.
- TOTP RFC 6238 (SHA1, 6 chiffres, période 30 s, fenêtre ±1 pas) dans
  `cloud/internal/auth/totp.go`.
- Secret TOTP chiffré dans `secrets.Service` (clé maître AES-GCM existante),
  référencé par `mfa://<uid>/totp`, sans champ d’expiration.
- 10 codes de récupération générés à l’activation, hachés SHA-256, à usage
  unique, sans expiration.
- Anti-rejeu : le pas de temps TOTP consommé est mémorisé par utilisateur.
- Échec de login TOTP : défi court en mémoire, 5 tentatives maximum par défi.
- Login mot de passe : 5 échecs par identifiant et fenêtre de 5 minutes,
  compteur remis à zéro après succès ; le défi MFA vérifie aussi le tenant
  émetteur et échoue fermé si le service MFA est indisponible.
- Service MFA : 5 échecs maximum par principal et fenêtre de 5 minutes pour la
  confirmation d'enrôlement et la vérification TOTP/code de secours (donc aussi
  la régénération de codes et `disable --code`), remise à zéro après succès ;
  erreur `ErrRateLimited` / HTTP 429.
- Vault : les mises à jour/rotations/suppressions sans `If-Match` utilisent
  quand même la version lue comme contrôle optimiste pour éviter les mises à
  jour perdues concurrentes.
- Les vérifications et consommations de facteurs MFA sont sérialisées par un
  mutex pour empêcher le rejeu concurrent d'un même pas TOTP ou code de secours.
- API self-service : `GET /api/v1/me/mfa`,
  `POST /api/v1/me/mfa/totp/setup|confirm|disable`,
  `POST /api/v1/me/mfa/recovery-codes/regenerate`.
- API admin : `POST /api/v1/tenants/{tenant}/directory/users/{uid}/mfa/reset`.
- Login MiniCloud Identity : après mot de passe valide, si MFA confirmée,
  affichage d’une seconde étape (`mfa_challenge` + cookie lié) avant création
  de session et émission du code OIDC.
- `security_stamp` : rotation au changement de mot de passe, changement
  d’état désactivé, désactivation/réinitialisation MFA ; comparaison stricte
  avec le stamp stocké dans chaque session web, dans l’API et dans le flux SSO.
- CLI : `minicloud identity mfa status|setup|confirm|disable|recovery|reset`.
- Portail : badges MFA dans la liste utilisateurs et bouton de réinitialisation
  MFA dans la fiche utilisateur admin.

## Politique d’expiration

Les secrets stockés (KeyVault, coffre natif, secret TOTP, codes de récupération,
secrets de service principal) n’ont **pas** d’expiration forcée. Seuls les
jetons de session/accès (sessions web, access tokens, refresh tokens) conservent
leur durée de vie normale de sécurité.
