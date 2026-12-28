package edge

import "context"

// JetgateAdapter is reserved for the later double-layer POC. It deliberately
// fails closed until an adapter is implemented and independently validated.
type JetgateAdapter struct{}

func NewJetgateAdapter() *JetgateAdapter { return &JetgateAdapter{} }

func (*JetgateAdapter) Provider() string { return AdapterJetgate }

func (*JetgateAdapter) Bootstrap(context.Context) (EdgeBootstrapResult, error) {
	return EdgeBootstrapResult{Provider: AdapterJetgate}, ErrNotSupported
}

func (*JetgateAdapter) Sync(context.Context, EdgeDesired) (EdgeSyncResult, error) {
	return EdgeSyncResult{Provider: AdapterJetgate}, ErrNotSupported
}

func (*JetgateAdapter) Health(context.Context) (EdgeHealth, error) {
	return EdgeHealth{Provider: AdapterJetgate, Available: false}, ErrNotSupported
}

func (*JetgateAdapter) Rollback(context.Context, int64) error { return ErrNotSupported }
