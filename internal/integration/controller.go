package integration

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/jobs"
)

// ReconcileResult reports one generic reconciliation pass over an integration
// scope. Reason only contains sanitized drift/count details, never secret
// material.
type ReconcileResult struct {
	Observed bool
	Drifted  bool
	Applied  bool
	Result   DirectoryApplyResult
	Reason   string
}

// Controller is the generic reconciliation engine. It contains no
// backend-specific branches; all backend interaction goes through adapters
// bound to a Registry.
type Controller struct {
	Registry *Registry
	Now      func() time.Time
}

// NewController creates a controller over the given integration registry.
func NewController(reg *Registry) *Controller {
	return &Controller{Registry: reg, Now: time.Now}
}

// ReconcileDirectory validates the integration, observes the backend directory
// when an observer is available, reports drift, and reapplies the complete
// desired state when repair is requested or the backend state cannot be
// verified. Returned errors are sanitized with the shared redaction approach.
func (c *Controller) ReconcileDirectory(ctx context.Context, integration ServiceIntegration, desired []DirectoryAccount, repair bool) (ReconcileResult, error) {
	var result ReconcileResult
	if c == nil || c.Registry == nil {
		return result, sanitizeControllerError(errors.New("integration: controller registry is required"))
	}
	if err := integration.Validate(); err != nil {
		return result, sanitizeControllerError(err)
	}
	if !integration.Has(CapabilityDirectorySync) {
		return result, sanitizeControllerError(fmt.Errorf("integration: %s/%s does not declare %s capability", integration.ServiceID, integration.InstanceID, CapabilityDirectorySync))
	}
	binding, ok := c.Registry.Get(integration.ServiceID, integration.InstanceID)
	if !ok {
		return result, sanitizeControllerError(fmt.Errorf("integration: no binding registered for %s/%s", integration.ServiceID, integration.InstanceID))
	}
	if err := binding.Integration.Validate(); err != nil {
		return result, sanitizeControllerError(err)
	}
	if !binding.Integration.Has(CapabilityDirectorySync) {
		return result, sanitizeControllerError(fmt.Errorf("integration: binding %s/%s does not declare %s capability", integration.ServiceID, integration.InstanceID, CapabilityDirectorySync))
	}
	if binding.Directory == nil {
		return result, sanitizeControllerError(fmt.Errorf("integration: directory adapter not configured for %s/%s", integration.ServiceID, integration.InstanceID))
	}

	effective := cloneServiceIntegration(binding.Integration)
	desiredState := DirectoryDesiredState{
		Integration: effective,
		Accounts:    copyDirectoryAccounts(desired),
	}
	if binding.Observer != nil {
		observed, err := binding.Observer.ObserveDirectory(ctx, effective)
		if err != nil {
			return result, sanitizeControllerError(fmt.Errorf("integration: observe directory %s/%s: %w", effective.ServiceID, effective.InstanceID, err))
		}
		if observed.Observed {
			result.Observed = true
			drifted, reason := compareDirectoryAccounts(desired, observed.Accounts)
			if !drifted {
				return result, nil
			}
			result.Drifted = true
			result.Reason = reason
			if !repair {
				return result, nil
			}
		} else {
			result.Reason = "observer returned no state; reapplying desired directory"
		}
	} else {
		result.Reason = "observer not configured; reapplying desired directory"
	}

	applied, err := binding.Directory.ApplyDirectory(ctx, desiredState)
	if err != nil {
		result.Result = applied
		return result, sanitizeControllerError(fmt.Errorf("integration: apply directory %s/%s: %w", effective.ServiceID, effective.InstanceID, err))
	}
	result.Applied = true
	result.Result = applied
	return result, nil
}

type sanitizedError struct {
	msg   string
	cause error
}

func (e *sanitizedError) Error() string { return e.msg }
func (e *sanitizedError) Unwrap() error { return e.cause }

func sanitizeControllerError(err error) error {
	if err == nil {
		return nil
	}
	return &sanitizedError{msg: jobs.SanitizeError(err), cause: err}
}

func cloneServiceIntegration(in ServiceIntegration) ServiceIntegration {
	out := in
	out.Capabilities = append([]Capability(nil), in.Capabilities...)
	out.Endpoints = append([]string(nil), in.Endpoints...)
	if in.Config != nil {
		out.Config = make(map[string]any, len(in.Config))
		for k, v := range in.Config {
			out.Config[k] = v
		}
	}
	if in.SecretRefs != nil {
		out.SecretRefs = make(map[string]string, len(in.SecretRefs))
		for k, v := range in.SecretRefs {
			out.SecretRefs[k] = v
		}
	}
	return out
}

