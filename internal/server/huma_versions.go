package server

type apiVersionSpec struct {
	Version     string `json:"version"`
	OpenAPIPath string `json:"openapiPath"`
}

var supportedAPIVersions = []apiVersionSpec{
	{Version: "v1", OpenAPIPath: "/api/v1/openapi"},
}
