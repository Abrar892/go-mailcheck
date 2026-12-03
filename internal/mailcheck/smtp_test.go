package mailcheck_test

import (
	"context"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Abrar892/go-mailcheck/internal/mailcheck"
)

// fakeResolver returns canned DNS answers.
type fakeResolver struct {
	mx      map[string][]mailcheck.MXRecord
	mxErr   map[string]error
	hosts   map[string][]string
	hostErr map[string]error
}

func (f *fakeResolver) LookupMX(_ context.Context, domain string) ([]mailcheck.MXRecord, error) {
	if err, ok := f.mxErr[domain]; ok {
		return nil, err
	}
	return f.mx[domain], nil
}

func (f *fakeResolver) LookupHost(_ context.Context, host string) ([]string, error) {
	if err, ok := f.hostErr[host]; ok {
		return nil, err
	}
	return f.hosts[host], nil
}

func nxdomain(name string) error {
	return &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
}

func TestResolveMailHostsMXOrder(t *testing.T) {
	r := &fakeResolver{mx: map[string][]mailcheck.MXRecord{
		"example.com": {{Host: "mx2.example.com", Pref: 20}, {Host: "mx1.example.com", Pref: 10}},
	}}
	hosts, err := mailcheck.ResolveMailHosts(context.Background(), r, "example.com")
	if err != nil {
		t.Fatalf("ResolveMailHosts: %v", err)
	}
	if len(hosts) != 2 || hosts[0].Host != "mx1.example.com" || hosts[1].Host != "mx2.example.com" {
		t.Fatalf("want MX sorted by preference, got %+v", hosts)
	}
}

func TestResolveMailHostsImplicitMX(t *testing.T) {
	r := &fakeResolver{
		mx:    map[string][]mailcheck.MXRecord{},
		hosts: map[string][]string{"example.com": {"93.184.216.34"}},
	}
	hosts, err := mailcheck.ResolveMailHosts(context.Background(), r, "example.com")
	if err != nil {
		t.Fatalf("ResolveMailHosts: %v", err)
	}
	if len(hosts) != 1 || hosts[0].Host != "example.com" || hosts[0].Pref != 0 {
		t.Fatalf("want implicit MX fallback to the domain itself, got %+v", hosts)
	}
}

func TestResolveMailHostsNXDOMAIN(t *testing.T) {
	r := &fakeResolver{
		mxErr:   map[string]error{"gone.example": nxdomain("gone.example")},
		hostErr: map[string]error{"gone.example": nxdomain("gone.example")},
	}
	hosts, err := mailcheck.ResolveMailHosts(context.Background(), r, "gone.example")
	if err != nil {
		t.Fatalf("NXDOMAIN should not be an error, got %v", err)
	}
	if len(hosts) != 0 {
		t.Fatalf("want no hosts for NXDOMAIN, got %+v", hosts)
	}
}

func TestResolveMailHostsDNSError(t *testing.T) {
	r := &fakeResolver{mxErr: map[string]error{
		"example.com": &net.DNSError{Err: "server misbehaving", Name: "example.com", IsTimeout: true},
	}}
	if _, err := mailcheck.ResolveMailHosts(context.Background(), r, "example.com"); err == nil {
		t.Error("transient DNS failure should be reported as an error")
	}
}

// fakeSMTP is a scripted SMTP server for probe tests.
type fakeSMTP struct {
	t            *testing.T
	ln           net.Listener
	greetingCode int // 0 means 220
	ehloCode     int // 0 means 250
	mailFromCode int // 0 means 250
	rcpt         func(to string) (int, string)

	mu       sync.Mutex
	commands []string
}

// fakeSMTPConfig sets the server's scripted replies. Zero values mean the
// normal 220 greeting / 250 EHLO / 250 MAIL FROM.
type fakeSMTPConfig struct {
	greetingCode int
	ehloCode     int
	mailFromCode int
}

