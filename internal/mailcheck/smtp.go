package mailcheck

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

// Dialer opens a TCP connection. It is an interface so tests can run the
// SMTP probe against an in-process fake server.
type Dialer interface {
	DialContext(ctx context.Context, network, address string) (net.Conn, error)
}

// NetDialer is the production Dialer.
type NetDialer struct {
	// Timeout bounds a single dial attempt.
	Timeout time.Duration
}

// DialContext implements Dialer.
func (d NetDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	nd := &net.Dialer{Timeout: d.Timeout}
	return nd.DialContext(ctx, network, address)
}

// ProbeResult is the outcome of one SMTP RCPT probe against one host.
type ProbeResult struct {
	Host string
	// Code is the numeric SMTP reply to RCPT TO (0 when no reply arrived).
	Code int
	// Message is the text of the RCPT TO reply.
	Message string
	// Accepted reports whether the server returned 250 to RCPT TO.
	Accepted bool
	// Temporary reports whether the failure was a 4xx reply: the address
	// may exist, the server is just unwilling to say so right now.
	Temporary bool
	// Err describes a transport failure (dial, timeout, bad greeting).
	Err error
}

// smtpSession is a minimal SMTP client: just enough of RFC 5321 to ask a
// server whether it will accept mail for an address. No message is ever
// sent — the session ends after RCPT TO, before DATA.
type smtpSession struct {
	conn net.Conn
	r    *bufio.Reader
}

// readReply reads one SMTP reply, following multi-line replies
// (code followed by '-' means more lines follow) and returning the code
// plus the joined text.
func (s *smtpSession) readReply() (int, string, error) {
	var lines []string
	for {
		line, err := s.r.ReadString('\n')
		if err != nil {
			return 0, "", err
		}
		line = strings.TrimRight(line, "\r\n")
		if len(line) < 4 {
			return 0, "", fmt.Errorf("malformed SMTP reply %q", line)
		}
		code, err := strconv.Atoi(line[:3])
		if err != nil {
			return 0, "", fmt.Errorf("malformed SMTP reply code %q", line)
		}
		lines = append(lines, line[4:])
		if line[3] != '-' {
			return code, strings.Join(lines, " "), nil
		}
	}
}

func (s *smtpSession) command(format string, args ...any) (int, string, error) {
	if _, err := fmt.Fprintf(s.conn, format+"\r\n", args...); err != nil {
		return 0, "", err
	}
	return s.readReply()
}

// ProbeSMTP asks host (port 25) whether it will accept mail for `to`,
// sent from `from`. The session is:
//
//	C: (connect)              S: 220 greeting
//	C: EHLO mailcheck         S: 250 ...
//	C: MAIL FROM:<from>       S: 250 ...
//	C: RCPT TO:<to>           S: 250 (accepted) / 550 (rejected) / 4xx (temp)
//	C: QUIT
//
// A non-250 RCPT reply is a verdict, not an error: the probe succeeded in
// asking the question. Only transport failures land in ProbeResult.Err.
func ProbeSMTP(ctx context.Context, dialer Dialer, host, from, to string, timeout time.Duration) ProbeResult {
	res := ProbeResult{Host: host}
	addr := net.JoinHostPort(host, "25")

	dctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	conn, err := dialer.DialContext(dctx, "tcp", addr)
	if err != nil {
		res.Err = fmt.Errorf("dial %s: %w", addr, err)
		return res
	}
	defer conn.Close()

	s := &smtpSession{conn: conn, r: bufio.NewReader(conn)}
	deadline := func() {
		_ = conn.SetDeadline(time.Now().Add(timeout))
	}
	deadline()
	code, msg, err := s.readReply()
	if err != nil {
		res.Err = fmt.Errorf("reading greeting: %w", err)
		return res
	}
	if code != 220 {
		res.Err = fmt.Errorf("unexpected greeting %d %q", code, msg)
		return res
	}

	deadline()
	code, msg, err = s.command("EHLO mailcheck")
	if err != nil {
		res.Err = fmt.Errorf("EHLO: %w", err)
		return res
	}
	if code == 500 || code == 502 {
		// Ancient server that does not know EHLO: fall back to HELO.
		deadline()
		code, msg, err = s.command("HELO mailcheck")
		if err != nil {
			res.Err = fmt.Errorf("HELO: %w", err)
			return res
		}
	}
	if code != 250 {
		res.Err = fmt.Errorf("EHLO/HELO rejected with %d %q", code, msg)
		return res
	}

	deadline()
	code, msg, err = s.command("MAIL FROM:<%s>", from)
	if err != nil {
		res.Err = fmt.Errorf("MAIL FROM: %w", err)
		return res
	}
	if code != 250 {
		// The server dislikes our sender address; that says nothing
		// about the recipient, so the probe is inconclusive.
		res.Temporary = code >= 400 && code < 500
		res.Code, res.Message = code, msg
		res.Err = fmt.Errorf("MAIL FROM rejected with %d %q", code, msg)
		return res
	}

	deadline()
	code, msg, err = s.command("RCPT TO:<%s>", to)
	if err != nil {
		res.Err = fmt.Errorf("RCPT TO: %w", err)
		return res
	}
	res.Code, res.Message = code, msg
	switch {
	case code == 250:
		res.Accepted = true
	case code >= 500:
		// Definitive rejection: no such mailbox (or relay denied).
	case code >= 400:
		res.Temporary = true
	default:
		res.Temporary = true
	}

	// Best-effort goodbye; the verdict is already recorded.
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	_, _, _ = s.command("QUIT")
	return res
}
