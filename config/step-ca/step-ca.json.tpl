{
  "address": "0.0.0.0:${STEP_CA_PORT}",
  "dnsNames": ["step-ca.${INTERNAL_DOMAIN}"],
  "root": "/home/step/certs/root_ca.crt",
  "crt": "/home/step/certs/intermediate_ca.crt",
  "key": "/home/step/secrets/intermediate_ca_key",
  "password": "/home/step/secrets/root_ca_password",
  "authority": {
    "provisioners": [
      {
        "type": "ACME",
        "name": "acme",
        "claims": {
          "maxTLSCertDuration": "2160h",
          "defaultTLSCertDuration": "2160h"
        }
      }
    ],
    "policy": {
      "x509": {
        "minTLSCertDuration": "1h",
        "maxTLSCertDuration": "2160h",
        "defaultTLSCertDuration": "2160h"
      }
    }
  },
  "tls": {
    "cipherSuites": ["TLS_AES_128_GCM_SHA256", "TLS_AES_256_GCM_SHA384"],
    "minVersion": "1.3",
    "maxVersion": "1.3"
  },
  "_comment": "Profil aligné Let's Encrypt: CA racine/intermédiaire ECDSA P-384, feuilles ECDSA P-256; bascule PQ (ML-DSA-87) quand Let's Encrypt le proposera."
}
