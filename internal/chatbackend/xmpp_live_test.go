package chatbackend

import (
	"bufio"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/chatjid"
)

// TestLiveSnikketXMPPFlow is an opt-in end-to-end test against a running
// Snikket server (for example the local podman test container used during
// development). It exercises real provisioning, XMPP direct TLS 5223, SCRAM,
// presence, direct message and MUC, then deletion.
func TestLiveSnikketXMPPFlow(t *testing.T) {
	if os.Getenv("MINICLOUD_CHAT_E2E_LIVE") != "1" {
		t.Skip("set MINICLOUD_CHAT_E2E_LIVE=1 and MINICLOUD_CHAT_E2E_CONTAINER to run the live Snikket test")
	}
	container := strings.TrimSpace(os.Getenv("MINICLOUD_CHAT_E2E_CONTAINER"))
	if container == "" {
		t.Skip("MINICLOUD_CHAT_E2E_CONTAINER required")
	}
	domain := strings.TrimSpace(os.Getenv("MINICLOUD_CHAT_E2E_DOMAIN"))
	if domain == "" {
		domain = "chat.example.test"
	}
	prosodyURL := strings.TrimSpace(os.Getenv("MINICLOUD_CHAT_E2E_PROSODY_URL"))
	if prosodyURL == "" {
		prosodyURL = "http://127.0.0.1:5280"
	}
	c2sAddr := strings.TrimSpace(os.Getenv("MINICLOUD_CHAT_E2E_C2S_ADDR"))
	if c2sAddr == "" {
		c2sAddr = "127.0.0.1:5223"
	}
	adminPass := strings.TrimSpace(os.Getenv("MINICLOUD_CHAT_E2E_ADMIN_PASSWORD"))
	if adminPass == "" {
		adminPass = "live-admin-password"
	}
	cfg := Config{
		Token: "live-token", ProsodyURL: prosodyURL, AdminUsername: "minicloud-admin",
		AdminPassword: adminPass, ProsodyctlPath: "prosodyctl",
		Runner:  podmanExecRunner{container: container},
		DataDir: t.TempDir(), Domain: domain, PublicURL: "https://" + domain, Clock: time.Now,
	}
	backend, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	credential := func(name string) Credential {
		ext := "tenant-live:" + name + "@chat.minicloud"
		payload := accountRequest{
			ServiceID: "chat", ExternalID: ext, TenantUID: "tenant-live", PrincipalUID: "u-" + name,
			Name: name, Groups: []string{}, Roles: []string{},
		}
		if err := backend.putAccount(context.Background(), ext, payload); err != nil {
			t.Fatalf("put %s: %v", name, err)
		}
		issued, err := backend.issueCredential(context.Background(), ext)
		if err != nil {
			t.Fatalf("credential %s: %v", name, err)
		}
		return issued
	}
	alice := credential("alice-live")
	bob := credential("bob-live")
	for _, c := range []Credential{alice, bob} {
		if c.PortalURL != "https://"+domain+"/" || c.ClientPort != 5223 || !c.DirectTLS ||
			c.WebSocketURL != "wss://"+domain+"/xmpp-websocket" || c.BOSHURL != "https://"+domain+"/http-bind" {
			t.Fatalf("credential context public fields=%+v", c)
		}
	}
	if base := strings.TrimRight(os.Getenv("MINICLOUD_CHAT_E2E_HTTP_BASE"), "/"); base != "" {
		req, err := http.NewRequest(http.MethodGet, base+"/login", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = domain
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET portal login: %v", err)
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Snikket Login") {
			t.Fatalf("Snikket portal login status=%d body=%s", resp.StatusCode, body)
		}
		boshBody := `<body rid="1" to="` + domain + `" xml:lang="en" wait="60" hold="1" xmlns="http://jabber.org/protocol/httpbind"/>`
		boshReq, _ := http.NewRequest(http.MethodPost, base+"/http-bind", strings.NewReader(boshBody))
		boshReq.Host = domain
		boshReq.Header.Set("Content-Type", "text/xml; charset=utf-8")
		boshResp, err := http.DefaultClient.Do(boshReq)
		if err != nil {
			t.Fatalf("POST BOSH: %v", err)
		}
		boshRaw, _ := io.ReadAll(io.LimitReader(boshResp.Body, 1<<20))
		boshResp.Body.Close()
		if boshResp.StatusCode != http.StatusOK || !strings.Contains(string(boshRaw), "httpbind") {
			t.Fatalf("BOSH status=%d body=%s", boshResp.StatusCode, boshRaw)
		}
	}
	defer func() {
		_ = backend.deleteAccount(context.Background(), "tenant-live:alice-live@chat.minicloud")
		_ = backend.deleteAccount(context.Background(), "tenant-live:bob-live@chat.minicloud")
	}()

	aliceConn := dialXMPP(t, c2sAddr, domain)
	aliceConn.authenticate(t, alice.Username, alice.Password, "alice-test")
	bobConn := dialXMPP(t, c2sAddr, domain)
	bobConn.authenticate(t, bob.Username, bob.Password, "bob-test")
	aliceConn.sendPresence(t, "")
	bobConn.sendPresence(t, "")

	// Direct chat message delivered in real time.
	aliceConn.sendRaw(t, fmt.Sprintf(`<message type='chat' to='%s' id='m1'><body>bonjour-bob</body></message>`, bob.JID))
	msg := bobConn.waitFor(t, "message", 5*time.Second, func(n *xmlNode) bool {
		return n.textOf("body") == "bonjour-bob"
	})
	if msg == nil {
		t.Fatal("bob did not receive direct message")
	}

	// MUC room on the Snikket groups.<domain> component.
	room := fmt.Sprintf("minicloud-%d@groups.%s", time.Now().UnixNano()%1000000, domain)
	aliceConn.sendRaw(t, fmt.Sprintf(`<presence to='%s/alice'><x xmlns='http://jabber.org/protocol/muc'/></presence>`, room))
	// Wait for Alice's own MUC occupant presence, then unlock the room with the
	// standard instant-room owner submission.
	if presence := aliceConn.waitFor(t, "presence", 5*time.Second, func(n *xmlNode) bool {
		return strings.HasPrefix(n.attr("from"), room+"/alice") && n.attr("type") != "error"
	}); presence == nil {
		t.Fatal("alice did not join MUC room")
	}
	aliceConn.sendRaw(t, fmt.Sprintf(`<iq type='set' id='create1' to='%s'><query xmlns='http://jabber.org/protocol/muc#owner'><x xmlns='jabber:x:data' type='submit'/></query></iq>`, room))
	if result := aliceConn.waitFor(t, "iq", 5*time.Second, func(n *xmlNode) bool { return n.attr("id") == "create1" }); result == nil {
		t.Fatal("MUC instant room creation failed")
	}
	bobConn.sendRaw(t, fmt.Sprintf(`<presence to='%s/bob'><x xmlns='http://jabber.org/protocol/muc'/></presence>`, room))
	if presence := bobConn.waitFor(t, "presence", 5*time.Second, func(n *xmlNode) bool {
		return strings.HasPrefix(n.attr("from"), room+"/bob") && n.attr("type") != "error"
	}); presence == nil {
		t.Fatal("bob did not join MUC room")
	}
	aliceConn.sendRaw(t, fmt.Sprintf(`<message type='groupchat' to='%s' id='m2'><body>salut-le-groupe</body></message>`, room))
	mucMsg := bobConn.waitFor(t, "message", 5*time.Second, func(n *xmlNode) bool {
		return n.textOf("body") == "salut-le-groupe" && strings.HasPrefix(n.attr("from"), room+"/")
	})
	if mucMsg == nil {
		t.Fatal("bob did not receive MUC groupchat message")
	}

	// Deletion removes both accounts from Snikket/PProsody.
	for _, name := range []string{"alice-live", "bob-live"} {
		ext := "tenant-live:" + name + "@chat.minicloud"
		if err := backend.deleteAccount(context.Background(), ext); err != nil {
			t.Fatalf("delete %s: %v", name, err)
		}
		if err := backend.deleteAccount(context.Background(), ext); err != nil {
			t.Fatalf("idempotent delete %s: %v", name, err)
		}
		jid, _ := chatjid.CanonicalJID(ext, domain)
		localpart, _, _ := strings.Cut(jid, "@")
		if _, exists, err := backend.snikket.getUser(context.Background(), localpart); err != nil || exists {
			t.Fatalf("deleted user %s still exists=%v err=%v", name, exists, err)
		}
	}
}

