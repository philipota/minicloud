# Politique de sécurité

## Versions supportées

Les correctifs de sécurité sont appliqués sur la branche `main` et sur la
dernière release `minicloud-v*`. Les versions antérieures ne reçoivent pas de
correctif dédié ; mettez à jour vers la dernière release avant de signaler un
problème.

## Signaler une vulnérabilité

**Ne créez pas d'issue publique pour une vulnérabilité.**

Utilisez le canal privé **GitHub Security Advisories** du dépôt :
`Security` → `Report a vulnerability`.

Indiquez si possible :

- la version ou le commit concerné et la plateforme d'exécution
  (`local-systemd-podman`) ;
- le composant touché (`minicloudd`, portail, API, provider OpenTofu, MSI sidecar,
  PKI, DNS/ingress, sauvegardes, Database Studio…) ;
- l'impact, les conditions d'exploitation et une reproduction minimale ;
- les journaux utiles, **expurgés de tout secret** (jetons, mots de passe, clés
  privées, DSN, cookies de session).

Merci de laisser un délai raisonnable pour l'analyse et la publication d'un
correctif coordonné.

## Périmètre

Sont dans le périmètre les composants du dépôt : serveur `minicloudd`, CLI
`minicloudctl`, portail SvelteKit embarqué, provider OpenTofu, sidecars MSI/TLS,
PKI interne, services de secrets/chiffrement, sauvegardes, DNS/ingress, API et
intégrations de compatibilité.

Ne sont pas des vulnérabilités du projet :

- un secret volontairement placé dans un fichier d'exemple ou un test à valeur
  factice ;
- un déploiement qui expose volontairement l'API sans TLS ou qui utilise un
  mot de passe faible ;
- les limites explicitement documentées dans
  [docs/architecture-overview.md](docs/architecture-overview.md) et
  [docs/administration.md](docs/administration.md) (mono-nœud, bases externes
  hors gestion, validation JWT hors ligne, services de compatibilité partiels).

## Bonnes pratiques de déclaration

- Ne joignez jamais de secret réel, de clé privée ou de dump d'état.
- Préférez un binaire de preuve ou des journaux expurgés.
- Signalez séparément les problèmes de sécurité des dépendances amont via leurs
  canaux habituels ; le dépôt exécute Gitleaks, Semgrep, `govulncheck`,
  `npm audit` et Trivy dans `.github/workflows/security.yml`.
