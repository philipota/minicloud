import { hasUnresolvedPlaceholder, resolvePublicUrl } from "./urlSafety.ts";

export type ServiceGuideConnection = {
  label: string;
  value: string;
  qr?: boolean;
  hint?: string;
};

export type ServiceGuideClient = {
  name: string;
  platform: string;
  steps: string[];
};

export type ServiceGuideCommand = {
  label: string;
  command: string;
  note?: string;
};

export type ServiceGuideContext = {
  jid?: string;
  server?: string;
  domain?: string;
  clientPort?: number | string;
  directTls?: boolean;
  portalUrl?: string;
  webUrl?: string;
  websocketUrl?: string;
  boshUrl?: string;
  username?: string;
  endpoint?: string;
  consoleUrl?: string;
  mqttUrl?: string;
  mqttWebSocketUrl?: string;
  amqpUrl?: string;
  topic?: string;
  serviceEndpoint?: string;
  ssoUrl?: string;
  meetingUrl?: string;
  publicOrigin?: string;
  canAdmin?: boolean;
};

export type ServiceGuide = {
  serviceId: string;
  title: string;
  intro: string;
  prerequisites: string[];
  connections: ServiceGuideConnection[];
  clients: ServiceGuideClient[];
  commands: ServiceGuideCommand[];
  security: string[];
  rights: string;
};

function clean(value: unknown): string {
  return typeof value === "string" ? value.trim() : (value === undefined || value === null ? "" : String(value).trim());
}

function connection(
  label: string,
  value: unknown,
  options: { qr?: boolean; hint?: string; origin?: string } = {},
): ServiceGuideConnection | null {
  const raw = clean(value);
  if (!raw || hasUnresolvedPlaceholder(raw)) return null;
  let text = raw;
  if (raw.startsWith("/") || /^[a-z][a-z0-9+.-]*:/i.test(raw)) {
    text = resolvePublicUrl(raw, options.origin || "");
    if (!text) return null;
  }
  return { label, value: text, qr: options.qr !== false, ...(options.hint ? { hint: options.hint } : {}) };
}

function contextConnection(
  context: ServiceGuideContext,
  label: string,
  value: unknown,
  options: { qr?: boolean; hint?: string } = {},
): ServiceGuideConnection | null {
  return connection(label, value, { ...options, origin: clean(context.publicOrigin) });
}

function connections(items: Array<ServiceGuideConnection | null>): ServiceGuideConnection[] {
  const out: ServiceGuideConnection[] = [];
  const seen = new Set<string>();
  for (const item of items) {
    if (!item) continue;
    const key = item.value.trim().toLowerCase();
    if (!key || seen.has(key)) continue;
    seen.add(key);
    out.push(item);
  }
  return out;
}

