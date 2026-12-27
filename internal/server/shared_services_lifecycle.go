package server

import "github.com/philipota/minicloud/internal/sharedservices"

// sharedServicesRuntimeFromEnv wires the shared-service adapters from the
// deployment environment. Empty or invalid configuration leaves the runtime
// unset and preserves the controlled fallback used by unit tests.
func sharedServicesRuntimeFromEnv() *sharedservices.Runtime {
	rt, err := sharedservices.RuntimeFromEnv()
	if err != nil || rt == nil || len(rt.ServiceIDs()) == 0 {
		return nil
	}
	return rt
}