func copyDirectoryAccounts(accounts []DirectoryAccount) []DirectoryAccount {
	out := make([]DirectoryAccount, len(accounts))
	for i, account := range accounts {
		out[i] = account
		out[i].Groups = append([]string(nil), account.Groups...)
		out[i].Roles = append([]string(nil), account.Roles...)
	}
	return out
}

type comparableAccount struct {
	key        string
	externalID string
	uid        string
	name       string
	email      string
	groups     []string
	roles      []string
	disabled   bool
	status     string
	quota      int64
}

func canonicalDirectoryAccounts(accounts []DirectoryAccount) []comparableAccount {
	out := make([]comparableAccount, 0, len(accounts))
	for _, account := range accounts {
		key := account.ExternalID
		if key == "" {
			key = account.UID
		}
		out = append(out, comparableAccount{
			key:        key,
			externalID: account.ExternalID,
			uid:        account.UID,
			name:       account.Name,
			email:      account.Email,
			groups:     canonicalDirectorySet(account.Groups),
			roles:      canonicalDirectorySet(account.Roles),
			disabled:   account.Disabled,
			status:     account.Status,
			quota:      account.Quota,
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].key != out[j].key {
			return out[i].key < out[j].key
		}
		if out[i].externalID != out[j].externalID {
			return out[i].externalID < out[j].externalID
		}
		if out[i].uid != out[j].uid {
			return out[i].uid < out[j].uid
		}
		if out[i].name != out[j].name {
			return out[i].name < out[j].name
		}
		return out[i].email < out[j].email
	})
	return out
}

func canonicalDirectorySet(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	out := append([]string(nil), values...)
	sort.Strings(out)
	deduped := out[:1]
	for _, value := range out[1:] {
		if value != deduped[len(deduped)-1] {
			deduped = append(deduped, value)
		}
	}
	return deduped
}

func compareDirectoryAccounts(desired, observed []DirectoryAccount) (bool, string) {
	desiredCanonical := canonicalDirectoryAccounts(desired)
	observedCanonical := canonicalDirectoryAccounts(observed)
	var diffs []string
	if len(desiredCanonical) != len(observedCanonical) {
		diffs = append(diffs, fmt.Sprintf("account count differs: desired=%d observed=%d", len(desiredCanonical), len(observedCanonical)))
	}
	i, j := 0, 0
	for i < len(desiredCanonical) && j < len(observedCanonical) {
		switch {
		case desiredCanonical[i].key < observedCanonical[j].key:
			diffs = append(diffs, "missing account "+directoryAccountLabel(desiredCanonical[i]))
			i++
		case desiredCanonical[i].key > observedCanonical[j].key:
			diffs = append(diffs, "unexpected account "+directoryAccountLabel(observedCanonical[j]))
			j++
		default:
			if fields := differingDirectoryFields(desiredCanonical[i], observedCanonical[j]); len(fields) > 0 {
				diffs = append(diffs, "account "+directoryAccountLabel(desiredCanonical[i])+" differs: "+strings.Join(fields, ","))
			}
			i++
			j++
		}
	}
	for ; i < len(desiredCanonical); i++ {
		diffs = append(diffs, "missing account "+directoryAccountLabel(desiredCanonical[i]))
	}
	for ; j < len(observedCanonical); j++ {
		diffs = append(diffs, "unexpected account "+directoryAccountLabel(observedCanonical[j]))
	}
	if len(diffs) == 0 {
		return false, ""
	}
	return true, jobs.SanitizeError(errors.New(strings.Join(diffs, "; ")))
}

func directoryAccountLabel(account comparableAccount) string {
	switch {
	case account.externalID != "":
		return account.externalID
	case account.uid != "":
		return account.uid
	default:
		return "<unknown>"
	}
}

func differingDirectoryFields(desired, observed comparableAccount) []string {
	var fields []string
	if desired.name != observed.name {
		fields = append(fields, "name")
	}
	if desired.email != observed.email {
		fields = append(fields, "email")
	}
	if !equalDirectoryStrings(desired.groups, observed.groups) {
		fields = append(fields, "groups")
	}
	if !equalDirectoryStrings(desired.roles, observed.roles) {
		fields = append(fields, "roles")
	}
	if desired.disabled != observed.disabled {
		fields = append(fields, "disabled")
	}
	if desired.status != observed.status {
		fields = append(fields, "status")
	}
	if desired.quota != observed.quota {
		fields = append(fields, "quota")
	}
	return fields
}

func equalDirectoryStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