function hostPort(raw: string, defaultPort: string): { host: string; port: string } {
  const value = clean(raw);
  if (!value) return { host: "<hôte-mqtt>", port: defaultPort };
  try {
    const parsed = new URL(value);
    return { host: parsed.hostname, port: parsed.port || defaultPort };
  } catch {
    const stripped = value.replace(/^[a-z]+:\/\//i, "").replace(/\/.*$/, "");
    const [host, port] = stripped.split(":");
    return { host: host || "<hôte-mqtt>", port: port || defaultPort };
  }
}

function brokerHost(endpoint: string): string {
  const value = clean(endpoint);
  if (!value) return "<hôte-mqtt>";
  try { return new URL(value).hostname || "<hôte-mqtt>"; } catch { return value.replace(/^[a-z]+:\/\//i, "").split("/")[0].split(":")[0] || "<hôte-mqtt>"; }
}

function chatGuide(context: ServiceGuideContext): ServiceGuide {
  const jid = clean(context.jid);
  const server = clean(context.server || context.domain);
  const port = clean(context.clientPort) || "5223";
  const directTls = context.directTls !== false;
  const webUrl = clean(context.webUrl || context.portalUrl);
  const androidSteps = jid
    ? [
        "Installez Snikket Android puis choisissez une connexion manuelle.",
        `Saisissez le JID ${jid}.`,
        `Renseignez le serveur ${server || "indiqué ci-dessous"} et le port ${port}.`,
        `Activez TLS direct (${directTls ? "activé" : "désactivé"}) et connectez-vous avec le mot de passe applicatif affiché une seule fois.`,
      ]
    : [
        "Générez d'abord un mot de passe applicatif dans MiniCloud Chat.",
        "Installez Snikket Android puis choisissez une connexion manuelle.",
        "Reprenez le JID, le serveur, le port et le mot de passe affichés une seule fois.",
      ];
  return {
    serviceId: "chat",
    title: "Comment l'utiliser / me connecter",
    intro: "Connectez-vous d'abord au web MiniCloud Chat via MiniCloud Identity (SSO), ou utilisez les applications XMPP avec votre JID et un mot de passe applicatif à usage unique.",
    prerequisites: [
      "Disposer de la permission shared/chat/use et d'un compte Chat actif.",
      "Pour un client XMPP, générer un mot de passe applicatif dans le panneau ci-dessus.",
      "Utiliser TLS (port client direct " + port + ") et ne jamais désactiver la vérification du certificat.",
    ],
    connections: connections([
      contextConnection(context, "JID XMPP", jid, { qr: false }),
      contextConnection(context, "Serveur XMPP", server),
      contextConnection(context, "Port client", port, { qr: false }),
      contextConnection(context, "Portail web MiniCloud Chat", webUrl),
      contextConnection(context, "URL web", context.webUrl),
      contextConnection(context, "WebSocket XMPP", context.websocketUrl),
      contextConnection(context, "BOSH XMPP", context.boshUrl),
      contextConnection(context, "Endpoint du service", context.serviceEndpoint || context.endpoint),
    ]),
    clients: [
      { name: "Snikket Android", platform: "Android", steps: androidSteps },
      {
        name: "Gajim / Dino", platform: "Desktop Linux, Windows, macOS",
        steps: [
          "Ajoutez un compte XMPP avec votre JID complet (adresse XMPP affichée ci-dessus) et votre mot de passe applicatif.",
          `Dans les réglages avancés, indiquez le serveur ${server || "affiché ci-dessus"}, le port ${port} et TLS direct${directTls ? "" : " désactivé"}.`,
          "Validez le certificat du serveur et laissez la connexion chiffrée s'établir.",
        ],
      },
      {
        name: "MiniCloud Chat web", platform: "Navigateur",
        steps: [
          "« Ouvrir MiniCloud Chat » ouvre ce panneau simple MiniCloud ; utilisez « Ouvrir le portail Snikket » pour la gestion de compte via SSO.",
          "Les administrateurs disposent du lien « Administration Snikket » pour ouvrir directement le panneau d'administration.",
          "Pour un autre client navigateur compatible XMPP, utilisez le WebSocket ou le BOSH affichés ci-dessus.",
        ],
      },
    ],
    commands: [],
    security: [
      "Un mot de passe applicatif est affiché une seule fois ; en demander un nouveau révoque immédiatement le précédent.",
      "Préférez le SSO pour le web et réservez le mot de passe applicatif aux clients XMPP qui ne prennent pas en charge OIDC.",
      "Ne partagez ni votre JID/mot de passe ni une capture d'écran du panneau de credentials.",
    ],
    rights: "Droits : shared/chat/use pour l'interface simple et le SSO ; l'administration Snikket est réservée aux utilisateurs avec le rôle admin Chat (shared/chat/admin ou rôle applicatif admin).",
  };
}

function brokerGuide(context: ServiceGuideContext): ServiceGuide {
  const username = clean(context.username) || "<utilisateur>";
  const mqtt = hostPort(clean(context.mqttUrl), "8883");
  const amqpEndpoint = clean(context.amqpUrl);
  const wssEndpoint = clean(context.mqttWebSocketUrl);
  const consoleUrl = clean(context.consoleUrl || context.endpoint);
  const publishTopic = clean(context.topic) || "events/exemple";
  const commands: ServiceGuideCommand[] = [
    {
      label: "Publier un message MQTT",
      command: `mosquitto_pub -h ${mqtt.host} -p ${mqtt.port} --cafile <ca.pem> -u ${username} -P "$BROKER_PASSWORD" -t ${publishTopic} -m "bonjour"`,
      note: "TLS est obligatoire ; utilisez le mot de passe applicatif dans la variable d'environnement BROKER_PASSWORD, jamais en clair dans un script partagé.",
    },
    {
      label: "S'abonner à un topic MQTT",
      command: `mosquitto_sub -h ${mqtt.host} -p ${mqtt.port} --cafile <ca.pem> -u ${username} -P "$BROKER_PASSWORD" -t "${publishTopic.split("/")[0] || "events"}/#" -v`,
      note: "Remplacez le topic et la file par ceux autorisés par vos ACL sur la ressource messaging/broker.",
    },
  ];
  return {
    serviceId: "broker",
    title: "Comment l'utiliser / me connecter",
    intro: context.canAdmin
      ? "Le panneau MiniCloud Message Broker fournit le compte personnel, le mot de passe applicatif et les points de connexion du courtier. Les clients MQTT/AMQP se connectent directement à Artemis avec TLS ; la console Artemis d'administration est réservée aux administrateurs."
      : "Le panneau MiniCloud Message Broker fournit le compte personnel, le mot de passe applicatif et les points de connexion MQTT/WSS/AMQP du courtier. Les clients MQTT/AMQP se connectent directement à Artemis avec TLS ; la console Artemis d'administration est réservée aux administrateurs et n'est pas proposée aux utilisateurs standards.",
    prerequisites: [
      "Disposer de la permission shared/broker/use et d'une ressource messaging/broker active dans le tenant.",
      "Révéler ou rotationner le mot de passe applicatif pour obtenir le secret de connexion (affiché à la demande uniquement).",
      "Utiliser un client compatible MQTT 5 sur TLS ou AMQP 1.0 avec le certificat CA de la plateforme.",
    ],
    connections: connections([
      context.canAdmin
        ? contextConnection(context, "Console Artemis (administration)", consoleUrl, { hint: "Console web d'administration réservée aux administrateurs (lien Administration Artemis)." })
        : null,
      contextConnection(context, "MQTT TLS (mqtts)", context.mqttUrl, { hint: "Connexion native MQTT 5 sur TLS, port 8883." }),
      contextConnection(context, "MQTT over WebSocket TLS (wss)", wssEndpoint, { hint: "Pour les clients navigateur ou mobiles limités au WebSocket." }),
      contextConnection(context, "AMQP 1.0", amqpEndpoint, { hint: "Accepteur AMQP natif Artemis." }),
      contextConnection(context, "Endpoint du service", context.canAdmin ? context.serviceEndpoint : ""),
    ]),
    clients: [
      {
        name: "MQTT Explorer / MQTTX", platform: "Desktop",
        steps: [
          "Créez une connexion MQTT 5 avec TLS activé et vérifiez le certificat.",
          "Renseignez l'hôte MQTT, le port 8883, le nom d'utilisateur et le mot de passe applicatif de ce panneau.",
          "Abonnez-vous à un topic autorisé et publiez un message de test.",
        ],
      },
      {
        name: "IoT MQTT Panel / MQTT Dash", platform: "Android / iOS",
        steps: [
          "Ajoutez un broker MQTT 5 avec TLS activé.",
          "Utilisez l'adresse MQTT TLS affichée ci-dessus, le compte personnel et le mot de passe applicatif.",
          "Vérifiez que le téléphone fait confiance au certificat de la plateforme avant de publier.",
        ],
      },
      {
        name: "mosquitto_pub / mosquitto_sub", platform: "CLI desktop",
        steps: [
          "Exportez le mot de passe dans BROKER_PASSWORD pour éviter de le mettre dans l'historique du shell.",
          "Utilisez les commandes copiables ci-dessous avec l'hôte et le port MQTT TLS.",
        ],
      },
    ],
    commands,
    security: [
      "TLS est obligatoire pour MQTT ; n'utilisez jamais le port clair 1883.",
      "Le mot de passe est affiché uniquement à la demande ; une rotation invalide immédiatement l'ancien.",
      "Ne proposez pas de QR code pour le mot de passe : réservez les QR aux URL absolues non secrètes.",
      "Les files, topics et adresses accessibles dépendent de la ressource messaging/broker du tenant et de vos ACL. La console Artemis et son lien d'administration sont réservés aux administrateurs ; les utilisateurs standards utilisent uniquement l'interface simple et les endpoints de messagerie.",
    ],
    rights: "Droits : shared/broker/use pour l'interface simple, la révélation et la rotation de votre mot de passe ; l'administration Artemis et les comptes du courtier restent réservés aux admins (shared/broker/admin ou rôle applicatif admin).",
  };
}

function meetGuide(context: ServiceGuideContext): ServiceGuide {
  return {
    serviceId: "meet",
    title: "Comment l'utiliser / me connecter",
    intro: "MiniCloud Meet crée des réunions Jitsi avec lobby et liens à durée limitée. Le créateur modère le lobby sans avoir à s'accepter lui-même.",
    prerequisites: [
      "Permission shared/meet/create pour créer une réunion.",
      "Un navigateur récent (desktop ou mobile) compatible WebRTC ; aucun client à installer.",
    ],
    connections: connections([contextConnection(context, "Lien de réunion", context.meetingUrl)]),
    clients: [
      {
        name: "Navigateur web", platform: "Desktop et mobile",
        steps: [
          "Créez une réunion avec titre, durée et lobby activé si nécessaire.",
          "Partagez uniquement le lien invité ; le lien modérateur et le JWT sont affichés une seule fois et restent secrets.",
          "Les invités avec lobby attendent votre admission ; ouvrez la section Modération du lobby pour les admettre ou les refuser.",
        ],
      },
      {
        name: "Application Jitsi Meet", platform: "Android / iOS",
        steps: [
          "Ouvrez le lien invité dans l'application ou le navigateur mobile.",
          "Saisissez le mot de passe de réunion uniquement s'il a été défini par le créateur.",
        ],
      },
    ],
    commands: [],
    security: [
      "Ne partagez jamais le lien modérateur ni le JWT modérateur : ils donnent le contrôle de la salle.",
      "Les liens et cartes de réunion disparaissent automatiquement à l'expiration ; révoquez une réunion qui n'est plus utile.",
      "Un invité ne peut ni s'auto-admettre ni admettre un autre invité.",
    ],
    rights: "Droits : shared/meet/create pour créer et gérer vos réunions ; la modération du lobby est réservée au propriétaire de la réunion.",
  };
}

function vpnGuide(context: ServiceGuideContext): ServiceGuide {
  return {
    serviceId: "vpn",
    title: "Comment l'utiliser / me connecter",
    intro: "MiniCloud VPN fournit des profils WireGuard personnels. Importez le fichier .conf ou scannez son QR code sur mobile ; les clés privées ne sont jamais relistées.",
    prerequisites: [
      "Permission shared/vpn/connect et un compte VPN actif.",
      "Application WireGuard officielle sur Android, iOS, Windows, macOS ou Linux (NetworkManager).",
    ],
    connections: connections([contextConnection(context, "Endpoint VPN", context.serviceEndpoint || context.endpoint)]),
    clients: [
      {
        name: "WireGuard Android / iOS", platform: "Mobile",
        steps: [
          "Créez un pair, puis affichez sa configuration.",
          "Scannez le QR code de configuration avec l'application WireGuard.",
          "Activez le tunnel et vérifiez le handshake ; révoquez le pair s'il est perdu.",
        ],
      },
      {
        name: "WireGuard desktop / NetworkManager", platform: "Linux, Windows, macOS",
        steps: [
          "Téléchargez le fichier .conf du pair (nom court mc-xxxxxxxx.conf).",
          "Importez-le depuis l'application WireGuard ou via nmcli sur Fedora/GNOME.",
          "Conservez le fichier et le QR code en lieu sûr : ils contiennent la clé privée et la clé pré-partagée.",
        ],
      },
    ],
    commands: [
      {
        label: "Importer le profil avec NetworkManager",
        command: "sudo nmcli connection import type wireguard file ~/Downloads/mc-xxxxxxxx.conf",
        note: "Remplacez le nom par celui du fichier téléchargé ; s'il contient (1), renommez-le avant import.",
      },
    ],
    security: [
      "Le fichier .conf et son QR code contiennent la clé privée : ne les partagez jamais et ne les commitez pas.",
      "Révoquez immédiatement un pair perdu ou compromis, puis créez-en un nouveau.",
      "Le trafic WireGuard est chiffré de bout en bout ; ne désactivez pas la vérification des clés.",
    ],
    rights: "Droits : shared/vpn/connect pour créer, récupérer et révoquer vos pairs VPN personnels.",
  };
}

function genericGuide(
  serviceId: string,
  title: string,
  intro: string,
  prerequisites: string[],
  clients: ServiceGuideClient[],
  security: string[],
  rights: string,
  extraConnections: Array<ServiceGuideConnection | null> = [],
): ServiceGuide {
  return {
    serviceId,
    title: "Comment l'utiliser / me connecter",
    intro,
    prerequisites,
    connections: connections(extraConnections),
    clients,
    commands: [],
    security,
    rights,
  };
}

function notifyGuide(serviceId: string, context: ServiceGuideContext): ServiceGuide {
  const label = serviceId === "ntfy" ? "ntfy" : "Gotify";
  const endpoint = context.serviceEndpoint || context.endpoint;
  const connectionList = connections([
    contextConnection(context, "Endpoint " + label, endpoint),
    contextConnection(context, "SSO MiniCloud Identity", context.ssoUrl),
    contextConnection(context, "Topic personnel", context.topic, { qr: false }),
  ]);
  return {
    serviceId,
    title: "Comment l'utiliser / me connecter",
    intro: "Connectez-vous via MiniCloud Identity (SSO) dans le web, puis créez des jetons personnels pour les applications mobiles ou intégrations.",
    prerequisites: [
      "Permission shared/notify/use et compte de notification actif.",
      "Pour une application mobile sans OIDC, générer un mot de passe applicatif ou un jeton personnel.",
    ],
    connections: connectionList,
    clients: [
      {
        name: serviceId === "ntfy" ? "ntfy Android" : "Gotify Android",
        platform: "Android / iOS",
        steps: [
          "Ajoutez le serveur avec l'endpoint affiché ci-dessus.",
          serviceId === "ntfy"
            ? "Connectez-vous avec le nom d'utilisateur et le mot de passe applicatif, puis abonnez-vous à votre topic personnel."
            : "Utilisez le jeton personnel créé dans MiniCloud Notify pour vous connecter à l'application.",
        ],
      },
      {
        name: "Web / desktop", platform: "Navigateur",
        steps: [
          "Utilisez le bouton SSO MiniCloud Identity : le jeton ou la session est déposé dans le navigateur.",
          "Pour une intégration HTTP, envoyez le jeton personnel dans l'en-tête d'autorisation attendu par le service.",
        ],
      },
    ],
    commands: [],
    security: [
      "Les jetons personnels et mots de passe applicatifs sont affichés une seule fois ; copiez-les immédiatement dans un gestionnaire de secrets.",
      "Ne mettez jamais un jeton dans une URL, un log ou un dépôt Git.",
      "Un jeton révoqué ou rotationné cesse immédiatement de fonctionner.",
    ],
    rights: "Droits : shared/notify/use pour l'accès personnel ; l'administration des canaux reste réservée aux administrateurs.",
  };
}

export function serviceGuide(serviceId: string, context: ServiceGuideContext = {}): ServiceGuide {
  const id = clean(serviceId).toLowerCase();
  switch (id) {
    case "chat":
      return chatGuide(context);
    case "broker":
      return brokerGuide(context);
    case "meet":
      return meetGuide(context);
    case "vpn":
      return vpnGuide(context);
    case "gotify":
    case "ntfy":
      return notifyGuide(id, context);
    case "drive":
      return genericGuide(
        "drive",
        "MiniCloud Drive",
        "Ouvrez MiniCloud Drive via le SSO MiniCloud Identity ; les comptes et quotas personnels sont provisionnés automatiquement.",
        ["Permission shared/drive/use.", "Navigateur récent ou client compatible WebDAV pour les intégrations."],
        [{
          name: "Navigateur web", platform: "Desktop / mobile",
          steps: [
            "Cliquez sur « Ouvrir MiniCloud Drive » : le SSO MiniCloud Identity ouvre votre espace personnel.",
            "Utilisez uniquement le bouton SSO du portail pour la connexion automatique.",
          ],
        }],
        ["Ne partagez pas vos cookies de session ni vos liens de partage privés.", "Les fichiers restent soumis aux droits de votre compte et de votre groupe."],
        "Droits : shared/drive/use ; les rôles applicatifs Drive sont attribués par les groupes.",
        [contextConnection(context, "Endpoint Drive", context.serviceEndpoint || context.endpoint)],
      );
    case "git":
      return genericGuide(
        "git",
        "MiniCloud Git",
        "Forgejo est privé : toutes les pages et tous les dépôts nécessitent une session MiniCloud. Ouvrez Git via le SSO puis clonez le dépôt avec vos identifiants Git.",
        ["Permission shared/git/use.", "Client Git configuré et accès au dépôt privé accordé par votre groupe."],
        [{
          name: "Navigateur web", platform: "Desktop",
          steps: [
            "Cliquez sur « Ouvrir MiniCloud Git » : le SSO ouvre votre session Forgejo sans page anonyme.",
            "Créez ou rejoignez un dépôt privé ; les rôles read/write/admin proviennent des groupes.",
          ],
        }, {
          name: "Git CLI", platform: "Desktop",
          steps: [
            "Récupérez l'URL du dépôt privé dans l'interface Forgejo.",
            "Clonez avec vos identifiants de session Git ; le dépôt reste privé et n'est jamais visible anonymement.",
          ],
        }],
        ["Ne rendez jamais un dépôt public : Git est configuré privé par défaut.", "Ne committez pas de jetons ou mots de passe dans les dépôts."],
        "Droits : shared/git/use et rôle applicatif read/write/admin attribué par groupe.",
        [contextConnection(context, "Endpoint Git", context.serviceEndpoint || context.endpoint)],
      );
    case "dbstudio":
      return genericGuide(
        "dbstudio",
        "MiniCloud Database Studio",
        "Database Studio expose des connexions SQL en lecture seule dérivées de vos droits RBAC ; les credentials restent scellés côté serveur.",
        ["Permission shared/dbstudio/use.", "Accès à au moins une base autorisée pour votre compte."],
        [{
          name: "Navigateur web", platform: "Desktop",
          steps: [
            "Cliquez sur « Ouvrir MiniCloud Database Studio » via le SSO.",
            "Choisissez une base autorisée et explorez les tables en lecture seule.",
          ],
        }],
        ["Ne saisissez pas de mot de passe de base dans des outils tiers non autorisés.", "Les credentials courts émis par l'API ne doivent jamais être partagés."],
        "Droits : shared/dbstudio/use ; seules les bases autorisées par RBAC sont listées.",
        [contextConnection(context, "URL publique", context.serviceEndpoint || context.endpoint)],
      );
    default:
      return genericGuide(
        id || "service",
        "Service MiniCloud",
        "Consultez les informations de connexion et les boutons d'accès ci-dessus. L'accès dépend des permissions attribuées à vos groupes.",
        ["Vérifier que votre groupe possède la permission shared/* correspondante."],
        [],
        ["Ne partagez jamais de secrets ou de jetons dans une URL, un log ou une conversation.", "Privilégiez le SSO MiniCloud Identity lorsqu'il est disponible."],
        "Droits : les permissions et rôles applicatifs sont attribués par les groupes MiniCloud.",
        [contextConnection(context, "Endpoint", context.serviceEndpoint || context.endpoint)],
      );
  }
}
