# Modèle de référence : le bundle est monté dans chaque conteneur
# Host: ${HOMELAB_CONFIG_DIR}/ca/step-ca-root.crt
# Container: /etc/arp-homelab/ca/step-ca-root.crt (ro, Z)
# Variables runtime: SSL_CERT_FILE, REQUESTS_CA_BUNDLE, NODE_EXTRA_CA_CERTS, PGSSLROOTCERT
