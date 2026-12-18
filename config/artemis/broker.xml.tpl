<?xml version="1.0" encoding="UTF-8" standalone="no"?>
<configuration xmlns="urn:activemq"
               xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"
               xsi:schemaLocation="urn:activemq /schema/artemis-configuration.xsd">
  <core xmlns="urn:activemq:core">
    <name>artemis</name>
    <persistence-enabled>true</persistence-enabled>
    <journal-type>NIO</journal-type>
    <security-enabled>true</security-enabled>
    <mqtt-subscription-persistence-enabled>true</mqtt-subscription-persistence-enabled>
    <!-- MQTT 3.1/3.1.1/5.0 + QoS 0/1/2, TLS direct (8883) et WSS (8884) -->
    <acceptors>
      <acceptor name="mqtt-tls">tcp://0.0.0.0:8883?protocols=MQTT;sslEnabled=true;keyStorePath=/certs/server.p12;keyStorePassword=__ARTEMIS_KEYSTORE_PASSWORD__;keyStoreType=PKCS12</acceptor>
      <acceptor name="mqtt-wss">tcp://0.0.0.0:8884?protocols=MQTT;sslEnabled=true;keyStorePath=/certs/server.p12;keyStorePassword=__ARTEMIS_KEYSTORE_PASSWORD__;keyStoreType=PKCS12;webSocketCompressionSupported=true</acceptor>
    </acceptors>
    <security-settings>
      <security-setting match="#">
        <permission type="createNonDurableQueue" roles="admin,mqtt"/>
        <permission type="deleteNonDurableQueue" roles="admin,mqtt"/>
        <permission type="createDurableQueue" roles="admin,mqtt"/>
        <permission type="deleteDurableQueue" roles="admin,mqtt"/>
        <permission type="createAddress" roles="admin,mqtt"/>
        <permission type="deleteAddress" roles="admin,mqtt"/>
        <permission type="consume" roles="admin,mqtt"/>
        <permission type="browse" roles="admin,mqtt"/>
        <permission type="send" roles="admin,mqtt"/>
        <permission type="manage" roles="admin"/>
      </security-setting>
    </security-settings>
    <address-settings>
      <address-setting match="#">
        <dead-letter-address>DLQ</dead-letter-address>
        <max-size-bytes>104857600</max-size-bytes>
        <address-full-policy>PAGE</address-full-policy>
        <auto-delete-queues>false</auto-delete-queues>
      </address-setting>
    </address-settings>
    <!-- Cluster 2 nœuds : activer ARTEMIS_CLUSTER_ENABLED=true et utiliser
         config/artemis/broker-cluster.xml.tpl (accepteur CORE 61616, connecteurs
         statiques et identifiants cluster). -->
  </core>
</configuration>
