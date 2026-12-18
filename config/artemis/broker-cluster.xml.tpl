<?xml version="1.0" encoding="UTF-8" standalone="no"?>
<configuration xmlns="urn:activemq"
               xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"
               xsi:schemaLocation="urn:activemq /schema/artemis-configuration.xsd">
  <core xmlns="urn:activemq:core">
    <name>__ARTEMIS_NODE_NAME__</name>
    <persistence-enabled>true</persistence-enabled>
    <journal-type>NIO</journal-type>
    <security-enabled>true</security-enabled>
    <mqtt-subscription-persistence-enabled>true</mqtt-subscription-persistence-enabled>
    <cluster-user>__ARTEMIS_CLUSTER_USER__</cluster-user>
    <cluster-password>__ARTEMIS_CLUSTER_PASSWORD__</cluster-password>

    <acceptors>
      <acceptor name="mqtt-tls">tcp://0.0.0.0:8883?protocols=MQTT;sslEnabled=true;keyStorePath=/certs/server.p12;keyStorePassword=__ARTEMIS_KEYSTORE_PASSWORD__;keyStoreType=PKCS12</acceptor>
      <acceptor name="mqtt-wss">tcp://0.0.0.0:8884?protocols=MQTT;sslEnabled=true;keyStorePath=/certs/server.p12;keyStorePassword=__ARTEMIS_KEYSTORE_PASSWORD__;keyStoreType=PKCS12;webSocketCompressionSupported=true</acceptor>
      <acceptor name="core-cluster">tcp://0.0.0.0:61616?protocols=CORE</acceptor>
    </acceptors>

    <connectors>
      <connector name="self-connector">tcp://__ARTEMIS_NODE_HOST__:61616</connector>
      <connector name="peer-connector">tcp://__ARTEMIS_PEER_HOST__:61616</connector>
    </connectors>

    <cluster-connections>
      <cluster-connection name="artemis-cluster">
        <address/>
        <connector-ref>self-connector</connector-ref>
        <retry-interval>500</retry-interval>
        <use-duplicate-detection>true</use-duplicate-detection>
        <message-load-balancing>ON_DEMAND</message-load-balancing>
        <max-hops>1</max-hops>
        <static-connectors>
          <connector-ref>peer-connector</connector-ref>
        </static-connectors>
      </cluster-connection>
    </cluster-connections>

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
  </core>
</configuration>