func startFakeSMTP(t *testing.T, rcpt func(to string) (int, string), cfgs ...fakeSMTPConfig) *fakeSMTP {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	var cfg fakeSMTPConfig
	if len(cfgs) > 0 {
		cfg = cfgs[0]
	}
	s := &fakeSMTP{
		t:            t,
		ln:           ln,
		rcpt:         rcpt,
		greetingCode: cfg.greetingCode,
		ehloCode:     cfg.ehloCode,
		mailFromCode: cfg.mailFromCode,
	}
	go s.serve()
	t.Cleanup(func() { ln.Close() })
	return s
}

func (s *fakeSMTP) addr() string { return s.ln.Addr().String() }

func (s *fakeSMTP) serve() {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		go s.handle(conn)
	}
}

func (s *fakeSMTP) record(cmd string) {
	s.mu.Lock()
	s.commands = append(s.commands, cmd)
	s.mu.Unlock()
}

func (s *fakeSMTP) handle(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	greeting := s.greetingCode
	if greeting == 0 {
		greeting = 220
	}
	fmt.Fprintf(conn, "%d fake-smtp ready\r\n", greeting)
	r := newLineReader(conn)
	for {
		line, err := r.readLine()
		if err != nil {
			return
		}
		s.record(line)
		upper := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(upper, "EHLO"):
			if s.ehloCode != 0 {
				fmt.Fprintf(conn, "%d EHLO not implemented\r\n", s.ehloCode)
			} else {
				fmt.Fprintf(conn, "250-fake-smtp\r\n250 STARTTLS\r\n")
			}
		case strings.HasPrefix(upper, "HELO"):
			fmt.Fprintf(conn, "250 fake-smtp\r\n")
		case strings.HasPrefix(upper, "MAIL FROM:"):
			code := s.mailFromCode
			if code == 0 {
				code = 250
			}
			fmt.Fprintf(conn, "%d sender ok\r\n", code)
		case strings.HasPrefix(upper, "RCPT TO:"):
			to := strings.Trim(line[len("RCPT TO:"):], " <>")
			code, msg := s.rcpt(to)
			fmt.Fprintf(conn, "%d %s\r\n", code, msg)
		case strings.HasPrefix(upper, "QUIT"):
			fmt.Fprintf(conn, "221 bye\r\n")
			return
		default:
			fmt.Fprintf(conn, "500 unknown command\r\n")
		}
	}
}

// lineReader reads CRLF-terminated lines without bufio, to keep the fake
// server dependency-free of test-only helpers.
type lineReader struct {
	buf []byte
	c   net.Conn
}

func newLineReader(c net.Conn) *lineReader { return &lineReader{c: c} }

func (r *lineReader) readLine() (string, error) {
	for {
		for i, b := range r.buf {
			if b == '\n' {
				line := strings.TrimRight(string(r.buf[:i]), "\r")
				r.buf = append([]byte(nil), r.buf[i+1:]...)
				return line, nil
			}
		}
		chunk := make([]byte, 512)
		n, err := r.c.Read(chunk)
		if n > 0 {
			r.buf = append(r.buf, chunk[:n]...)
		}
		if err != nil {
			return "", err
		}
	}
}

// fixedDialer dials the fake server no matter which host was requested.
type fixedDialer struct{ addr string }

func (d fixedDialer) DialContext(ctx context.Context, _, _ string) (net.Conn, error) {
	var nd net.Dialer
	return nd.DialContext(ctx, "tcp", d.addr)
}

func TestProbeSMTPAccepted(t *testing.T) {
	srv := startFakeSMTP(t, func(to string) (int, string) {
		if to == "alice@example.com" {
			return 250, "OK"
		}
		return 550, "no such user"
	})
	pr := mailcheck.ProbeSMTP(context.Background(), fixedDialer{srv.addr()}, "mx.example.com", "sender@example.org", "alice@example.com", 5*time.Second)
	if pr.Err != nil {
		t.Fatalf("probe: %v", pr.Err)
	}
	if !pr.Accepted || pr.Code != 250 {
		t.Fatalf("want accepted 250, got %+v", pr)
	}
}

