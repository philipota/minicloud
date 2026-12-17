# Config templates

Les fichiers `*.tpl` sont rendus par `scripts/render_configs.py` vers
`~/.config/arp-homelab/`. Seules les variables non sensibles définies dans
`.env.example` / `.env` sont substituées. Les secrets sont référencés par
fichiers `/run/secrets/...`, jamais par valeur dans un template.
