#!/bin/sh
# Initialise l'instance Artemis au premier démarrage puis démarre le broker.
set -eu
INSTANCE_DIR="$ARTEMIS_INSTANCE_DIR"
if [ -z "$INSTANCE_DIR" ]; then INSTANCE_DIR=/var/lib/artemis-instance; fi
ARTEMIS_HOME="/opt/activemq-artemis"
ADMIN_USER="$ARTEMIS_ADMIN_USER"
if [ -z "$ADMIN_USER" ]; then ADMIN_USER=admin; fi
MQTT_USER="$ARTEMIS_MQTT_USER"
if [ -z "$MQTT_USER" ]; then MQTT_USER=mqtt; fi
if [ ! -f "$INSTANCE_DIR/etc/broker.xml" ]; then
  "$ARTEMIS_HOME/bin/artemis" create "$INSTANCE_DIR" \
    --name artemis \
    --user "$ADMIN_USER" \
    --password "$ARTEMIS_ADMIN_PASSWORD" \
    --require-login --no-autotune \
    --http-host 0.0.0.0 --http-port 8161
  mkdir -p "$INSTANCE_DIR/etc"
  sed "s|__ARTEMIS_KEYSTORE_PASSWORD__|$ARTEMIS_KEYSTORE_PASSWORD|g" /config/broker.xml > "$INSTANCE_DIR/etc/broker.xml"
  cp /config/login.config "$INSTANCE_DIR/etc/login.config"
  cp /config/jolokia-access.xml "$INSTANCE_DIR/etc/jolokia-access.xml"
  printf '%s=%s\n' "$ADMIN_USER" "$ARTEMIS_ADMIN_PASSWORD" > "$INSTANCE_DIR/etc/artemis-users.properties"
  printf 'admin=%s\n' "$ADMIN_USER" > "$INSTANCE_DIR/etc/artemis-roles.properties"
  # Rôle requis par la console Hawtio embarquée (realm JAAS "activemq")
  printf 'amq=%s\n' "$ADMIN_USER" >> "$INSTANCE_DIR/etc/artemis-roles.properties"
  if [ -n "$ARTEMIS_MQTT_PASSWORD" ]; then
    printf '%s=%s\n' "$MQTT_USER" "$ARTEMIS_MQTT_PASSWORD" >> "$INSTANCE_DIR/etc/artemis-users.properties"
    printf 'mqtt=%s\n' "$MQTT_USER" >> "$INSTANCE_DIR/etc/artemis-roles.properties"
  fi
fi
exec "$INSTANCE_DIR/bin/artemis" run
