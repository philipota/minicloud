#!/bin/sh
# Initialise l'instance Artemis au premier démarrage, applique les templates
# de configuration (source de vérité Git) puis démarre le broker.
set -eu
set +u
HAWTIO_ROLES_ENV="$ARTEMIS_HAWTIO_ROLES"
CLUSTER_ENABLED="$ARTEMIS_CLUSTER_ENABLED"
CLUSTER_USER_ENV="$ARTEMIS_CLUSTER_USER"
CLUSTER_PASSWORD_ENV="$ARTEMIS_CLUSTER_PASSWORD"
NODE_NAME="$ARTEMIS_NODE_NAME"
NODE_HOST="$ARTEMIS_NODE_HOST"
PEER_HOST="$ARTEMIS_PEER_HOST"
set -u
INSTANCE_DIR="$ARTEMIS_INSTANCE_DIR"
if [ -z "$INSTANCE_DIR" ]; then INSTANCE_DIR=/var/lib/artemis-instance; fi
ARTEMIS_HOME="/opt/artemis"
ADMIN_USER="$ARTEMIS_ADMIN_USER"
if [ -z "$ADMIN_USER" ]; then ADMIN_USER=admin; fi
MQTT_USER="$ARTEMIS_MQTT_USER"
if [ -z "$MQTT_USER" ]; then MQTT_USER=mqtt; fi
HAWTIO_ROLES="$HAWTIO_ROLES_ENV"
if [ -z "$HAWTIO_ROLES" ]; then HAWTIO_ROLES=amq,admin,mqtt; fi
case "$HAWTIO_ROLES" in
  *[!A-Za-z0-9_,-]*) echo "ARTEMIS_HAWTIO_ROLES invalide" >&2; exit 1 ;;
esac
if [ ! -f "$INSTANCE_DIR/etc/broker.xml" ]; then
  "$ARTEMIS_HOME/bin/artemis" create "$INSTANCE_DIR" \
    --name artemis \
    --user "$ADMIN_USER" \
    --password "$ARTEMIS_ADMIN_PASSWORD" \
    --require-login --no-autotune \
    --http-host 0.0.0.0 --http-port 8161
  mkdir -p "$INSTANCE_DIR/etc"
  printf '%s=%s\n' "$ADMIN_USER" "$ARTEMIS_ADMIN_PASSWORD" > "$INSTANCE_DIR/etc/artemis-users.properties"
  printf 'admin=%s\n' "$ADMIN_USER" > "$INSTANCE_DIR/etc/artemis-roles.properties"
  # Rôle requis par la console Hawtio embarquée (realm JAAS "activemq")
  printf 'amq=%s\n' "$ADMIN_USER" >> "$INSTANCE_DIR/etc/artemis-roles.properties"
  if [ -n "$ARTEMIS_MQTT_PASSWORD" ]; then
    printf '%s=%s\n' "$MQTT_USER" "$ARTEMIS_MQTT_PASSWORD" >> "$INSTANCE_DIR/etc/artemis-users.properties"
    printf 'mqtt=%s\n' "$MQTT_USER" >> "$INSTANCE_DIR/etc/artemis-roles.properties"
  fi
fi
mkdir -p "$INSTANCE_DIR/etc"
sed_escape() { printf '%s' "$1" | sed 's/[&|\\]/\\&/g'; }
if [ "$CLUSTER_ENABLED" = "true" ]; then
  CLUSTER_USER="$CLUSTER_USER_ENV"
  if [ -z "$CLUSTER_USER" ]; then CLUSTER_USER=artemis-cluster; fi
  CLUSTER_PASSWORD="$CLUSTER_PASSWORD_ENV"
  if [ -z "$CLUSTER_PASSWORD" ] || [ -z "$NODE_NAME" ] || [ -z "$NODE_HOST" ] || [ -z "$PEER_HOST" ]; then
    echo "Cluster Artemis activé mais ARTEMIS_CLUSTER_PASSWORD/NODE_NAME/NODE_HOST/PEER_HOST manquant" >&2
    exit 1
  fi
  case "$CLUSTER_USER$NODE_NAME$NODE_HOST$PEER_HOST" in
    *[!A-Za-z0-9._-]*) echo "Paramètres de cluster invalides" >&2; exit 1 ;;
  esac
  sed -e "s|__ARTEMIS_KEYSTORE_PASSWORD__|$(sed_escape "$ARTEMIS_KEYSTORE_PASSWORD")|g" \
      -e "s|__ARTEMIS_NODE_NAME__|$(sed_escape "$NODE_NAME")|g" \
      -e "s|__ARTEMIS_NODE_HOST__|$(sed_escape "$NODE_HOST")|g" \
      -e "s|__ARTEMIS_PEER_HOST__|$(sed_escape "$PEER_HOST")|g" \
      -e "s|__ARTEMIS_CLUSTER_USER__|$(sed_escape "$CLUSTER_USER")|g" \
      -e "s|__ARTEMIS_CLUSTER_PASSWORD__|$(sed_escape "$CLUSTER_PASSWORD")|g" \
      /config/broker-cluster.xml > "$INSTANCE_DIR/etc/broker.xml"
else
  sed "s|__ARTEMIS_KEYSTORE_PASSWORD__|$ARTEMIS_KEYSTORE_PASSWORD|g" /config/broker.xml > "$INSTANCE_DIR/etc/broker.xml"
fi
cp /config/login.config "$INSTANCE_DIR/etc/login.config"
cp /config/jolokia-access.xml "$INSTANCE_DIR/etc/jolokia-access.xml"
cp /config/management.xml "$INSTANCE_DIR/etc/management.xml"
# Rôles autorisés à se connecter à la console Hawtio (liste séparée par virgules)
sed "s|^HAWTIO_ROLES=.*|HAWTIO_ROLES='$HAWTIO_ROLES'|" \
  "$INSTANCE_DIR/etc/artemis.profile" > "$INSTANCE_DIR/etc/artemis.profile.tmp"
mv "$INSTANCE_DIR/etc/artemis.profile.tmp" "$INSTANCE_DIR/etc/artemis.profile"
exec "$INSTANCE_DIR/bin/artemis" run