type xmlNode struct {
	Name     xml.Name
	Attrs    []xml.Attr
	Text     string
	Children []*xmlNode
}

func (n *xmlNode) attr(name string) string {
	if n == nil {
		return ""
	}
	for _, a := range n.Attrs {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

func (n *xmlNode) textOf(local string) string {
	if n == nil {
		return ""
	}
	for _, child := range n.Children {
		if child.Name.Local == local {
			return child.Text
		}
	}
	return ""
}

type podmanExecRunner struct{ container string }

func (r podmanExecRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	full := append([]string{"exec", r.container, name}, args...)
	return exec.CommandContext(ctx, "podman", full...).CombinedOutput()
}

type xmppTestConn struct {
	t      *testing.T
	conn   *tls.Conn
	reader *bufio.Reader
	dec    *xml.Decoder
	domain string
	stack  []*xmlNode
}

func dialXMPP(t *testing.T, addr, domain string) *xmppTestConn {
	t.Helper()
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	conn, err := tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{
		ServerName:         domain,
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: true, // self-signed internal test certificate on the live test host
	})
	if err != nil {
		t.Fatalf("dial direct TLS %s: %v", addr, err)
	}
	reader := bufio.NewReader(conn)
	c := &xmppTestConn{t: t, conn: conn, reader: reader, dec: xml.NewDecoder(reader), domain: domain}
	t.Cleanup(func() { _ = conn.Close() })
	c.openStream()
	return c
}

func (c *xmppTestConn) sendRaw(t *testing.T, raw string) {
	t.Helper()
	if _, err := io.WriteString(c.conn, raw); err != nil {
		t.Fatalf("write xmpp: %v", err)
	}
}

func (c *xmppTestConn) openStream() {
	c.t.Helper()
	c.stack = nil
	c.sendRaw(c.t, fmt.Sprintf(`<?xml version='1.0'?><stream:stream to='%s' xmlns='jabber:client' xmlns:stream='http://etherx.jabber.org/streams' version='1.0'>`, c.domain))
}

func (c *xmppTestConn) readNode(timeout time.Duration) *xmlNode {
	_ = c.conn.SetReadDeadline(time.Now().Add(timeout))
	defer c.conn.SetReadDeadline(time.Time{})
	for {
		tok, err := c.dec.RawToken()
		if err != nil {
			return nil
		}
		switch t := tok.(type) {
		case xml.StartElement:
			node := &xmlNode{Name: t.Name, Attrs: append([]xml.Attr(nil), t.Attr...)}
			if len(c.stack) > 0 {
				parent := c.stack[len(c.stack)-1]
				parent.Children = append(parent.Children, node)
			}
			c.stack = append(c.stack, node)
		case xml.CharData:
			if len(c.stack) > 0 {
				c.stack[len(c.stack)-1].Text += string(t)
			}
		case xml.EndElement:
			if len(c.stack) == 0 {
				continue
			}
			node := c.stack[len(c.stack)-1]
			c.stack = c.stack[:len(c.stack)-1]
			if len(c.stack) == 0 {
				return node
			}
			if len(c.stack) == 1 && c.stack[0].Name.Local == "stream" {
				return node
			}
		}
	}
}

func (c *xmppTestConn) waitFor(t *testing.T, local string, timeout time.Duration, match func(*xmlNode) bool) *xmlNode {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		node := c.readNode(time.Until(deadline))
		if node == nil {
			return nil
		}
		if node.Name.Local == local && (match == nil || match(node)) {
			return node
		}
	}
	return nil
}

