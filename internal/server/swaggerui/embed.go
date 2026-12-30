package swaggerui

import "embed"

// Assets contains the self-hosted Swagger UI distribution used by /api/docs.
//
//go:embed swagger-ui.css swagger-ui-bundle.js LICENSE
var Assets embed.FS
