# Bundle de confiance step-ca

Le certificat racine public de step-ca est copié dans
`~/.config/arp-homelab/ca/step-ca-root.crt` et monté en lecture seule dans tous
les conteneurs sous `/etc/arp-homelab/ca/step-ca-root.crt`.

En cas de rotation avec chevauchement, le bundle contient temporairement
l'ancienne et la nouvelle racine, puis est remplacé atomiquement.
