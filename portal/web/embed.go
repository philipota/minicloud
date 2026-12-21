package web

import "embed"

// FS contains the built SvelteKit SPA assets and the minimal Go error page.
//
//go:embed all:build error.html
var FS embed.FS
