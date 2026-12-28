# Santé et observabilité

Le package `internal/observability` agrège l'état de composants MiniCloud sans
dépendre du serveur HTTP ni des packages métier. Les sondes sont injectées,
testables avec des fakes, et ne manipulent que des métadonnées non secrètes.

## Statuts

| Statut | Signification |
| --- | --- |
| `ok` | Composant opérationnel. |
| `degraded` | Composant encore utilisable mais dégradé (certificat proche de l'expiration, sauvegarde en retard, provider DNS partiellement en échec, aucune sauvegarde). |
| `unavailable` | Composant inutilisable (certificat expiré, store/runtime/OAuth en échec, timeout de sonde, statut invalide). |

Règle d'agrégation : `unavailable` prime sur `degraded`, qui prime sur `ok`.
Un agrégateur sans sonde est `unavailable`. Chaque sonde est exécutée en
parallèle avec un timeout individuel (2 s par défaut) ; l'ordre des composants
du rapport reste l'ordre d'enregistrement.

## Rapport

`Aggregator.Check(ctx)` renvoie un `HealthReport` sérialisable en JSON :

```json
{
  "status": "degraded",
  "components": [
    {
      "name": "pki",
      "status": "degraded",
      "latencyMs": 1,
      "message": "certificat(s) expirant bientôt: leaf-api"
    },
    {
      "name": "store",
      "status": "ok",
      "latencyMs": 2,
      "message": "store opérationnel"
    }
  ],
  "timestamp": "2026-12-23T10:30:00Z"
}
```

`timestamp` est en UTC, `latencyMs` mesure la durée réelle de la sonde (y
compris le timeout).

## Sondes prêtes

| Sonde | Constructeur | Injection | Contrôle |
| --- | --- | --- | --- |
| PKI | `NewPKIProbe(load, warnBefore)` | `func(ctx) ([]CertificateMetadata, error)` | `unavailable` si expiré ou métadonnées invalides, `degraded` si expiration dans `warnBefore` (30 j par défaut), sinon `ok`. Ne jamais fournir de clé privée/PEM. |
| Store | `NewStoreProbe(ping, query)` | `func(ctx) error` pour ping et requête optionnelle | `unavailable` si ping ou requête échoue, `ok` sinon. Peut recevoir directement `st.Ping`. |
| DNS providers | `NewDNSProvidersProbe(check)` | `func(ctx) ([]DNSProviderStatus, error)` | Ignore les providers non configurés. `ok` si aucun configuré ou tous sains, `degraded` si échec partiel, `unavailable` si tous échouent. |
| Runtime | `NewRuntimeProbe(check)` | `func(ctx) error` | `unavailable` en cas d'erreur, `ok` sinon. |
| Backups | `NewBackupsProbe(lastBackup, maxAge)` | `func(ctx) (time.Time, error)` | `degraded` si aucune sauvegarde ou dernière sauvegarde plus ancienne que `maxAge` (24 h par défaut), `unavailable` si la source échoue, `ok` sinon. |
| OAuth/JWKS | `NewOAuthJWKSProbe(check)` | `func(ctx) error` | `unavailable` en cas d'erreur, `ok` sinon. |

Exemple d'instanciation :

```go
agg := observability.NewAggregator(
    observability.Options{
        Timeout: 2 * time.Second,
        Secrets: []string{apiToken},
    },
    observability.NewPKIProbe(loadCertificateMetadata, 30*24*time.Hour),
    observability.NewStoreProbe(st.Ping, nil),
    observability.NewDNSProvidersProbe(checkDNSProviders),
    observability.NewRuntimeProbe(checkRuntime),
    observability.NewBackupsProbe(lastBackupTime, 24*time.Hour),
    observability.NewOAuthJWKSProbe(checkOAuthJWKS),
)
report := agg.Check(ctx)
```

## Secrets et messages

Les messages ne doivent contenir que des noms de composants, des compteurs ou
des erreurs déjà expurgées. `RedactSecrets` masque les motifs courants :
identifiants dans les URL (`scheme://user:pass@host`), paramètres de requête
sensibles, paires `clé=valeur` (`password`, `secret`, `token`, `api_key`,
`client_secret`, etc.), en-têtes `Bearer`/`Basic`, JWT et blocs de clés
privées PEM. `Options.Secrets` permet de masquer en plus des valeurs exactes.
Ne jamais injecter un secret dans un libellé de sonde et préférer les
métadonnées aux réponses brutes des backends.

## Runbook d'exploitation

1. Lire d'abord `report.status` : `unavailable` exige une intervention,
   `degraded` une planification, `ok` ne demande rien.
2. Pour chaque composant non `ok`, utiliser `message` et `latencyMs` :
   - `pki` expiré : renouveler ou faire tourner les certificats concernés ;
     expirant : vérifier la boucle de maintenance avant l'échéance.
   - `store` : vérifier la connectivité/le DSN de la base et les migrations ;
   - `dns-providers` : vérifier les credentials et l'API du provider cité ;
   - `runtime` : vérifier le backend de conteneurs et les permissions ;
   - `backups` : lancer une sauvegarde et vérifier la planification si elle a
     plus de 24 h ou si aucune sauvegarde n'est trouvée ;
   - `oauth-jwks` : vérifier la clé de signature et le matériel JWKS.
3. Un `latencyMs` proche du timeout ou un message « délai de vérification
   dépassé » indique un composant bloqué : corriger avant d'augmenter le
   timeout.
4. En cas de doute sur une fuite de secret, ne pas copier le rapport brut dans
   un ticket ; vérifier `Options.Secrets` et ajouter la valeur exacte si elle
   n'est pas couverte par les motifs par défaut.

## Surface serveur et administration actuelles

Le branchement HTTP existe dans `internal/server/health.go` et
`internal/server/health_metrics.go` :

- `GET /api/v1/health` (permission `settings/read`) agrège aujourd'hui les sondes
  `pki`, `store` et `sharedServices`. Les sondes `dns-providers`, `runtime`,
  `backups` et `oauth-jwks` restent des briques testées dans
  `internal/observability` mais ne sont pas encore injectées dans ce handler.
- `GET /api/v1/pki/status` (permission `settings/read`) expose les métadonnées non
  secrètes des CA racine/intermédiaire, des feuilles et le chemin du trust bundle.
- Handlers d'observabilité prêts dans `internal/server/health_metrics.go` :
  `GET /metrics` (exporter Prometheus texte 0.0.4 avec `minicloud_health_status`,
  `minicloud_health_component_status`, `minicloud_health_component_latency_milliseconds`,
  `minicloud_health_timestamp_seconds` et compteurs injectables redactés),
  `GET /api/v1/health/details` (filtre `?component=` et historique mémoire borné de
  50 snapshots) et `GET /api/v1/health/history`. Ils sont enregistrés par
  `RegisterObservabilityRoutes()` qui est idempotent.
- CLI : `minicloudctl platform health` (table ou JSON) et `minicloudctl pki status`.
- Portail : section **Santé de la plateforme** et **PKI interne** dans **Plateforme →
  Services MiniCloud** ; seules les métadonnées publiques sont affichées.
- Terraform/OpenTofu : data sources `minicloud_health` et `minicloud_pki_status`.
- Tests : `TestObservabilityMetricsRoutePrometheusNoSecrets`,
  `TestHealthDetailsFilterHistoryAndNoSecrets` (serveur) et
  `TestFinalConvergenceObservabilityMetricsAndHealthDetails` (intégration) couvrent
  `/metrics`, le filtrage, l'historique et l'absence de secret.
- `GET /healthz` reste une sonde de liveness minimale non authentifiée (`{"status":
  "ok"}`) sans détail de composants.

Limites : **les routes `/metrics`, `/api/v1/health/details` et
`/api/v1/health/history` sont montées par défaut dans `server.go`** via
`RegisterObservabilityRoutes()` (appelé par `server.New`) et exigent
l'authentification/`settings/read`. Les jauges plateforme `minicloud_edge_*`
ne sont ajoutées que pour un scrape direct loopback disposant de
`settings/manage` et sans en-tête de proxy ; les scrapes via Corvus/ingress ne
les exposent pas. Les tentatives santé/sync sont horodatées dans
`edge/activity` et les settings `edge/status`/`edge/sync` ne sont réécrits que
sur changement d'état. Le rapport `GET /api/v1/health` n'a ni filtre
par composant ni historique et ne remplace pas les sondes internes du contrôleur. Les compteurs métier (Key Vault, Blob, gateways,
credentials, services partagés) sont injectables via
`ConfigureObservabilityMetrics`/`Set*MetricsSource` et ne sont pas alimentés
automatiquement par tous les handlers ; il n'y a ni collecteur/push Prometheus
externe, ni CLI, portail ou Terraform dédiés aux métriques.