func TestProbeSMTPRejected(t *testing.T) {
	srv := startFakeSMTP(t, func(to string) (int, string) { return 550, "mailbox unavailable" })
	pr := mailcheck.ProbeSMTP(context.Background(), fixedDialer{srv.addr()}, "mx.example.com", "sender@example.org", "ghost@example.com", 5*time.Second)
	if pr.Err != nil {
		t.Fatalf("probe: %v", pr.Err)
	}
	if pr.Accepted || pr.Code != 550 || pr.Temporary {
		t.Fatalf("want rejected 550, got %+v", pr)
	}
}

func TestProbeSMTPTemporary(t *testing.T) {
	srv := startFakeSMTP(t, func(to string) (int, string) { return 451, "try again later" })
	pr := mailcheck.ProbeSMTP(context.Background(), fixedDialer{srv.addr()}, "mx.example.com", "sender@example.org", "alice@example.com", 5*time.Second)
	if pr.Err != nil {
		t.Fatalf("probe: %v", pr.Err)
	}
	if pr.Accepted || !pr.Temporary || pr.Code != 451 {
		t.Fatalf("want temporary 451, got %+v", pr)
	}
}

func TestProbeSMTPBadGreeting(t *testing.T) {
	srv := startFakeSMTP(t, func(to string) (int, string) { return 250, "OK" }, fakeSMTPConfig{greetingCode: 554})
	pr := mailcheck.ProbeSMTP(context.Background(), fixedDialer{srv.addr()}, "mx.example.com", "sender@example.org", "alice@example.com", 5*time.Second)
	if pr.Err == nil {
		t.Fatalf("want an error for a 554 greeting, got %+v", pr)
	}
}

func TestProbeSMTPHeloFallback(t *testing.T) {
	srv := startFakeSMTP(t, func(to string) (int, string) { return 250, "OK" }, fakeSMTPConfig{ehloCode: 500})
	pr := mailcheck.ProbeSMTP(context.Background(), fixedDialer{srv.addr()}, "mx.example.com", "sender@example.org", "alice@example.com", 5*time.Second)
	if pr.Err != nil {
		t.Fatalf("probe: %v", pr.Err)
	}
	if !pr.Accepted {
		t.Fatalf("want accepted after HELO fallback, got %+v", pr)
	}
	srv.mu.Lock()
	defer srv.mu.Unlock()
	foundHELO := false
	for _, c := range srv.commands {
		if strings.HasPrefix(strings.ToUpper(c), "HELO") {
			foundHELO = true
		}
	}
	if !foundHELO {
		t.Errorf("expected a HELO command after EHLO 500, saw %v", srv.commands)
	}
}

func TestProbeSMTPMailFromRejected(t *testing.T) {
	srv := startFakeSMTP(t, func(to string) (int, string) { return 250, "OK" }, fakeSMTPConfig{mailFromCode: 550})
	pr := mailcheck.ProbeSMTP(context.Background(), fixedDialer{srv.addr()}, "mx.example.com", "sender@example.org", "alice@example.com", 5*time.Second)
	if pr.Err == nil {
		t.Fatalf("want an error when MAIL FROM is rejected, got %+v", pr)
	}
}

func TestProbeSMTPDialFailure(t *testing.T) {
	pr := mailcheck.ProbeSMTP(context.Background(), fixedDialer{"127.0.0.1:1"}, "mx.example.com", "sender@example.org", "alice@example.com", time.Second)
	if pr.Err == nil {
		t.Fatalf("want a dial error, got %+v", pr)
	}
}

func TestProbeSMTPNoMessageSent(t *testing.T) {
	srv := startFakeSMTP(t, func(to string) (int, string) { return 250, "OK" })
	mailcheck.ProbeSMTP(context.Background(), fixedDialer{srv.addr()}, "mx.example.com", "sender@example.org", "alice@example.com", 5*time.Second)
	srv.mu.Lock()
	defer srv.mu.Unlock()
	for _, c := range srv.commands {
		if strings.HasPrefix(strings.ToUpper(c), "DATA") {
			t.Errorf("probe must never issue DATA, saw %v", srv.commands)
		}
	}
}
