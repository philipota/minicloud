package releases

import (
	"fmt"
	"regexp"
	"strings"
)

const TasksRepository = "minicloud/pipelines-tasks"

// StandardWorkflowTasks maps the reusable workflow file names published by
// MiniCloud Pipelines Tasks to the standardized task identifiers.
var StandardWorkflowTasks = map[string]string{
	"build-python.yml": "PythonBuild@1",
	"build-go.yml":     "GoBuild@1",
	"build-java.yml":   "JavaBuild@1",
	"build-kotlin.yml": "KotlinBuild@1",
	"build-rust.yml":   "RustBuild@1",
	"build-dotnet.yml": "DotNetBuild@1",
	"build-node.yml":   "NodeBuild@1",
	"build-bun.yml":    "BunBuild@1",
	"build-nextjs.yml": "NextBuild@1",
	"build-static.yml": "StaticBuild@1",
	"build-oci.yml":    "ContainerBuild@1",
}

// StandardTasks lists every build/release task authorized to receive a
// short-lived registry push token or a signed release attestation.
var StandardTasks = map[string]bool{
	"PythonBuild@1":    true,
	"GoBuild@1":        true,
	"JavaBuild@1":      true,
	"KotlinBuild@1":    true,
	"RustBuild@1":      true,
	"DotNetBuild@1":    true,
	"NodeBuild@1":      true,
	"BunBuild@1":       true,
	"NextBuild@1":      true,
	"StaticBuild@1":    true,
	"ContainerBuild@1": true,
	"ReleaseAttest@1":  true,
}

func TaskForWorkflow(filename string) (string, bool) {
	filename = strings.TrimSpace(filename)
	task, ok := StandardWorkflowTasks[filename]
	return task, ok
}

func IsStandardTask(task string) bool {
	return StandardTasks[strings.TrimSpace(task)]
}

var (
	taskRefRE = regexp.MustCompile(`^minicloud/pipelines-tasks/\.forgejo/workflows/([A-Za-z0-9._-]+\.ya?ml)@(v[0-9][A-Za-z0-9._-]*)$`)
	commitRE  = regexp.MustCompile(`^[0-9a-f]{7,64}$`)
)

// ValidateTaskRef validates an approved MiniCloud Pipelines Tasks workflow
// reference such as minicloud/pipelines-tasks/.forgejo/workflows/build-go.yml@v1.
func ValidateTaskRef(ref string) error {
	ref = strings.TrimSpace(ref)
	m := taskRefRE.FindStringSubmatch(ref)
	if m == nil {
		return fmt.Errorf("référence de tâche standard invalide: %q", ref)
	}
	if _, ok := TaskForWorkflow(m[1]); !ok {
		return fmt.Errorf("workflow Pipelines non standard: %q", m[1])
	}
	return nil
}

func ValidateCommit(commit string) error {
	if !commitRE.MatchString(strings.TrimSpace(commit)) {
		return fmt.Errorf("commit invalide: %q", commit)
	}
	return nil
}
