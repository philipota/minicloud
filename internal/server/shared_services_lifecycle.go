package server

import "github.com/philipota/minicloud/internal/sharedservices"

// sharedServicesRuntimeFromEnv wires the shared-service adapters from the
// deployment environment for unit tests and direct server construction.
func sharedServicesRuntimeFromEnv() (*sharedservices.Runtime, error) {
	rt, err := sharedservices.RuntimeFromEnv()
	if err != nil {
		return nil, err
	}
	if rt == nil || len(rt.ServiceIDs()) == 0 {
		return nil, nil
	}
	return rt, nil
}
