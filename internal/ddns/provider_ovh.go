package ddns

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

func (o *OVHAPI) ListRecords(ctx context.Context, zone, rtype, name string) ([]Record, error) {
	if err := o.validateCredentials(); err != nil {
		return nil, err
	}
	zone = fqdn(zone)
	sub := ""
	if name != "" {
		var err error
		sub, err = subdomainForZone(zone, name)
		if err != nil {
			return nil, err
		}
	}
	fieldType := strings.ToUpper(strings.TrimSpace(rtype))
	records, err := o.listRecords(ctx, zone, fieldType, sub)
	if err != nil {
		return nil, err
	}
	out := make([]Record, 0, len(records))
	for _, rec := range records {
		full := absoluteName(zone, rec.SubDomain)
		if name != "" && fqdn(full) != fqdn(name) {
			continue
		}
		if fieldType != "" && !strings.EqualFold(rec.FieldType, fieldType) {
			continue
		}
		out = append(out, Record{ID: strconv.FormatInt(rec.ID, 10), Type: strings.ToUpper(rec.FieldType), Name: full, Content: rec.Target, TTL: rec.TTL})
	}
	return out, nil
}

func (o *OVHAPI) CreateRecord(ctx context.Context, zone string, rec Record) error {
	if err := o.validateCredentials(); err != nil {
		return err
	}
	zone = fqdn(zone)
	sub, err := subdomainForZone(zone, rec.Name)
	if err != nil {
		return err
	}
	ttl := rec.TTL
	if ttl <= 0 {
		ttl = 60
	}
	body := map[string]any{"fieldType": strings.ToUpper(rec.Type), "subDomain": sub, "target": rec.Content, "ttl": ttl}
	if err := o.do(ctx, http.MethodPost, "/domain/zone/"+url.PathEscape(zone)+"/record", body, nil); err != nil {
		return err
	}
	return o.do(ctx, http.MethodPost, "/domain/zone/"+url.PathEscape(zone)+"/refresh", map[string]any{}, nil)
}

func (o *OVHAPI) UpdateRecord(ctx context.Context, zone, id string, rec Record) error {
	if err := o.validateCredentials(); err != nil {
		return err
	}
	zone = fqdn(zone)
	if strings.TrimSpace(id) == "" {
		return errors.New("identifiant d'enregistrement OVH requis")
	}
	ttl := rec.TTL
	if ttl <= 0 {
		ttl = 60
	}
	body := map[string]any{"target": rec.Content, "ttl": ttl}
	if rec.Name != "" {
		if sub, err := subdomainForZone(zone, rec.Name); err == nil {
			body["subDomain"] = sub
		}
	}
	if err := o.do(ctx, http.MethodPut, "/domain/zone/"+url.PathEscape(zone)+"/record/"+url.PathEscape(id), body, nil); err != nil {
		return err
	}
	return o.do(ctx, http.MethodPost, "/domain/zone/"+url.PathEscape(zone)+"/refresh", map[string]any{}, nil)
}

func (o *OVHAPI) DeleteRecord(ctx context.Context, zone, id string) error {
	if err := o.validateCredentials(); err != nil {
		return err
	}
	zone = fqdn(zone)
	if strings.TrimSpace(id) == "" {
		return errors.New("identifiant d'enregistrement OVH requis")
	}
	if err := o.do(ctx, http.MethodDelete, "/domain/zone/"+url.PathEscape(zone)+"/record/"+url.PathEscape(id), nil, nil); err != nil {
		return err
	}
	return o.do(ctx, http.MethodPost, "/domain/zone/"+url.PathEscape(zone)+"/refresh", map[string]any{}, nil)
}

var _ RecordProvider = (*OVHAPI)(nil)
var _ = fmt.Sprintf
