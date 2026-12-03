package mailcheck_test

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/Abrar892/go-mailcheck/internal/mailcheck"
)

func testVerifier(t *testing.T, r *fakeResolver, dialer mailcheck.Dialer) *mailcheck.Verifier {
	t.Helper()
	return &mailcheck.Verifier{
		Resolver: r,
		Dialer:   dialer,
		From:     "probe@example.org",
		Timeout:  5 * time.Second,
	}
}

func resolverFor(domain string) *fakeResolver {
	return &fakeResolver{mx: map[string][]mailcheck.MXRecord{
		domain: {{Host: "mx." + domain, Pref: 10}},
	}}
}

// acceptOnly returns a fake SMTP server that accepts exactly the given
// addresses and rejects everything else with 550.
func acceptOnly(t *testing.T, accepted ...string) *fakeSMTP {
	t.Helper()
	want := map[string]bool{}
	for _, a := range accepted {
		want[a] = true
	}
	return startFakeSMTP(t, func(to string) (int, string) {
		if want[to] {
			return 250, "OK"
		}
		return 550, "no such user"
	})
}

func TestVerifyDeliverable(t *testing.T) {
	srv := acceptOnly(t, "alice@example.com")
	v := testVerifier(t, resolverFor("example.com"), fixedDialer{srv.addr()})
	res := v.Verify(context.Background(), "alice@example.com")
	if res.Verdict != mailcheck.VerdictDeliverable {
		t.Fatalf("want deliverable, got %+v", res)
	}
	if res.MXHost == "" || res.SMTPCode != 250 {
		t.Fatalf("want MX host and code 250 recorded, got %+v", res)
	}
}

func TestVerifyUndeliverable(t *testing.T) {
	srv := acceptOnly(t, "alice@example.com")
	v := testVerifier(t, resolverFor("example.com"), fixedDialer{srv.addr()})
	res := v.Verify(context.Background(), "ghost@example.com")
	if res.Verdict != mailcheck.VerdictUndeliverable {
		t.Fatalf("want undeliverable, got %+v", res)
	}
	if res.SMTPCode != 550 {
		t.Fatalf("want code 550, got %+v", res)
	}
}

func TestVerifyCatchAll(t *testing.T) {
	// The server accepts every address: the domain is catch-all.
	srv := startFakeSMTP(t, func(to string) (int, string) { return 250, "OK" })
	v := testVerifier(t, resolverFor("example.com"), fixedDialer{srv.addr()})
	res := v.Verify(context.Background(), "anyone@example.com")
	if res.Verdict != mailcheck.VerdictCatchAll {
		t.Fatalf("want catch-all, got %+v", res)
	}
}

func TestVerifyInvalidSyntax(t *testing.T) {
	v := testVerifier(t, resolverFor("example.com"), fixedDialer{"127.0.0.1:1"})
	res := v.Verify(context.Background(), "not-an-address")
	if res.Verdict != mailcheck.VerdictInvalid {
		t.Fatalf("want invalid, got %+v", res)
	}
}

func TestVerifyNoMailHost(t *testing.T) {
	r := &fakeResolver{
		mxErr:   map[string]error{"dead.example": nxdomain("dead.example")},
		hostErr: map[string]error{"dead.example": nxdomain("dead.example")},
	}
	v := testVerifier(t, r, fixedDialer{"127.0.0.1:1"})
	res := v.Verify(context.Background(), "alice@dead.example")
	if res.Verdict != mailcheck.VerdictUndeliverable {
		t.Fatalf("want undeliverable for a domain with no mail host, got %+v", res)
	}
}

func TestVerifyTemporaryFailureIsUnknown(t *testing.T) {
	srv := startFakeSMTP(t, func(to string) (int, string) { return 451, "greylisted, try later" })
	v := testVerifier(t, resolverFor("example.com"), fixedDialer{srv.addr()})
	res := v.Verify(context.Background(), "alice@example.com")
	if res.Verdict != mailcheck.VerdictUnknown {
		t.Fatalf("want unknown for a 451 reply, got %+v", res)
	}
}

