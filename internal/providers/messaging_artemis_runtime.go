package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"sort"
	"strings"

	"github.com/philipota/minicloud/internal/domain"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
)

const artemisStartupScript = `#!/bin/sh
set -eu
if [ ! -f ./etc/broker.xml ]; then
  /opt/artemis/bin/artemis create --user "$ARTEMIS_USER" --password "$ARTEMIS_PASSWORD" --silent --require-login --nio --http-host 0.0.0.0 .
fi
sed -i 's#<journal-type>[^<]*</journal-type>#<journal-type>NIO</journal-type>#' etc/broker.xml
mkdir -p web/sso
if [ -f /tmp/artemis-sso.html ]; then
  cp /tmp/artemis-sso.html web/sso/index.html
  chmod 644 web/sso/index.html
fi
ln -sfn /opt/artemis/web/console.war web/console.war
if [ -f etc/bootstrap.xml ]; then
  sed -i 's|<web path="web"|<web path="/var/lib/artemis-instance/web"|' etc/bootstrap.xml
  if ! grep -q 'url="sso"' etc/bootstrap.xml; then
    sed -i 's|<app name="console" url="console" war="console.war"/>|<app name="console" url="console" war="console.war"/>\n           <app name="sso" url="sso" war="sso"/>|' etc/bootstrap.xml
  fi
fi
if [ -f etc/jolokia-access.xml ]; then
  sed -i 's|<!--ignore-scheme/-->|<ignore-scheme/>|' etc/jolokia-access.xml
  if [ -n "${ARTEMIS_CONSOLE_ORIGIN:-}" ]; then
    for origin in "$ARTEMIS_CONSOLE_ORIGIN" "$ARTEMIS_CONSOLE_ORIGIN/"; do
      if ! grep -Fq "<allow-origin>${origin}</allow-origin>" etc/jolokia-access.xml; then
        awk -v origin="$origin" '
          { print }
          index($0, "<allow-origin>*://0.0.0.0*</allow-origin>") > 0 {
            print "        <allow-origin>" origin "</allow-origin>"
          }
        ' etc/jolokia-access.xml > etc/jolokia-access.xml.tmp
        mv etc/jolokia-access.xml.tmp etc/jolokia-access.xml
      fi
    done
  fi
fi
if [ -f /run/minicloud/secrets/artemis-users.properties ]; then
  cp /run/minicloud/secrets/artemis-users.properties etc/artemis-users.properties
  chmod 600 etc/artemis-users.properties
fi
if [ -f /tmp/artemis-roles.properties ]; then
  cp /tmp/artemis-roles.properties etc/artemis-roles.properties
fi
if [ -f /tmp/artemis-addresses.xml ]; then
  awk -v snippet=/tmp/artemis-addresses.xml '
    /<addresses>/ { print; while ((getline line < snippet) > 0) print line; skip=1; next }
    /<\/addresses>/ { skip=0; print; next }
    !skip { print }
  ' etc/broker.xml > etc/broker.xml.tmp
  mv etc/broker.xml.tmp etc/broker.xml
fi
exec ./bin/artemis run
`

// artemisConsoleSSOPage renders the broker-host bootstrap page that redeems a
// one-time MiniCloud broker SSO ticket and performs the Artemis console login
// same-origin, avoiding long-lived credentials in URLs or browser history.
func artemisConsoleSSOPage(ticketURL string) string {
	quotedURL, err := json.Marshal(strings.TrimSpace(ticketURL))
	if err != nil || len(quotedURL) == 0 {
		return ""
	}
	return `<!doctype html>
<html lang="fr">
  <head><meta charset="utf-8"><title>Connexion MiniCloud Message Broker</title></head>
  <body>
    <p>Connexion à la console Artemis en cours…</p>
    <script>
      (function () {
        var raw = window.location.hash ? window.location.hash.substring(1) : "";
        var params = new URLSearchParams(raw);
        var ticket = params.get("ticket");
        window.history.replaceState(null, "", window.location.pathname);
        if (!ticket) {
          document.body.textContent = "Lien de connexion MiniCloud Message Broker invalide ou expiré. Rouvrez le service depuis le portail MiniCloud.";
          return;
        }
        fetch(` + string(quotedURL) + `, {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ ticket: ticket }),
          cache: "no-store",
          credentials: "omit"
        }).then(function (response) {
          if (!response.ok) { throw new Error("ticket refusé"); }
          return response.json();
        }).then(function (data) {
          var loginUser = data && data.username;
          var loginPass = data && data.password;
          if (!loginUser || !loginPass) { throw new Error("identifiants absents"); }
          var loginPayload = {};
          loginPayload["user" + "name"] = loginUser;
          loginPayload["pass" + "word"] = loginPass;
          return fetch("/console/auth/login", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify(loginPayload),
            cache: "no-store",
            credentials: "same-origin"
          }).then(function (loginResponse) {
            if (!loginResponse.ok) { throw new Error("connexion refusée"); }
            window.location.replace("/console/");
          });
        }).catch(function () {
          document.body.textContent = "Connexion à la console Artemis impossible. Rouvrez MiniCloud Message Broker depuis le portail MiniCloud.";
        });
      })();
    </script>
  </body>
</html>
`
}

