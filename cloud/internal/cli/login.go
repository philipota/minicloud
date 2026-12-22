package cli

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/philipota/arp-homelab/cloud/sdk/go/minicloudauth"
)

func randomToken(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func verifyLoginMe(ctx context.Context, env *Env, server, accessToken string) (map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(server, "/")+"/api/v1/me", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")
	res, err := envHTTP(env).Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("vérification identité impossible (HTTP %d)", res.StatusCode)
	}
	var me map[string]any
	_ = json.Unmarshal(raw, &me)
	return me, nil
}

func profileDisplayName(me map[string]any) string {
	for _, key := range []string{"name", "email", "subject", "uid"} {
		if v, ok := me[key].(string); ok && strings.TrimSpace(v) != "" {
			return v
		}
	}
	return "utilisateur"
}

func runLogin(ctx context.Context, env *Env, globals Globals, args []string) error {
	fs := flag.NewFlagSet("login", flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	server := fs.String("server", strings.TrimSpace(globals.Server), "MiniCloud server URL")
	tenant := fs.String("tenant", strings.TrimSpace(globals.Tenant), "tenant name or UID")
	profileFlag := fs.String("profile", strings.TrimSpace(globals.Profile), "profile name")
	noBrowser := fs.Bool("no-browser", false, "print authorization URL instead of opening a browser")
	servicePrincipal := fs.Bool("service-principal", false, "authenticate with a service principal")
	clientIDFlag := fs.String("client-id", "", "service principal client id")
	clientSecretFlag := fs.String("client-secret", "", "service principal client secret")
	if err := fs.Parse(args); err != nil {
		return err
	}
	serverURL := strings.TrimSpace(*server)
	tenantRef := strings.TrimSpace(*tenant)
	if serverURL == "" || tenantRef == "" {
		return errors.New("--server et --tenant requis")
	}
	serverURL = strings.TrimRight(serverURL, "/")
	profileName := strings.TrimSpace(*profileFlag)
	if profileName == "" {
		profileName = strings.TrimSpace(globals.Profile)
	}
	if profileName == "" {
		profileName = "default"
	}
	configPath := envConfigPath(env)
	cfg, err := LoadConfig(configPath)
	if err != nil {
		return err
	}
	profile := Profile{Server: serverURL, Tenant: tenantRef}
	if globals.Subscription != "" {
		profile.Subscription = globals.Subscription
	}

	if *servicePrincipal {
		clientID := strings.TrimSpace(*clientIDFlag)
		clientSecret := *clientSecretFlag
		if clientSecret == "" && env.Getenv != nil {
			clientSecret = env.Getenv("MINICLOUD_CLIENT_SECRET")
		}
		if clientID == "" || clientSecret == "" {
			return errors.New("--client-id et --client-secret (ou MINICLOUD_CLIENT_SECRET) requis")
		}
		client, err := sdkClient(env, serverURL, tenantRef, clientID, clientSecret, "", nil)
		if err != nil {
			return err
		}
		tokens, err := client.ClientCredentials(ctx, []string{"api://minicloud/all"})
		if err != nil {
			return err
		}
		expiresIn := tokens.ExpiresIn
		if expiresIn <= 0 {
			expiresIn = 3600
		}
		me, err := verifyLoginMe(ctx, env, serverURL, tokens.AccessToken)
		if err != nil {
			return err
		}
		profile.ClientID = clientID
		profile.ClientSecret = clientSecret
		profile.AccessToken = tokens.AccessToken
		profile.RefreshToken = tokens.RefreshToken
		profile.ExpiresAt = envNow(env).Add(time.Duration(expiresIn) * time.Second)
		profile.AuthMethod = "service_principal"
		cfg.Profiles[profileName] = profile
		cfg.CurrentProfile = profileName
		if err := SaveConfig(configPath, cfg); err != nil {
			return err
		}
		fmt.Fprintf(env.Stdout, "Connecté au profil %s (%s, tenant %s)\n", profileName, profileDisplayName(me), tenantRef)
		return nil
	}

	listenAddr := env.ListenAddr
	if listenAddr == "" {
		listenAddr = "127.0.0.1:53682"
	}
	redirectURI := env.RedirectURI
	if redirectURI == "" {
		redirectURI = "http://" + listenAddr + "/callback"
	}
	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		return fmt.Errorf("callback local indisponible sur %s: %w", listenAddr, err)
	}
	type callbackResult struct {
		code string
		err  error
	}
	resultCh := make(chan callbackResult, 1)
	state, err := randomToken(32)
	if err != nil {
		_ = ln.Close()
		return err
	}
	nonce, err := randomToken(32)
	if err != nil {
		_ = ln.Close()
		return err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if q.Get("error") != "" {
			_, _ = fmt.Fprintf(w, "<!doctype html><html lang=\"fr\"><meta charset=\"utf-8\"><title>MiniCloud</title><body><p>Connexion refusée.</p></body></html>")
			select {
			case resultCh <- callbackResult{err: errors.New("autorisation refusée: " + q.Get("error"))}:
			default:
			}
			return
		}
		if q.Get("state") != state {
			http.Error(w, "state invalide", http.StatusBadRequest)
			select {
			case resultCh <- callbackResult{err: errors.New("state OAuth invalide")}:
			default:
			}
			return
		}
		_, _ = fmt.Fprintf(w, "<!doctype html><html lang=\"fr\"><meta charset=\"utf-8\"><title>MiniCloud</title><body><p>Connexion terminée.</p><p>%s</p></body></html>", html.EscapeString("Vous pouvez fermer cet onglet."))
		select {
		case resultCh <- callbackResult{code: q.Get("code")}:
		default:
		}
	})
	httpServer := &http.Server{Handler: mux}
	go func() { _ = httpServer.Serve(ln) }()
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdownCtx)
	}()

	verifier, _, err := minicloudauth.PKCE()
	if err != nil {
		return err
	}
	client, err := sdkClient(env, serverURL, tenantRef, "minicloud-cli", "", redirectURI,
		[]string{"openid", "profile", "email", "groups", "offline_access", "api://minicloud/all"})
	if err != nil {
		return err
	}
	authURL := client.AuthCodeURL(state, nonce, verifier)
	if *noBrowser || env.OpenBrowser == nil {
		fmt.Fprintf(env.Stdout, "Ouvrez cette URL pour vous connecter :\n%s\n", authURL)
	} else if err := env.OpenBrowser(authURL); err != nil {
		fmt.Fprintf(env.Stdout, "Ouvrez cette URL pour vous connecter :\n%s\n", authURL)
	}
	var result callbackResult
	waitCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	select {
	case result = <-resultCh:
	case <-waitCtx.Done():
		return errors.New("délai de connexion dépassé")
	}
	if result.err != nil {
		return result.err
	}
	if strings.TrimSpace(result.code) == "" {
		return errors.New("code d'autorisation absent")
	}
	tokens, err := client.Exchange(ctx, result.code, verifier)
	if err != nil {
		return err
	}
	expiresIn := tokens.ExpiresIn
	if expiresIn <= 0 {
		expiresIn = 3600
	}
	me, err := verifyLoginMe(ctx, env, serverURL, tokens.AccessToken)
	if err != nil {
		return err
	}
	profile.ClientID = "minicloud-cli"
	profile.AccessToken = tokens.AccessToken
	profile.RefreshToken = tokens.RefreshToken
	profile.ExpiresAt = envNow(env).Add(time.Duration(expiresIn) * time.Second)
	profile.AuthMethod = "pkce"
	cfg.Profiles[profileName] = profile
	cfg.CurrentProfile = profileName
	if err := SaveConfig(configPath, cfg); err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, "Connecté au profil %s (%s, tenant %s)\n", profileName, profileDisplayName(me), tenantRef)
	return nil
}

func runLogout(env *Env, globals Globals, args []string) error {
	fs := flag.NewFlagSet("logout", flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	profileFlag := fs.String("profile", strings.TrimSpace(globals.Profile), "profile name")
	if err := fs.Parse(args); err != nil {
		return err
	}
	configPath := envConfigPath(env)
	cfg, err := LoadConfig(configPath)
	if err != nil {
		return err
	}
	name := strings.TrimSpace(*profileFlag)
	if name == "" {
		name = strings.TrimSpace(cfg.CurrentProfile)
	}
	if name == "" {
		return nil
	}
	delete(cfg.Profiles, name)
	if cfg.CurrentProfile == name {
		cfg.CurrentProfile = ""
		for candidate := range cfg.Profiles {
			cfg.CurrentProfile = candidate
			break
		}
	}
	if err := SaveConfig(configPath, cfg); err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, "Déconnecté du profil %s\n", name)
	return nil
}
