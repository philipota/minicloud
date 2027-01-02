package pipelines

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/releases"
	"gopkg.in/yaml.v3"
)

const defaultApprovedRef = "v1"

var (
	shaRE       = regexp.MustCompile(`^[0-9a-f]{40}$`)
	tagRE       = regexp.MustCompile(`^v[0-9][A-Za-z0-9._-]*$`)
	versionRE   = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+([+-][A-Za-z0-9._-]+)?$`)
	branchRefRE = regexp.MustCompile(`^refs/heads/[A-Za-z0-9._/-]+$`)
	cleanRefRE  = regexp.MustCompile(`^[A-Za-z0-9._/@+-]+$`)
	versionVal  = regexp.MustCompile(`^[0-9]+(\.[0-9]+){0,2}([-+][A-Za-z0-9._-]+)?$`)
	moduleRE    = regexp.MustCompile(`^[A-Za-z0-9_.-]+(:[A-Za-z0-9_.-]+)?$`)
	inputTagRE  = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)
)

// OIDCClaims are the Forgejo Actions OIDC claims consumed by MiniCloud
// Pipelines. Signature/issuer/audience verification is performed upstream by
// the server verifier; the policy enforces expiry and repository/workflow
// bindings.
type OIDCClaims struct {
	Issuer        string    `json:"iss"`
	Subject       string    `json:"sub"`
	Repository    string    `json:"repository"`
	Ref           string    `json:"ref"`
	SHA           string    `json:"sha"`
	WorkflowRef   string    `json:"workflow_ref"`
	RefProtected  bool      `json:"ref_protected"`
	ExpiresAt     time.Time `json:"exp"`
	IssuedAt      time.Time `json:"iat"`
	RunnerName    string    `json:"runner_name,omitempty"`
	WorkflowActor string    `json:"actor,omitempty"`
}

// WorkflowRef is a parsed `owner/repo/path@ref` workflow reference.
type WorkflowRef struct {
	Repository string
	Path       string
	Ref        string
}

func ParseWorkflowRef(raw string) (WorkflowRef, error) {
	raw = strings.TrimSpace(raw)
	idx := strings.LastIndex(raw, "@")
	if idx <= 0 || idx == len(raw)-1 {
		return WorkflowRef{}, fmt.Errorf("workflow_ref invalide: %q", raw)
	}
	left, ref := raw[:idx], raw[idx+1:]
	if !cleanRefRE.MatchString(ref) || strings.Contains(ref, "..") {
		return WorkflowRef{}, fmt.Errorf("ref de workflow invalide: %q", ref)
	}
	parts := strings.Split(left, "/")
	if len(parts) < 4 || parts[0] == "" || parts[1] == "" {
		return WorkflowRef{}, fmt.Errorf("workflow_ref invalide: %q", raw)
	}
	path := strings.Join(parts[2:], "/")
	if path == "" || strings.Contains(path, "..") || strings.ContainsAny(left, "\\\r\n\x00") {
		return WorkflowRef{}, fmt.Errorf("chemin de workflow invalide: %q", path)
	}
	return WorkflowRef{Repository: parts[0] + "/" + parts[1], Path: path, Ref: ref}, nil
}

func normalizeApprovedRefs(refs []string) ([]string, error) {
	out := make([]string, 0, len(refs))
	seen := map[string]bool{}
	for _, raw := range refs {
		ref := strings.TrimSpace(raw)
		if ref == "" {
			continue
		}
		if !cleanRefRE.MatchString(ref) || strings.Contains(ref, "..") {
			return nil, fmt.Errorf("ref Pipelines approuvé invalide: %q", raw)
		}
		if !seen[ref] {
			seen[ref] = true
			out = append(out, ref)
		}
	}
	if len(out) == 0 {
		out = append(out, defaultApprovedRef)
	}
	return out, nil
}

func refApproved(ref string, approved []string) bool {
	for _, candidate := range approved {
		if ref == candidate {
			return true
		}
	}
	return false
}

func approvedTaskRef(workflowFile, ref string) string {
	return releases.TasksRepository + "/.forgejo/workflows/" + workflowFile + "@" + ref
}

// PolicyRequest carries the expected tenant/project/repository/image context
// for a build authorization or release attestation.
type PolicyRequest struct {
	Tenant       string
	Project      string
	Repository   string
	Image        string
	ApprovedRefs []string
	Reader       RepoReader
	Now          time.Time
}

// ReleaseRequest adds the release metadata to sign.
type ReleaseRequest struct {
	PolicyRequest
	Version string
	Tag     string
	Digest  string
}

// BuildAuthorization is the sanitized result of a valid CI policy evaluation.
type BuildAuthorization struct {
	Tenant       string `json:"tenant"`
	Project      string `json:"project"`
	Image        string `json:"image"`
	Repository   string `json:"repository"`
	Ref          string `json:"ref"`
	SHA          string `json:"sha"`
	WorkflowRef  string `json:"workflowRef"`
	Task         string `json:"task"`
	TaskRef      string `json:"taskRef"`
	ApprovedRef  string `json:"approvedRef"`
	Builder      string `json:"builder"`
	RefProtected bool   `json:"refProtected"`
}

type inputKind string

const (
	inputImage   inputKind = "image"
	inputVersion inputKind = "version"
	inputPort    inputKind = "port"
	inputBool    inputKind = "bool"
	inputPath    inputKind = "path"
	inputURL     inputKind = "url"
	inputModule  inputKind = "module"
	inputTag     inputKind = "tag"
	inputEnum    inputKind = "enum"
)

type inputSpec struct {
	kind   inputKind
	values []string
}

func commonInputs() map[string]inputSpec {
	return map[string]inputSpec{
		"image":         {kind: inputImage},
		"port":          {kind: inputPort},
		"minicloud_url": {kind: inputURL},
	}
}

func workflowInputs(workflow string) (map[string]inputSpec, bool) {
	inputs := commonInputs()
	switch workflow {
	case "build-python.yml":
		inputs["python_version"] = inputSpec{kind: inputVersion}
		inputs["app_module"] = inputSpec{kind: inputModule}
	case "build-go.yml":
		inputs["go_version"] = inputSpec{kind: inputVersion}
	case "build-java.yml":
		inputs["java_version"] = inputSpec{kind: inputVersion}
		inputs["framework"] = inputSpec{kind: inputEnum, values: []string{"spring-boot", "quarkus"}}
		inputs["native"] = inputSpec{kind: inputBool}
	case "build-kotlin.yml":
		inputs["kotlin_version"] = inputSpec{kind: inputVersion}
		inputs["framework"] = inputSpec{kind: inputEnum, values: []string{"ktor", "spring-boot", "quarkus"}}
		inputs["native"] = inputSpec{kind: inputBool}
	case "build-rust.yml":
		inputs["rust_version"] = inputSpec{kind: inputVersion}
	case "build-dotnet.yml":
		inputs["dotnet_version"] = inputSpec{kind: inputVersion}
	case "build-node.yml":
		inputs["node_version"] = inputSpec{kind: inputVersion}
	case "build-bun.yml":
		inputs["bun_version"] = inputSpec{kind: inputVersion}
	case "build-nextjs.yml":
		inputs["node_version"] = inputSpec{kind: inputVersion}
	case "build-static.yml":
		inputs["node_version"] = inputSpec{kind: inputVersion}
		inputs["spa"] = inputSpec{kind: inputBool}
	case "build-oci.yml":
		inputs["context"] = inputSpec{kind: inputPath}
		inputs["containerfile"] = inputSpec{kind: inputPath}
		inputs["tag"] = inputSpec{kind: inputTag}
		inputs["version"] = inputSpec{kind: inputTag}
	default:
		return nil, false
	}
	return inputs, true
}

func inputScalar(v any) (string, bool) {
	switch typed := v.(type) {
	case string:
		return strings.TrimSpace(typed), true
	case int:
		return strconv.Itoa(typed), true
	case int64:
		return strconv.FormatInt(typed, 10), true
	case bool:
		return strconv.FormatBool(typed), true
	case float64:
		if typed == float64(int64(typed)) {
			return strconv.FormatInt(int64(typed), 10), true
		}
	}
	return "", false
}

func validateWorkflowInput(kind inputKind, allowed []string, value any, tenant, project string) (string, error) {
	if kind == inputBool {
		if v, ok := value.(bool); ok {
			return strconv.FormatBool(v), nil
		}
	}
	raw, ok := inputScalar(value)
	if !ok {
		return "", errors.New("type d'entrée invalide")
	}
	if strings.ContainsAny(raw, "\r\n\x00") || len(raw) > 512 {
		return "", errors.New("entrée invalide")
	}
	switch kind {
	case inputBool:
		if raw != "true" && raw != "false" {
			return "", errors.New("booléen attendu")
		}
	case inputImage:
		if err := validateImageNamespace(raw, tenant, project); err != nil {
			return "", err
		}
	case inputVersion:
		if !versionVal.MatchString(raw) {
			return "", errors.New("version invalide")
		}
	case inputPort:
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 || n > 65535 {
			return "", errors.New("port invalide")
		}
	case inputPath:
		if raw == "" || strings.HasPrefix(raw, "/") || strings.Contains(raw, "..") || strings.ContainsAny(raw, " \t\\") {
			return "", errors.New("chemin relatif invalide")
		}
	case inputURL:
		parsed, err := url.Parse(raw)
		if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
			return "", errors.New("URL invalide")
		}
	case inputModule:
		if raw == "" || len(raw) > 256 || !moduleRE.MatchString(raw) {
			return "", errors.New("module invalide")
		}
	case inputTag:
		if raw == "" || len(raw) > 128 || !inputTagRE.MatchString(raw) || strings.Contains(raw, "..") {
			return "", errors.New("tag invalide")
		}
	case inputEnum:
		found := false
		for _, candidate := range allowed {
			if raw == candidate {
				found = true
				break
			}
		}
		if !found {
			return "", fmt.Errorf("valeur non autorisée (attendu: %s)", strings.Join(allowed, ", "))
		}
	default:
		return "", errors.New("entrée non supportée")
	}
	return raw, nil
}

func validateImageNamespace(image, tenant, project string) error {
	if strings.TrimSpace(tenant) == "" || strings.TrimSpace(project) == "" {
		return errors.New("tenant et projet requis pour le namespace image")
	}
	return releases.ValidateImageNamespace(image, strings.TrimSpace(tenant), strings.TrimSpace(project))
}

// WorkflowCall describes one approved reusable workflow invocation found in a
// caller workflow file.
type WorkflowCall struct {
	Job         string            `json:"job"`
	WorkflowRef string            `json:"workflowRef"`
	Task        string            `json:"task"`
	ApprovedRef string            `json:"approvedRef"`
	Image       string            `json:"image"`
	Inputs      map[string]string `json:"inputs"`
}

// ValidateCallerWorkflow enforces the thin bounded caller contract: only
// approved MiniCloud Pipelines Tasks workflows at approved refs may be used,
// inputs are bounded by schema, and no arbitrary run/steps job is allowed.
func ValidateCallerWorkflow(raw []byte, approvedRefs []string, tenant, project string) ([]WorkflowCall, error) {
	approved, err := normalizeApprovedRefs(approvedRefs)
	if err != nil {
		return nil, err
	}
	var root yaml.Node
	if err := yaml.Unmarshal(raw, &root); err != nil {
		return nil, errors.New("workflow YAML invalide")
	}
	if root.Kind != yaml.DocumentNode || len(root.Content) == 0 {
		return nil, errors.New("workflow YAML vide")
	}
	doc := root.Content[0]
	if doc.Kind != yaml.MappingNode {
		return nil, errors.New("workflow YAML invalide")
	}
	top := map[string]*yaml.Node{}
	for i := 0; i+1 < len(doc.Content); i += 2 {
		key := doc.Content[i].Value
		if key == "" {
			return nil, errors.New("clé de workflow vide")
		}
		if _, dup := top[key]; dup {
			return nil, fmt.Errorf("clé de workflow dupliquée: %s", key)
		}
		top[key] = doc.Content[i+1]
	}
	for key := range top {
		switch key {
		case "name", "on", "permissions", "jobs", "env", "enable-openid-connect":
		default:
			return nil, fmt.Errorf("clé de workflow non autorisée: %s", key)
		}
	}
	if oidc := top["enable-openid-connect"]; oidc != nil {
		if oidc.Kind != yaml.ScalarNode || strings.TrimSpace(oidc.Value) != "true" {
			return nil, errors.New("enable-openid-connect doit être true")
		}
	}
	if envNode := top["env"]; envNode != nil {
		if envNode.Kind != yaml.MappingNode {
			return nil, errors.New("env de workflow invalide")
		}
		for i := 0; i+1 < len(envNode.Content); i += 2 {
			key := strings.TrimSpace(envNode.Content[i].Value)
			if key != "MINICLOUD_URL" {
				return nil, fmt.Errorf("variable d'environnement de workflow non autorisée: %s", key)
			}
			value := strings.TrimSpace(envNode.Content[i+1].Value)
			parsed, err := url.Parse(value)
			if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
				return nil, errors.New("MINICLOUD_URL invalide")
			}
		}
	}
	jobs := top["jobs"]
	if jobs == nil || jobs.Kind != yaml.MappingNode || len(jobs.Content) == 0 {
		return nil, errors.New("workflow sans job approuvé")
	}
	calls := make([]WorkflowCall, 0, len(jobs.Content)/2)
	for i := 0; i+1 < len(jobs.Content); i += 2 {
		jobName := jobs.Content[i].Value
		job := jobs.Content[i+1]
		if job.Kind != yaml.MappingNode {
			return nil, fmt.Errorf("job %s invalide", jobName)
		}
		fields := map[string]*yaml.Node{}
		for j := 0; j+1 < len(job.Content); j += 2 {
			fields[job.Content[j].Value] = job.Content[j+1]
		}
		for key := range fields {
			switch key {
			case "name", "uses", "with", "permissions", "enable-openid-connect":
			default:
				return nil, fmt.Errorf("job %s: clé non autorisée: %s", jobName, key)
			}
		}
		if oidc := fields["enable-openid-connect"]; oidc != nil {
			if oidc.Kind != yaml.ScalarNode || strings.TrimSpace(oidc.Value) != "true" {
				return nil, fmt.Errorf("job %s: enable-openid-connect doit être true", jobName)
			}
		}
		usesNode := fields["uses"]
		if usesNode == nil || usesNode.Kind != yaml.ScalarNode {
			return nil, fmt.Errorf("job %s: uses requis", jobName)
		}
		uses := strings.TrimSpace(usesNode.Value)
		wf, err := ParseWorkflowRef(uses)
		if err != nil {
			return nil, fmt.Errorf("job %s: %w", jobName, err)
		}
		if wf.Repository != releases.TasksRepository || !strings.HasPrefix(wf.Path, ".forgejo/workflows/") {
			return nil, fmt.Errorf("job %s: workflow non approuvé: %s", jobName, uses)
		}
		filename := strings.TrimPrefix(wf.Path, ".forgejo/workflows/")
		task, ok := releases.TaskForWorkflow(filename)
		if !ok {
			return nil, fmt.Errorf("job %s: workflow Pipelines non standard: %s", jobName, filename)
		}
		if !refApproved(wf.Ref, approved) {
			return nil, fmt.Errorf("job %s: ref Pipelines non approuvé: %s", jobName, wf.Ref)
		}
		allowed, ok := workflowInputs(filename)
		if !ok {
			return nil, fmt.Errorf("job %s: workflow Pipelines non standard: %s", jobName, filename)
		}
		with := map[string]any{}
		if withNode := fields["with"]; withNode != nil {
			if withNode.Kind != yaml.MappingNode {
				return nil, fmt.Errorf("job %s: with invalide", jobName)
			}
			for k := 0; k+1 < len(withNode.Content); k += 2 {
				key := withNode.Content[k].Value
				var decoded any
				if err := withNode.Content[k+1].Decode(&decoded); err != nil {
					return nil, fmt.Errorf("job %s: entrée %s invalide", jobName, key)
				}
				with[key] = decoded
			}
		}
		validated := map[string]string{}
		for key, value := range with {
			spec, exists := allowed[key]
			if !exists {
				return nil, fmt.Errorf("job %s: entrée non autorisée: %s", jobName, key)
			}
			raw, err := validateWorkflowInput(spec.kind, spec.values, value, tenant, project)
			if err != nil {
				return nil, fmt.Errorf("job %s: entrée %s: %w", jobName, key, err)
			}
			validated[key] = raw
		}
		image := validated["image"]
		if image == "" {
			return nil, fmt.Errorf("job %s: entrée image requise", jobName)
		}
		calls = append(calls, WorkflowCall{
			Job: jobName, WorkflowRef: uses, Task: task, ApprovedRef: wf.Ref, Image: image, Inputs: validated,
		})
	}
	return calls, nil
}

func validateClaims(claims OIDCClaims, req PolicyRequest, requireTag bool) (WorkflowRef, string, error) {
	now := req.Now
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	if claims.ExpiresAt.IsZero() || !now.Before(claims.ExpiresAt) {
		return WorkflowRef{}, "", errors.New("jeton OIDC expiré ou sans expiration")
	}
	if !claims.IssuedAt.IsZero() && claims.IssuedAt.After(now.Add(5*time.Minute)) {
		return WorkflowRef{}, "", errors.New("jeton OIDC émis dans le futur")
	}
	repository := strings.TrimSpace(claims.Repository)
	if _, _, err := splitRepository(repository); err != nil {
		return WorkflowRef{}, "", errors.New("claim repository invalide")
	}
	if expected := strings.Trim(strings.TrimSpace(req.Repository), "/"); expected != "" && repository != expected {
		return WorkflowRef{}, "", errors.New("claim repository inattendu")
	}
	sha := strings.TrimSpace(claims.SHA)
	if !shaRE.MatchString(sha) {
		return WorkflowRef{}, "", errors.New("claim sha invalide")
	}
	if !claims.RefProtected {
		return WorkflowRef{}, "", errors.New("référence non protégée")
	}
	ref := strings.TrimSpace(claims.Ref)
	if strings.HasPrefix(ref, "refs/tags/") {
		if !tagRE.MatchString(strings.TrimPrefix(ref, "refs/tags/")) {
			return WorkflowRef{}, "", errors.New("tag de release invalide")
		}
	} else if strings.HasPrefix(ref, "refs/heads/") && branchRefRE.MatchString(ref) && !strings.Contains(ref, "..") {
		if requireTag {
			return WorkflowRef{}, "", errors.New("release: tag v* requis")
		}
	} else {
		return WorkflowRef{}, "", errors.New("claim ref invalide")
	}
	if requireTag && !strings.HasPrefix(ref, "refs/tags/") {
		return WorkflowRef{}, "", errors.New("release: tag v* requis")
	}
	wf, err := ParseWorkflowRef(claims.WorkflowRef)
	if err != nil {
		return WorkflowRef{}, "", err
	}
	approved, err := normalizeApprovedRefs(req.ApprovedRefs)
	if err != nil {
		return WorkflowRef{}, "", err
	}
	if wf.Repository == releases.TasksRepository && !refApproved(wf.Ref, approved) {
		return WorkflowRef{}, "", fmt.Errorf("ref de workflow non approuvé: %s", wf.Ref)
	}
	return wf, ref, nil
}

func authorizeBuild(ctx context.Context, claims OIDCClaims, req PolicyRequest, requireTag bool) (BuildAuthorization, error) {
	wf, ref, err := validateClaims(claims, req, requireTag)
	if err != nil {
		return BuildAuthorization{}, err
	}
	tenant := strings.TrimSpace(req.Tenant)
	project := strings.TrimSpace(req.Project)
	if tenant == "" || project == "" {
		return BuildAuthorization{}, errors.New("tenant et projet requis")
	}
	image := strings.TrimSpace(req.Image)
	if image == "" {
		return BuildAuthorization{}, errors.New("image requise")
	}
	if err := validateImageNamespace(image, tenant, project); err != nil {
		return BuildAuthorization{}, err
	}
	approved, _ := normalizeApprovedRefs(req.ApprovedRefs)
	var task, taskRef string
	if wf.Repository == releases.TasksRepository {
		filename := strings.TrimPrefix(wf.Path, ".forgejo/workflows/")
		if wf.Path != ".forgejo/workflows/"+filename {
			return BuildAuthorization{}, fmt.Errorf("workflow_ref non approuvé: %s", claims.WorkflowRef)
		}
		t, ok := releases.TaskForWorkflow(filename)
		if !ok {
			return BuildAuthorization{}, fmt.Errorf("workflow Pipelines non standard: %s", filename)
		}
		task = t
		taskRef = approvedTaskRef(filename, wf.Ref)
	} else {
		if wf.Repository != strings.TrimSpace(claims.Repository) || !strings.HasPrefix(wf.Path, ".forgejo/workflows/") {
			return BuildAuthorization{}, fmt.Errorf("workflow_ref non approuvé: %s", claims.WorkflowRef)
		}
		if req.Reader == nil {
			return BuildAuthorization{}, errors.New("lecture du workflow au SHA requise")
		}
		raw, err := req.Reader.ReadFileAtRef(ctx, wf.Repository, wf.Path, strings.TrimSpace(claims.SHA))
		if err != nil {
			return BuildAuthorization{}, fmt.Errorf("workflow introuvable au commit déclaré: %w", err)
		}
		calls, err := ValidateCallerWorkflow(raw, approved, tenant, project)
		if err != nil {
			return BuildAuthorization{}, err
		}
		found := false
		for _, call := range calls {
			if call.Image != image {
				continue
			}
			task = call.Task
			parsed, perr := ParseWorkflowRef(call.WorkflowRef)
			if perr != nil {
				return BuildAuthorization{}, perr
			}
			filename := strings.TrimPrefix(parsed.Path, ".forgejo/workflows/")
			taskRef = approvedTaskRef(filename, call.ApprovedRef)
			found = true
			break
		}
		if !found {
			return BuildAuthorization{}, errors.New("aucun workflow standard approuvé pour cette image")
		}
	}
	if !releases.IsStandardTask(task) {
		return BuildAuthorization{}, fmt.Errorf("tâche Pipelines non standard: %q", task)
	}
	builder := strings.TrimSpace(claims.Subject)
	if builder == "" {
		builder = "ci:" + strings.TrimSpace(claims.Repository)
	}
	return BuildAuthorization{
		Tenant: tenant, Project: project, Image: image, Repository: strings.TrimSpace(claims.Repository),
		Ref: ref, SHA: strings.TrimSpace(claims.SHA), WorkflowRef: strings.TrimSpace(claims.WorkflowRef),
		Task: task, TaskRef: taskRef, ApprovedRef: wf.Ref, Builder: builder, RefProtected: claims.RefProtected,
	}, nil
}

// AuthorizeBuild evaluates the CI policy for a build/push request.
func AuthorizeBuild(ctx context.Context, claims OIDCClaims, req PolicyRequest) (BuildAuthorization, error) {
	return authorizeBuild(ctx, claims, req, false)
}

// AuthorizeRelease evaluates the CI policy and signs release.json with the
// control-plane attestation key. Only standard approved workflows targeting a
// protected v* tag in the tenant/project namespace can obtain an attestation.
func AuthorizeRelease(ctx context.Context, claims OIDCClaims, req ReleaseRequest, key []byte) (releases.ReleaseInfo, []byte, error) {
	tag := strings.TrimSpace(req.Tag)
	if !tagRE.MatchString(tag) {
		return releases.ReleaseInfo{}, nil, errors.New("tag de release invalide")
	}
	version := strings.TrimSpace(req.Version)
	if !versionRE.MatchString(version) {
		return releases.ReleaseInfo{}, nil, errors.New("version de release invalide")
	}
	if strings.TrimSpace(req.Image) == "" {
		return releases.ReleaseInfo{}, nil, errors.New("image requise")
	}
	if err := releases.ValidateDigest(req.Digest); err != nil {
		return releases.ReleaseInfo{}, nil, err
	}
	auth, err := authorizeBuild(ctx, claims, req.PolicyRequest, true)
	if err != nil {
		return releases.ReleaseInfo{}, nil, err
	}
	if auth.Ref != "refs/tags/"+tag {
		return releases.ReleaseInfo{}, nil, errors.New("ref du jeton OIDC incohérente avec le tag de release")
	}
	rel := releases.ReleaseInfo{
		Version: version, Image: auth.Image, Tag: tag, Digest: strings.TrimSpace(req.Digest),
		Commit: auth.SHA, SourceCommit: auth.SHA, Task: auth.Task, TaskRef: auth.TaskRef,
		Builder: auth.Builder, Repository: auth.Repository,
	}
	signed, err := releases.Sign(key, rel)
	if err != nil {
		return releases.ReleaseInfo{}, nil, err
	}
	raw, err := json.MarshalIndent(signed, "", "  ")
	if err != nil {
		return releases.ReleaseInfo{}, nil, err
	}
	if _, err := releases.ResolveReleaseBytes(raw, key, auth.Tenant, auth.Project); err != nil {
		return releases.ReleaseInfo{}, nil, fmt.Errorf("attestation produite invalide: %w", err)
	}
	return signed, raw, nil
}
