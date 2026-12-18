<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<!-- Autorisation JMX/Hawtio : les rôles amq, admin et mqtt disposent des
     fonctions d'administration dans la console web (le port 8161 reste
     interne à homelab-net et protégé par Caddy + Authelia forward_auth).
     Les droits data-plane MQTT restent contrôlés par broker.xml. -->
<management-context xmlns="http://activemq.apache.org/schema">
   <authorisation>
      <allowlist>
         <entry domain="hawtio"/>
      </allowlist>
      <default-access>
         <access method="list*" roles="amq,admin,mqtt"/>
         <access method="get*" roles="amq,admin,mqtt"/>
         <access method="is*" roles="amq,admin,mqtt"/>
      </default-access>
      <role-access>
         <match domain="org.apache.activemq.artemis">
            <access method="list*" roles="amq,admin,mqtt"/>
            <access method="get*" roles="amq,admin,mqtt"/>
            <access method="is*" roles="amq,admin,mqtt"/>
            <access method="set*" roles="amq,admin,mqtt"/>
            <access method="browse*" roles="amq,admin,mqtt"/>
            <access method="count*" roles="amq,admin,mqtt"/>
            <access method="*" roles="amq,admin,mqtt"/>
         </match>
      </role-access>
   </authorisation>
</management-context>