func TestVerifyDialFailureIsUnknown(t *testing.T) {
	v := testVerifier(t, resolverFor("example.com"), fixedDialer{"127.0.0.1:1"})
	res := v.Verify(context.Background(), "alice@example.com")
	if res.Verdict != mailcheck.VerdictUnknown {
		t.Fatalf("want unknown when no MX host answers, got %+v", res)
	}
}

func TestVerifyNoSMTPMode(t *testing.T) {
	v := testVerifier(t, resolverFor("example.com"), fixedDialer{"127.0.0.1:1"})
	v.NoSMTP = true
	res := v.Verify(context.Background(), "alice@example.com")
	if res.Verdict != mailcheck.VerdictDeliverable {
		t.Fatalf("want deliverable in DNS-only mode, got %+v", res)
	}
	if !strings.Contains(res.Reason, "DNS-only") {
		t.Fatalf("reason should say the check was DNS-only, got %q", res.Reason)
	}
}

func TestVerifyDisposableFlag(t *testing.T) {
	srv := acceptOnly(t, "alice@mailinator.com")
	v := testVerifier(t, resolverFor("mailinator.com"), fixedDialer{srv.addr()})
	res := v.Verify(context.Background(), "alice@mailinator.com")
	if res.Verdict != mailcheck.VerdictDeliverable {
		t.Fatalf("want deliverable, got %+v", res)
	}
	if !res.Disposable {
		t.Error("mailinator.com address should be flagged disposable")
	}
}

func TestVerifyManyPreservesOrder(t *testing.T) {
	srv := acceptOnly(t, "a@example.com", "c@example.com")
	v := testVerifier(t, resolverFor("example.com"), fixedDialer{srv.addr()})
	emails := []string{"a@example.com", "ghost@example.com", "c@example.com", "bad-address"}
	results := v.VerifyMany(context.Background(), emails, 3)
	if len(results) != len(emails) {
		t.Fatalf("want %d results, got %d", len(emails), len(results))
	}
	want := []mailcheck.Verdict{
		mailcheck.VerdictDeliverable,
		mailcheck.VerdictUndeliverable,
		mailcheck.VerdictDeliverable,
		mailcheck.VerdictInvalid,
	}
	for i, w := range want {
		if results[i].Email != emails[i] {
			t.Errorf("result %d: want email %q, got %q", i, emails[i], results[i].Email)
		}
		if results[i].Verdict != w {
			t.Errorf("result %d (%s): want %s, got %s", i, emails[i], w, results[i].Verdict)
		}
	}
}

func TestVerifyFallsBackToNextMX(t *testing.T) {
	// First MX host refuses connections; the verifier must try the second.
	srv := acceptOnly(t, "alice@example.com")
	r := &fakeResolver{mx: map[string][]mailcheck.MXRecord{
		"example.com": {
			{Host: "dead-mx.example.com", Pref: 10},
			{Host: "mx.example.com", Pref: 20},
		},
	}}
	// The fixed dialer ignores the host and always reaches the fake server,
	// so simulate the dead first host with a dialer that fails once.
	d := &failOnceDialer{real: fixedDialer{srv.addr()}}
	v := testVerifier(t, r, d)
	res := v.Verify(context.Background(), "alice@example.com")
	if res.Verdict != mailcheck.VerdictDeliverable {
		t.Fatalf("want deliverable after falling back to the second MX, got %+v", res)
	}
}

// failOnceDialer fails the first dial, then delegates.
type failOnceDialer struct {
	real mailcheck.Dialer
	used bool
}

func (d *failOnceDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	if !d.used {
		d.used = true
		return nil, &net.OpError{Op: "dial", Err: errors.New("connection refused")}
	}
	return d.real.DialContext(ctx, network, address)
}
