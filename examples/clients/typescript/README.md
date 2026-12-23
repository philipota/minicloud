# Client API MiniCloud — TypeScript / Node 22+

Exemple avec `fetch` natif de Node 22 et exécution directe du TypeScript via
`--experimental-strip-types` (ou `tsx` si vous préférez).

```bash
export MINICLOUD_URL="http://127.0.0.1:8443"
export MINICLOUD_TENANT="acme"
export MINICLOUD_CLIENT_ID="<clientId>"
export MINICLOUD_CLIENT_SECRET="<clientSecret>"

npm run dev
```

Pour uniquement vérifier les types (installation optionnelle des devDependencies) :

```bash
npm install
npm run typecheck
```

Le script utilise l'API REST MiniCloud, ne journalise jamais le secret et
affiche le principal, les projets et le nombre de types du catalogue.
