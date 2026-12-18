// Authentification Artemis :
// - OIDC/JWT Authelia via OIDCLoginModule (tokens JWT en password MQTT / console)
// - fallback comptes locaux PropertiesLoginModule (admin + utilisateur MQTT applicatif)
artemis {
    org.apache.activemq.artemis.spi.core.security.jaas.OIDCLoginModule sufficient
        provider="https://${AUTHELIA_DOMAIN}"
        audience="artemis"
        caCertificate="/etc/arp-homelab/ca/step-ca-root.crt"
        identityPaths="preferred_username"
        rolesPaths="groups"
        roleMapping="admins=admin,dns-admins=admin";
    org.apache.activemq.artemis.spi.core.security.jaas.PropertiesLoginModule requisite
        org.apache.activemq.jaas.properties.user="artemis-users.properties"
        org.apache.activemq.jaas.properties.role="artemis-roles.properties";
};
