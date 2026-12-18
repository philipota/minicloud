<?xml version="1.0" encoding="utf-8"?>
<!-- Politique Jolokia pour la console Hawtio derrière Caddy/Authelia.
     TLS terminé par Caddy/internal-tls puis HTTP vers Artemis : ignore-scheme
     est requis pour accepter les origines HTTPS des domaines de la console. -->
<restrict>
    <cors>
        <allow-origin>*://0.0.0.0*</allow-origin>
        <allow-origin>*://localhost*</allow-origin>
        <allow-origin>*://127.0.0.1*</allow-origin>
        <allow-origin>*://artemis.${INTERNAL_DOMAIN}*</allow-origin>
        <allow-origin>*://${ARTEMIS_DOMAIN}*</allow-origin>
        <ignore-scheme/>
        <strict-checking/>
    </cors>
</restrict>
