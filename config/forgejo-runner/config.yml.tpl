log:
  level: info
runner:
  capacity: 1
  timeout: 3h
  labels:
    - docker:host
server:
  url: https://forgejo.${INTERNAL_DOMAIN}
  tls_ca: /etc/arp-homelab/ca/step-ca-root.crt
