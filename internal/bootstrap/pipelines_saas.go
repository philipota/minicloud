package bootstrap

import (
	"os"
	"strings"

	"github.com/philipota/minicloud/internal/pipelines"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/sharedservices"
)

// openPipelinesSaaSManager builds the shared Pipelines SaaS platform manager
// when the Git SaaS bridge adapter exposes the runner registration capability
// and the Forgejo SaaS instance URL is configured. It never wires dev/git.
func openPipelinesSaaSManager(sharedRuntime *sharedservices.Runtime, rt cloudruntime.Runtime, secrets pipelines.PlatformSecretStore, stateDir string) (*pipelines.PlatformManager, error) {
	if sharedRuntime == nil {
		return nil, nil
	}
	adapter, ok := sharedRuntime.Adapter(sharedservices.ServiceGit)
	if !ok {
		return nil, nil
	}
	target, ok := adapter.(pipelines.GitSaaSTarget)
	if !ok {
		return nil, nil
	}
	instanceURL := strings.TrimSpace(os.Getenv("MINICLOUD_PIPELINES_GIT_URL"))
	if instanceURL == "" {
		instanceURL = strings.TrimSpace(os.Getenv("MINICLOUD_GIT_SAAS_URL"))
	}
	if instanceURL == "" {
		instanceURL = strings.TrimSpace(os.Getenv("MINICLOUD_GIT_PUBLIC_URL"))
	}
	if instanceURL == "" {
		return nil, nil
	}
	return pipelines.NewPlatformManager(pipelines.PlatformConfig{
		Runtime: rt, Git: target, Secrets: secrets, StateDir: stateDir, InstanceURL: instanceURL,
	})
}
