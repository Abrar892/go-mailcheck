package mailcheck

import (
	"context"
	"net"
	"sort"
	"strings"
)

// MXRecord is one mail exchanger for a domain.
type MXRecord struct {
	Host string
	Pref uint16
}

// Resolver resolves mail hosts for a domain. It is an interface so tests
// can substitute canned answers and the verifier never needs real DNS.
type Resolver interface {
	// LookupMX returns the domain's MX records, sorted by preference
	// (lowest first). It returns an empty slice when the domain has none.
	LookupMX(ctx context.Context, domain string) ([]MXRecord, error)
	// LookupHost resolves a hostname to IP addresses (used for the
	// implicit-MX fallback when a domain publishes no MX records).
	LookupHost(ctx context.Context, host string) ([]string, error)
}

// NetResolver is the production Resolver backed by the system DNS.
type NetResolver struct{}

// LookupMX implements Resolver.
func (NetResolver) LookupMX(ctx context.Context, domain string) ([]MXRecord, error) {
	recs, err := net.DefaultResolver.LookupMX(ctx, domain)
	if err != nil {
		return nil, err
	}
	out := make([]MXRecord, 0, len(recs))
	for _, r := range recs {
		out = append(out, MXRecord{Host: strings.TrimSuffix(r.Host, "."), Pref: r.Pref})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Pref < out[j].Pref })
	return out, nil
}

// LookupHost implements Resolver.
func (NetResolver) LookupHost(ctx context.Context, host string) ([]string, error) {
	return net.DefaultResolver.LookupHost(ctx, host)
}

// ResolveMailHosts returns the hosts that accept mail for domain, in the
// order they should be tried. Per RFC 5321 section 5.1, a domain with no
// MX records falls back to its A/AAAA records (implicit MX, preference 0).
// An error is returned only when DNS itself fails; a domain with no MX and
// no A/AAAA records yields an empty slice and no error.
func ResolveMailHosts(ctx context.Context, r Resolver, domain string) ([]MXRecord, error) {
	mx, err := r.LookupMX(ctx, domain)
	if err != nil {
		// A DNS error on MX does not prove the domain has no mail host:
		// NXDOMAIN is fatal, anything else is reported as an error.
		if dnsErr, ok := err.(*net.DNSError); ok && dnsErr.IsNotFound {
			return nil, nil
		}
		return nil, err
	}
	if len(mx) > 0 {
		sort.Slice(mx, func(i, j int) bool { return mx[i].Pref < mx[j].Pref })
		return mx, nil
	}
	ips, err := r.LookupHost(ctx, domain)
	if err != nil {
		if dnsErr, ok := err.(*net.DNSError); ok && dnsErr.IsNotFound {
			return nil, nil
		}
		return nil, err
	}
	if len(ips) == 0 {
		return nil, nil
	}
	return []MXRecord{{Host: domain, Pref: 0}}, nil
}
