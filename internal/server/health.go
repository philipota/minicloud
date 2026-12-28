package server

import (
	"context"
	"net/http"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/observability"
	"github.com/philipota/minicloud/internal/rbac"
)

type healthProbe struct {
	name  string
	check func(context.Context) observability.ComponentStatus
}

func (p healthProbe) Name() string { return p.name }
func (p healthProbe) Check(ctx context.Context) observability.ComponentStatus {
	if p.check == nil {
		return observability.ComponentStatus{Status: observability.StatusUnavailable}
	}
	return p.check(ctx)
}

func (s *Server) handleAPIHealth(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	if s.forbid(w, p, rbac.ActionSettingsRead, rbac.Scope{Type: domain.ScopeTenant, TenantUID: p.TenantUID}) {
		return
	}
	pkiProbe := observability.NewPKIProbe(func(context.Context) ([]observability.CertificateMetadata, error) {
		if s.pki == nil {
			return nil, context.Canceled
		}
		st, err := s.pki.Status()
		if err != nil {
			return nil, err
		}
		out := []observability.CertificateMetadata{
			{Name: "root", NotBefore: st.Root.NotBefore, NotAfter: st.Root.NotAfter},
			{Name: "intermediate", NotBefore: st.Intermediate.NotBefore, NotAfter: st.Intermediate.NotAfter},
		}
		for _, leaf := range st.Leaves {
			out = append(out, observability.CertificateMetadata{Name: leaf.Name, NotBefore: leaf.NotBefore, NotAfter: leaf.NotAfter})
		}
		return out, nil
	}, 30*24*time.Hour)
	storeProbe := healthProbe{name: "store", check: func(context.Context) observability.ComponentStatus {
		if s.deps.Store == nil {
			return observability.ComponentStatus{Status: observability.StatusUnavailable, Message: "store indisponible"}
		}
		return observability.ComponentStatus{Status: observability.StatusOK}
	}}
	sharedProbe := healthProbe{name: "sharedServices", check: func(ctx context.Context) observability.ComponentStatus {
		if s.deps.Store == nil {
			return observability.ComponentStatus{Status: observability.StatusUnavailable, Message: "registre partagé indisponible"}
		}
		accounts, err := s.deps.Store.ListSharedServiceAccounts(ctx, p.TenantUID, "")
		if err != nil {
			return observability.ComponentStatus{Status: observability.StatusDegraded, Message: "registre des comptes partagés indisponible"}
		}
		return observability.ComponentStatus{Status: observability.StatusOK, Message: "comptes partagés actifs: " + itoa(int64(len(accounts)))}
	}}
	probes := []observability.Probe{pkiProbe, storeProbe, sharedProbe}
	if edgeProbe, ok := s.edgeHealthProbe(r.Context()); ok {
		probes = append(probes, edgeProbe)
	}
	ag := observability.NewAggregator(observability.Options{Timeout: 2 * time.Second}, probes...)
	writeJSON(w, 200, ag.Check(r.Context()))
}
