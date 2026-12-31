package cli

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

type Env struct {
	Stdin       io.Reader
	Stdout      io.Writer
	Stderr      io.Writer
	HTTPClient  *http.Client
	OpenBrowser func(string) error
	Getenv      func(string) string
	Now         func() time.Time
	ListenAddr  string
	RedirectURI string
	ConfigPath  string
	RunCommand  func(ctx context.Context, name string, args ...string) ([]byte, error)
}

type Globals struct {
	Profile      string
	Tenant       string
	Subscription string
	Output       string
	Server       string
}

var cliUsage = `usage:
  minicloudctl login [options]
  minicloudctl logout [--profile NAME]
  minicloudctl version
  minicloudctl system <install|update|rollback|status|provider|bootstrap|backup|backup-repo|restore|edge-restore> [options]
  minicloudctl security migrate-crypto --state-dir DIR (--dry-run|--apply) [--resume] [--batch-size N] [--json]
  minicloudctl release build --version VERSION --output DIR [--os linux] [--arch amd64]
  minicloudctl vault list|show|create|update|reveal|rotate|delete|history
  minicloudctl transit keys create|list|get|rotate|delete | encrypt|decrypt|rewrap [options]
  minicloudctl storage init|import|sync|list|stat|export|remove|check|gc|rotate-passphrase [options]
  minicloudctl config encrypt|decrypt|rotate --file FILE ... [options]
  minicloudctl pq keygen|seal|open|inspect|sign|verify [options]
  minicloudctl resource|resource-group|project|subscription|identity|platform|catalog|pki|db|messaging|dns|settings|audit|operations ...

Run "minicloudctl system --help" for local infrastructure commands.`

func DefaultEnv() Env {
	cfgPath := ConfigPath(os.Getenv)
	return Env{
		Stdin:       os.Stdin,
		Stdout:      os.Stdout,
		Stderr:      os.Stderr,
		HTTPClient:  &http.Client{Timeout: 30 * time.Second},
		OpenBrowser: openBrowserDefault,
		Getenv:      os.Getenv,
		Now:         time.Now,
		ConfigPath:  cfgPath,
		RunCommand: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			return exec.CommandContext(ctx, name, args...).CombinedOutput()
		},
	}
}

func openBrowserDefault(target string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", target)
	default:
		cmd = exec.Command("xdg-open", target)
	}
	if err := cmd.Start(); err != nil {
		// Best effort: the caller prints the URL when the browser cannot be opened.
		return err
	}
	return nil
}

func ExtractGlobals(args []string) (Globals, []string, error) {
	g := Globals{}
	rest := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		name, value, hasValue := arg, "", false
		if idx := strings.Index(arg, "="); idx > 0 && strings.HasPrefix(arg, "-") {
			name, value, hasValue = arg[:idx], arg[idx+1:], true
		}
		switch name {
		case "--profile", "--tenant", "--subscription", "--output", "-o", "--server":
			if !hasValue {
				if i+1 >= len(args) {
					return Globals{}, nil, fmt.Errorf("valeur manquante pour %s", name)
				}
				i++
				value = args[i]
			}
			switch name {
			case "--profile":
				g.Profile = value
			case "--tenant":
				g.Tenant = value
			case "--subscription":
				g.Subscription = value
			case "--output", "-o":
				g.Output = value
			case "--server":
				g.Server = value
			}
		default:
			rest = append(rest, arg)
		}
	}
	return g, rest, nil
}

func Run(args []string, env Env) int {
	if env.Stdout == nil {
		env.Stdout = io.Discard
	}
	if env.Stderr == nil {
		env.Stderr = io.Discard
	}
	if env.Getenv == nil {
		env.Getenv = func(string) string { return "" }
	}
	// Local infrastructure/storage/config commands own their flags (including
	// --output), so dispatch them before global API flag extraction.
	if len(args) > 0 {
		switch args[0] {
		case "system":
			return RunSystem(args[1:], env)
		case "security":
			return runSecurity(context.Background(), &env, Globals{}, args[1:])
		case "storage":
			return runStorage(context.Background(), &env, Globals{}, args[1:])
		case "config":
			return runConfigCrypto(&env, Globals{}, args[1:])
		case "pq":
			return runPQ(&env, Globals{}, args[1:])
		}
	}
	globals, rest, err := ExtractGlobals(args)
	if err != nil {
		fmt.Fprintln(env.Stderr, err)
		return 2
	}
	if len(rest) == 0 {
		fmt.Fprintln(env.Stderr, cliUsage)
		return 2
	}
	switch rest[0] {
	case "version", "--version":
		fmt.Fprintln(env.Stdout, versionString())
		return 0
	case "help", "--help", "-h":
		fmt.Fprintln(env.Stdout, cliUsage)
		return 0
	case "system":
		return RunSystem(rest[1:], env)
	case "release":
		return runReleaseCommand(context.Background(), &env, globals, rest[1:])
	case "login":
		if err := runLogin(context.Background(), &env, globals, rest[1:]); err != nil {
			fmt.Fprintln(env.Stderr, err)
			return 1
		}
		return 0
	case "logout":
		if err := runLogout(&env, globals, rest[1:]); err != nil {
			fmt.Fprintln(env.Stderr, err)
			return 1
		}
		return 0
	case "subscription", "project", "resource-group", "resource", "terraform", "notify", "platform", "catalog", "pki", "db", "messaging", "dns", "settings", "audit", "operations", "role":
		return runCore(context.Background(), &env, globals, rest)
	case "identity":
		return runIdentity(context.Background(), &env, globals, rest)
	case "vault":
		return runVault(context.Background(), &env, globals, rest)
	case "transit":
		return runTransit(context.Background(), &env, globals, rest[1:])
	default:
		fmt.Fprintln(env.Stderr, cliUsage)
		return 2
	}
}
