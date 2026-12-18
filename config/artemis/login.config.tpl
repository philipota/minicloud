// Authentification Artemis 2.44 (image officielle) :
// - domaine JAAS "activemq" (référencé par bootstrap.xml et Hawtio)
// - comptes locaux admin + utilisateur MQTT applicatif (PropertiesLoginModule)
// - OIDC/JWT JAAS (OIDCLoginModule) n'existe qu'à partir d'Artemis 2.54, non
//   publié dans l'image Docker officielle apache/activemq-artemis:2.44.0 ;
//   la console est protégée en amont par Caddy + Authelia forward_auth.
activemq {
    org.apache.activemq.artemis.spi.core.security.jaas.PropertiesLoginModule required
        org.apache.activemq.jaas.properties.user="artemis-users.properties"
        org.apache.activemq.jaas.properties.role="artemis-roles.properties";
};
