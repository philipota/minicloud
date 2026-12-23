package ingress

import (
	"context"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/mholt/acmez/v3/acme"
)

// DNS01Provider creates and removes _acme-challenge TXT records.
type DNS01Provider interface {
	PresentDNS01(ctx context.Context, fqdn, value string) error
	CleanUpDNS01(ctx context.Context, fqdn, value string) error
}

// DNS01Solver adapts a DNS provider to acmez.Solver and waits for TXT
// propagation before letting the ACME server validate the challenge.
type DNS01Solver struct {
	Provider        DNS01Provider
	PropagationWait time.Duration
	PropagationPoll time.Duration
	LookupTXT       func(ctx context.Context, name string) ([]string, error)
}

func (s *DNS01Solver) Present(ctx context.Context, challenge acme.Challenge) error {
	if s.Provider == nil {
		return fmt.Errorf("fournisseur DNS-01 absent")
	}
	name := strings.TrimSuffix(challenge.DNS01TXTRecordName(), ".")
	value := challenge.DNS01KeyAuthorization()
	return s.Provider.PresentDNS01(ctx, name, value)
}

func (s *DNS01Solver) Wait(ctx context.Context, challenge acme.Challenge) error {
	wait := s.PropagationWait
	if wait <= 0 {
		wait = 2 * time.Minute
	}
	poll := s.PropagationPoll
	if poll <= 0 {
		poll = 2 * time.Second
	}
	lookup := s.LookupTXT
	if lookup == nil {
		lookup = func(ctx context.Context, name string) ([]string, error) {
			return net.DefaultResolver.LookupTXT(ctx, name)
		}
	}
	name := strings.TrimSuffix(challenge.DNS01TXTRecordName(), ".")
	value := challenge.DNS01KeyAuthorization()
	deadline := time.Now().Add(wait)
	for {
		txts, err := lookup(ctx, name)
		if err == nil {
			for _, txt := range txts {
				if strings.TrimSpace(txt) == value {
					return nil
				}
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("propagation DNS-01 non confirmée pour %s", name)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(poll):
		}
	}
}

func (s *DNS01Solver) CleanUp(ctx context.Context, challenge acme.Challenge) error {
	if s.Provider == nil {
		return nil
	}
	name := strings.TrimSuffix(challenge.DNS01TXTRecordName(), ".")
	value := challenge.DNS01KeyAuthorization()
	return s.Provider.CleanUpDNS01(ctx, name, value)
}
