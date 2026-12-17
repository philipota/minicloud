# quadletman (service hôte)

quadletman est un composant tiers (beta) destiné aux futures applications
externes. Il ne gère pas les couches 0/1/2/4 ni les Quadlets de la plateforme.

- Installé comme service système via `host/quadletman/install.sh` (version épinglée).
- Écoute uniquement en local et est exposé derrière Caddy + Authelia
  (`quadletman.<INTERNAL_DOMAIN>`).
- `QUADLETMAN_SECURE_COOKIES=true`, jamais de `QUADLETMAN_TEST_AUTH_USER`.
- Aucune application métier n'est incluse dans ce dépôt.
