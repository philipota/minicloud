package web

import "embed"

// FS contains the built SvelteKit SPA assets, plus legacy templates/static
// while the server migration is in progress.
//
//go:embed all:build templates/*.html static/*
var FS embed.FS
