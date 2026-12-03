package mailcheck

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync"
	"time"
)

// Verifier runs the full deliverability check for one address:
//
//  1. Syntax validation (no network involved).
//  2. MX lookup, with the RFC 5321 implicit-MX fallback to A/AAAA.
//  3. Catch-all probe: RCPT TO a random local part at the domain. If the
//     server accepts it, the domain accepts everything and the verdict is
//     catch-all — the real address cannot be confirmed either way.
//  4. Real probe: RCPT TO the address at the highest-priority reachable MX.
//
// Steps 3 and 4 try each MX host in preference order until one answers;
// a host that times out or refuses the connection is skipped, not fatal.
type Verifier struct {
	Resolver Resolver
	Dialer   Dialer
	// From is the envelope sender used for MAIL FROM. Many servers reject
	// empty or undeliverable senders, so use a real address you control.
	From string
	// Timeout bounds a single DNS lookup or SMTP probe.
	Timeout time.Duration
	// NoSMTP skips the live probe: the verdict then rests on DNS alone
	// (deliverable = the domain has a mail host).
	NoSMTP bool
}

// DefaultFrom is used when Verifier.From is empty.
const DefaultFrom = "mailcheck@example.com"

// randomLocalPart returns a local part no real mailbox will have, for the
// catch-all probe.
func randomLocalPart() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "mailcheck-nonexistent"
	}
	return "mailcheck-" + hex.EncodeToString(b)
}

// probeAnyHost tries the RCPT probe against each host in order and returns
// the first result that actually reached a server. Hosts that fail to dial
// are skipped; the last transport error is kept for the report.
func (v *Verifier) probeAnyHost(ctx context.Context, hosts []MXRecord, from, to string) ProbeResult {
	var last ProbeResult
	for _, h := range hosts {
		pr := ProbeSMTP(ctx, v.Dialer, h.Host, from, to, v.Timeout)
		if pr.Err == nil {
			return pr
		}
		last = pr
	}
	if last.Err == nil {
		last.Err = fmt.Errorf("no mail hosts to try")
	}
	return last
}

// Verify checks one address and returns its verdict.
func (v *Verifier) Verify(ctx context.Context, email string) Result {
	start := time.Now()
	res := Result{Email: email}
	defer func() { res.DurationMs = time.Since(start).Milliseconds() }()

	_, domain, err := SplitAddress(email)
	if err != nil {
		res.Verdict = VerdictInvalid
		res.Reason = err.Error()
		return res
	}
	res.Disposable = IsDisposableDomain(domain)

	from := v.From
	if from == "" {
		from = DefaultFrom
	}

	hosts, err := ResolveMailHosts(ctx, v.Resolver, domain)
	if err != nil {
		res.Verdict = VerdictUnknown
		res.Reason = fmt.Sprintf("DNS lookup failed: %v", err)
		return res
	}
	if len(hosts) == 0 {
		res.Verdict = VerdictUndeliverable
		res.Reason = "domain has no MX records and no A/AAAA records"
		return res
	}
	res.MXHost = hosts[0].Host

	if v.NoSMTP {
		res.Verdict = VerdictDeliverable
		res.Reason = "domain has a mail host (DNS-only check, no SMTP probe)"
		return res
	}

	// Catch-all probe first: if the server takes a random address, it
	// takes everything and the real probe proves nothing.
	catchAll := v.probeAnyHost(ctx, hosts, from, randomLocalPart()+"@"+domain)
	if catchAll.Err == nil && catchAll.Accepted {
		res.Verdict = VerdictCatchAll
		res.SMTPCode = catchAll.Code
		res.Reason = fmt.Sprintf("server %s accepts any local part (catch-all domain)", catchAll.Host)
		return res
	}

	pr := v.probeAnyHost(ctx, hosts, from, email)
	res.SMTPCode = pr.Code
	res.MXHost = pr.Host
	if pr.Err != nil {
		res.Verdict = VerdictUnknown
		res.Reason = fmt.Sprintf("SMTP probe failed: %v", pr.Err)
		return res
	}
	switch {
	case pr.Accepted:
		res.Verdict = VerdictDeliverable
		res.Reason = fmt.Sprintf("server %s accepted RCPT TO", pr.Host)
	case pr.Temporary:
		res.Verdict = VerdictUnknown
		res.Reason = fmt.Sprintf("server %s replied %d (temporary): %s", pr.Host, pr.Code, pr.Message)
	default:
		res.Verdict = VerdictUndeliverable
		res.Reason = fmt.Sprintf("server %s rejected RCPT TO with %d: %s", pr.Host, pr.Code, pr.Message)
	}
	return res
}

// VerifyMany checks many addresses with a worker pool of size jobs and
// returns results in the same order as the input. jobs <= 0 means 1.
func (v *Verifier) VerifyMany(ctx context.Context, emails []string, jobs int) []Result {
	if jobs < 1 {
		jobs = 1
	}
	results := make([]Result, len(emails))
	sem := make(chan struct{}, jobs)
	var wg sync.WaitGroup
	for i, email := range emails {
		wg.Add(1)
		go func(i int, email string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			results[i] = v.Verify(ctx, email)
		}(i, email)
	}
	wg.Wait()
	return results
}
