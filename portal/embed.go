package portal

import "embed"

// Build contains the built Mini Cloud SvelteKit SPA assets.
//
//go:embed all:build
var Build embed.FS
