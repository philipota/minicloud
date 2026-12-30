package server

type apiVersionSpec struct {
	Version     string
	OpenAPIPath string
}

var supportedAPIVersions = []apiVersionSpec{
	{Version: "v1", OpenAPIPath: "/api/v1/openapi"},
}
