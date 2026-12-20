package web

import "embed"

// FS contains the server-rendered HTML templates and the vendored static assets.
//
//go:embed templates/*.html static/*
var FS embed.FS
