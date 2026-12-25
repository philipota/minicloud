package portal

import "embed"

// Build contains the built MiniCloud SvelteKit SPA assets.
//
//go:embed all:build
var Build embed.FS