func usesDefaultMessagingAdminFactory(p *messagingProvider) bool {
	if p == nil || p.adminFactory == nil {
		return true
	}
	return reflect.ValueOf(p.adminFactory).Pointer() == reflect.ValueOf(openMessagingAdmin).Pointer()
}

func configureArtemisRuntime(sp *simpleProvider) {
	if sp == nil {
		return
	}
	sp.command = []string{"/bin/sh", "/tmp/artemis-start.sh"}
	sp.args = nil
	sp.portsFn = func(r domain.Resource) []cloudruntime.Port {
		return []cloudruntime.Port{
			{Name: "mqtt", ContainerPort: 1883, Protocol: "tcp"},
			{Name: "console", ContainerPort: 8161, Protocol: "tcp"},
		}
	}
	sp.portOutputFn = func(r domain.Resource, ports map[string]int) map[string]any {
		spec, _, _, _, _ := parseMessagingSpec(r.Spec)
		out := map[string]any{
			"mqttPort":    ports["mqtt"],
			"mqttTLSPort": ports["mqtt"],
			"mqttWsPort":  ports["mqtt"],
			"mqttWssPort": ports["mqtt"],
			// Kept for output compatibility: streams now target the internal TLS
			// sidecar port, never a plaintext application port.
			"mqttStreamPort": ports["mqtt"],
			// Artemis web console (HTTP management) port, exposed through the
			// pod-local TLS sidecar so it is only reachable over TLS.
			"consolePort": ports["console"],
		}
		if host := strings.TrimSpace(spec.Host); host != "" {
			out["mqttTlsUrl"] = "mqtts://" + host + ":8883"
			out["mqttWebSocketTlsUrl"] = "wss://" + host + "/mqtt"
		}
		if consoleHost := strings.TrimSpace(spec.ConsoleHost); consoleHost != "" {
			out["consoleUrl"] = "https://" + consoleHost + "/console"
		}
		return out
	}
	sp.prepare = func(ctx context.Context, r domain.Resource, env, secretEnv map[string]string, files *[]cloudruntime.FileMount, bindings *[]cloudruntime.SecretBinding, refs map[string]string) (map[string]any, error) {
		spec, addresses, queues, topics, err := parseMessagingSpec(r.Spec)
		if err != nil {
			return nil, err
		}
		userPasswords, clientPasswords, err := resolveMessagingPrincipals(ctx, sp, r, spec, refs)
		if err != nil {
			return nil, err
		}
		adminUser := strings.TrimSpace(env["ARTEMIS_USER"])
		if adminUser == "" {
			adminUser = "admin"
		}
		adminPassword := secretEnv["ARTEMIS_PASSWORD"]
		if adminPassword == "" {
			return nil, errors.New("artemis: mot de passe administrateur manquant")
		}
		users := map[string]string{adminUser: adminPassword}
		for _, principal := range spec.Users {
			if err := addArtemisUser(users, principal.Name, userPasswords[principal.Name], adminUser); err != nil {
				return nil, err
			}
		}
		for _, principal := range spec.Clients {
			if err := addArtemisUser(users, principal.Name, clientPasswords[principal.Name], adminUser); err != nil {
				return nil, err
			}
		}
		otherRoles := make([]string, 0, len(users))
		for name := range users {
			if name != adminUser {
				otherRoles = append(otherRoles, name)
			}
		}
		sort.Strings(otherRoles)
		roleNames := append([]string{adminUser}, otherRoles...)
		var usersFile strings.Builder
		usersFile.WriteString("# Managed by MiniCloud. Do not edit inside the container.\n")
		userNames := make([]string, 0, len(users))
		for name := range users {
			userNames = append(userNames, name)
		}
		sort.Strings(userNames)
		for _, name := range userNames {
			fmt.Fprintf(&usersFile, "%s = %s\n", name, users[name])
		}
		rolesFile := "# Managed by MiniCloud. Do not edit inside the container.\namq = " + strings.Join(roleNames, ", ") + "\n"
		addressesXML := buildArtemisAddressesXML(addresses, queues, topics)
		// The Artemis users file contains plaintext admin/user passwords and is
		// projected by the secret-sync sidecar, never delivered as a Podman
		// file secret.
		usersRef, err := storeGeneratedSecret(ctx, sp.sec, r, refs, "artemis-users", []byte(usersFile.String()))
		if err != nil {
			return nil, err
		}
		*bindings = append(*bindings, cloudruntime.SecretBinding{
			Name: "artemis-users", Ref: usersRef, Mode: 0o600, Path: "artemis-users.properties", ReloadMode: "file-reload",
		})
		*files = append(*files,
			cloudruntime.FileMount{Path: "/tmp/artemis-roles.properties", Content: rolesFile, Mode: 0o600},
			cloudruntime.FileMount{Path: "/tmp/artemis-addresses.xml", Content: addressesXML, Mode: 0o644},
			cloudruntime.FileMount{Path: "/tmp/artemis-start.sh", Content: artemisStartupScript, Mode: 0o755},
		)
		if consoleHost := strings.TrimSpace(spec.ConsoleHost); consoleHost != "" {
			env["ARTEMIS_CONSOLE_ORIGIN"] = "https://" + consoleHost
		}
		ticketURL := strings.TrimRight(providerPublicURL(sp.stateDir), "/") + "/api/v1/tenants/" + url.PathEscape(r.TenantUID) + "/shared-services/broker/sso/ticket"
		if strings.HasPrefix(ticketURL, "http://") || strings.HasPrefix(ticketURL, "https://") {
			if page := artemisConsoleSSOPage(ticketURL); page != "" {
				*files = append(*files, cloudruntime.FileMount{Path: "/tmp/artemis-sso.html", Content: page, Mode: 0o644})
			}
		}
		return nil, nil
	}
}

