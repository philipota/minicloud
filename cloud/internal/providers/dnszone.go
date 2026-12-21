package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/internal/resources"
)

type dnsZoneProvider struct{}

var (
	dnsDomainRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)
	recordTypes = map[string]bool{"A": true, "AAAA": true, "CNAME": true, "TXT": true, "MX": true, "NS": true, "SRV": true}
)

func (p *dnsZoneProvider) PlanUpdate(current, desired domain.Resource) (resources.UpdateDecision, error) {
	return resources.UpdateDecision{InPlace: true}, nil
}

func zoneDomain(r domain.Resource) (string, error) {
	var spec struct {
		Domain string `json:"domain"`
	}
	_ = json.Unmarshal(r.Spec, &spec)
	zone := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(spec.Domain), "."))
	if !dnsDomainRE.MatchString(zone) {
		return "", fmt.Errorf("domaine DNS invalide: %q", spec.Domain)
	}
	return zone, nil
}

func (p *dnsZoneProvider) Apply(ctx context.Context, op domain.Operation, r domain.Resource) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	zone, err := zoneDomain(r)
	if err != nil {
		return domain.ResourceStatus{}, nil, nil, err
	}
	records := map[string]any{}
	if existing, ok := r.Outputs["records"].(map[string]any); ok {
		for k, v := range existing {
			records[k] = v
		}
	}
	outputs := map[string]any{"zone": zone, "nameServers": []string{"ns1.minicloud.local", "ns2.minicloud.local"}, "records": records, "zoneId": r.UID}
	return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy", Usage: map[string]float64{"records": float64(len(records))}}, outputs, r.SecretRefs, nil
}

func (p *dnsZoneProvider) ActionWithParams(ctx context.Context, op domain.Operation, r domain.Resource, action string, params map[string]any) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	zone, err := zoneDomain(r)
	if err != nil {
		return domain.ResourceStatus{}, nil, nil, err
	}
	records := map[string]any{}
	if existing, ok := r.Outputs["records"].(map[string]any); ok {
		for k, v := range existing {
			records[k] = v
		}
	}
	name, _ := params["name"].(string)
	rtype := strings.ToUpper(strings.TrimSpace(fmt.Sprint(params["type"])))
	value := strings.TrimSpace(fmt.Sprint(params["value"]))
	if name == "" || name == "<nil>" {
		name = "@"
	}
	key := strings.ToLower(name) + "/" + rtype
	switch strings.ToLower(action) {
	case "put-record":
		if !recordTypes[rtype] {
			return domain.ResourceStatus{}, nil, nil, fmt.Errorf("type d'enregistrement invalide: %s", rtype)
		}
		if value == "" || value == "<nil>" {
			return domain.ResourceStatus{}, nil, nil, fmt.Errorf("valeur d'enregistrement requise")
		}
		ttl := 300.0
		if v, ok := params["ttl"].(float64); ok && v > 0 {
			ttl = v
		}
		records[key] = map[string]any{"name": name, "type": rtype, "value": value, "ttl": ttl}
	case "delete-record":
		if _, ok := records[key]; !ok {
			return domain.ResourceStatus{}, nil, nil, fmt.Errorf("enregistrement introuvable: %s", key)
		}
		delete(records, key)
	default:
		return domain.ResourceStatus{}, nil, nil, fmt.Errorf("action non supportée pour DNS: %s", action)
	}
	outputs := map[string]any{"zone": zone, "nameServers": []string{"ns1.minicloud.local", "ns2.minicloud.local"}, "records": records, "zoneId": r.UID}
	return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy", Usage: map[string]float64{"records": float64(len(records))}}, outputs, r.SecretRefs, nil
}
