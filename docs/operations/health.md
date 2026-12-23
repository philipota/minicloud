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

Le branchement HTTP (`/healthz` ou route d'administration) reste hors de ce
package afin de ne pas modifier le serveur ; il suffit d'appeler `Check(ctx)`
et de encoder le `HealthReport` en JSON.