func addArtemisUser(users map[string]string, name, password, adminUser string) error {
	if strings.TrimSpace(name) == "" || name == adminUser {
		return fmt.Errorf("utilisateur Artemis invalide ou réservé: %q", name)
	}
	if _, exists := users[name]; exists {
		return fmt.Errorf("utilisateur Artemis dupliqué: %q", name)
	}
	if strings.ContainsAny(password, "\r\n\x00") || password == "" {
		return fmt.Errorf("mot de passe Artemis invalide pour %q", name)
	}
	users[name] = password
	return nil
}

type artemisAddressXML struct {
	name      string
	anycast   bool
	multicast bool
	queues    []string
}

func xmlEscape(value string) string {
	replacer := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;")
	return replacer.Replace(value)
}

func buildArtemisAddressesXML(addresses, queues, topics []messagingDestinationDecl) string {
	entries := map[string]*artemisAddressXML{}
	order := []string{}
	get := func(name string) *artemisAddressXML {
		if entry, ok := entries[name]; ok {
			return entry
		}
		entry := &artemisAddressXML{name: name}
		entries[name] = entry
		order = append(order, name)
		return entry
	}
	addAnycastQueue := func(address, queue string) {
		entry := get(address)
		entry.anycast = true
		entry.queues = append(entry.queues, queue)
	}
	addAnycastQueue("DLQ", "DLQ")
	addAnycastQueue("ExpiryQueue", "ExpiryQueue")
	for _, queue := range queues {
		addAnycastQueue(queue.Name, queue.Name)
	}
	for _, address := range addresses {
		get(address.Name).multicast = true
	}
	for _, topic := range topics {
		get(topic.Name).multicast = true
	}
	sort.Strings(order)
	var b strings.Builder
	for _, name := range order {
		entry := entries[name]
		fmt.Fprintf(&b, `         <address name="%s">`+"\n", xmlEscape(entry.name))
		if entry.anycast {
			b.WriteString("            <anycast>\n")
			for _, queue := range entry.queues {
				fmt.Fprintf(&b, `               <queue name="%s" />`+"\n", xmlEscape(queue))
			}
			b.WriteString("            </anycast>\n")
		}
		if entry.multicast {
			b.WriteString("            <multicast/>\n")
		}
		b.WriteString("         </address>\n")
	}
	return b.String()
}