func (c *xmppTestConn) authenticate(t *testing.T, username, password, resource string) {
	t.Helper()
	if features := c.waitFor(t, "features", 5*time.Second, nil); features == nil {
		t.Fatal("no stream features received")
	}
	nonce := fmt.Sprintf("minicloud%d", time.Now().UnixNano())
	clientFirstBare := fmt.Sprintf("n=%s,r=%s", username, nonce)
	clientFirst := "n,," + clientFirstBare
	authRaw := fmt.Sprintf(`<auth xmlns='urn:ietf:params:xml:ns:xmpp-sasl' mechanism='SCRAM-SHA-1'>%s</auth>`, base64.StdEncoding.EncodeToString([]byte(clientFirst)))
	c.sendRaw(t, authRaw)
	var challenge *xmlNode
	deadline := time.Now().Add(5 * time.Second)
	for challenge == nil {
		node := c.readNode(time.Until(deadline))
		if node == nil {
			t.Fatal("no SCRAM challenge received")
		}
		if node.Name.Local == "failure" {
			t.Fatalf("SASL failure: %+v children=%+v", node, node.Children)
		}
		if node.Name.Local == "challenge" {
			challenge = node
		}
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(challenge.Text))
	if err != nil {
		t.Fatalf("challenge base64: %v", err)
	}
	serverFirst := string(decoded)
	var serverNonce, saltB64 string
	var iterations int
	for _, part := range strings.Split(serverFirst, ",") {
		switch {
		case strings.HasPrefix(part, "r="):
			serverNonce = strings.TrimPrefix(part, "r=")
		case strings.HasPrefix(part, "s="):
			saltB64 = strings.TrimPrefix(part, "s=")
		case strings.HasPrefix(part, "i="):
			_, _ = fmt.Sscanf(strings.TrimPrefix(part, "i="), "%d", &iterations)
		}
	}
	salt, err := base64.StdEncoding.DecodeString(saltB64)
	if err != nil || iterations <= 0 || !strings.HasPrefix(serverNonce, nonce) {
		t.Fatalf("invalid SCRAM challenge salt/iter/nonce: %v %d %q", salt, iterations, saltB64)
	}
	salted := pbkdf2SHA1Test([]byte(password), salt, iterations)
	clientKey := hmacSHA1Test(salted, []byte("Client Key"))
	storedKey := sha1.Sum(clientKey)
	clientFinalWithoutProof := "c=biws,r=" + serverNonce
	authMessage := clientFirstBare + "," + serverFirst + "," + clientFinalWithoutProof
	clientSignature := hmacSHA1Test(storedKey[:], []byte(authMessage))
	proof := make([]byte, len(clientKey))
	for i := range clientKey {
		proof[i] = clientKey[i] ^ clientSignature[i]
	}
	clientFinal := clientFinalWithoutProof + ",p=" + base64.StdEncoding.EncodeToString(proof)
	c.sendRaw(t, fmt.Sprintf(`<response xmlns='urn:ietf:params:xml:ns:xmpp-sasl'>%s</response>`, base64.StdEncoding.EncodeToString([]byte(clientFinal))))
	success := c.waitFor(t, "success", 5*time.Second, nil)
	if success == nil {
		t.Fatal("SASL SCRAM-SHA-256 failed")
	}
	// Restart the XML stream after SASL success on the same TLS session.
	c.openStream()
	if features := c.waitFor(t, "features", 5*time.Second, nil); features == nil {
		t.Fatal("no post-auth stream features received")
	}
	// Send bind IQ.
	c.sendRaw(t, fmt.Sprintf(`<iq type='set' id='bind1'><bind xmlns='urn:ietf:params:xml:ns:xmpp-bind'><resource>%s</resource></bind></iq>`, resource))
	bindResult := c.waitFor(t, "iq", 5*time.Second, func(n *xmlNode) bool { return n.attr("id") == "bind1" && n.attr("type") == "result" })
	if bindResult == nil {
		t.Fatal("XMPP resource bind failed")
	}
	// Session (optional on modern servers, harmless when ignored).
	c.sendRaw(t, `<iq type='set' id='sess1'><session xmlns='urn:ietf:params:xml:ns:xmpp-session'/></iq>`)
	c.sendRaw(t, `<enable xmlns='urn:xmpp:sm:3' resume='true'/>`)
}

func (c *xmppTestConn) sendPresence(t *testing.T, to string) {
	t.Helper()
	if to == "" {
		c.sendRaw(t, `<presence/>`)
		return
	}
	c.sendRaw(t, fmt.Sprintf(`<presence to='%s'/>`, to))
}

func hmacSHA1Test(key, data []byte) []byte {
	mac := hmac.New(sha1.New, key)
	_, _ = mac.Write(data)
	return mac.Sum(nil)
}

func pbkdf2SHA1Test(password, salt []byte, iterations int) []byte {
	mac := hmac.New(sha1.New, password)
	_, _ = mac.Write(salt)
	_, _ = mac.Write([]byte{0, 0, 0, 1})
	u := mac.Sum(nil)
	out := append([]byte(nil), u...)
	for i := 1; i < iterations; i++ {
		mac.Reset()
		_, _ = mac.Write(u)
		u = mac.Sum(nil)
		for j := range out {
			out[j] ^= u[j]
		}
	}
	return out
}
