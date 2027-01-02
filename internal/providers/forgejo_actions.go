package providers

import (
	"os"
	"strings"
)

func forgejoActionsDefaultURL() string {
	if raw := strings.TrimSpace(os.Getenv("MINICLOUD_ACTIONS_DEFAULT_URL")); raw != "" {
		return raw
	}
	return "https://data.forgejo.org"
}
