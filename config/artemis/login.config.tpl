// Authentification Artemis : OIDC/JWT Authelia (OIDCLoginModule 2.54+)
// Les clients MQTT peuvent présenter un JWT Authelia dans le champ password
// ou utiliser mTLS (certificats step-ca) ; la console web est protégée par
// Caddy + Authelia forward_auth.
artemis {
    org.apache.activemq.artemis.spi.core.security.jaas.OIDCLoginModule required
        provider="https://${AUTHELIA_DOMAIN}"
        audience="artemis"
        caCertificate="/etc/arp-homelab/ca/step-ca-root.crt"
        identityPaths="preferred_username"
        rolesPaths="groups"
        roleMapping="admins=admin,dns-admins=admin"
        ;
};
