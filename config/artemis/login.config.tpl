// Authentification Artemis 2.57 (image officielle apache/artemis) :
// - OIDCLoginModule (JAAS, Artemis 2.54+) : le client MQTT présente un JWT
//   Authelia dans le champ password (le username est ignoré par le module),
//   signature JWKS/audience/exp/preferred_username/groups vérifiés.
// - fallback PropertiesLoginModule : compte admin console et compte MQTT local.
// Domaine JAAS "activemq" référencé par bootstrap.xml et Hawtio.
activemq {
    org.apache.activemq.artemis.spi.core.security.jaas.OIDCLoginModule sufficient
        provider="https://authelia.${INTERNAL_DOMAIN}"
        audience="artemis"
        caCertificate="/etc/arp-homelab/ca/step-ca-root.crt"
        requiredClaims="aud,iss,sub,exp,preferred_username"
        identityPaths="preferred_username"
        rolesPaths="groups"
        roleMapping="admins=admin,mqtt=mqtt";
    org.apache.activemq.artemis.spi.core.security.jaas.PropertiesLoginModule sufficient
        org.apache.activemq.jaas.properties.user="artemis-users.properties"
        org.apache.activemq.jaas.properties.role="artemis-roles.properties";
};
