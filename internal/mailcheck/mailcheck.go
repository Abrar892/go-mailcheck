// Package mailcheck verifies whether an email address is deliverable by
// combining syntax validation, DNS MX lookup and a live SMTP RCPT probe.
//
// The verifier never sends a message: it opens an SMTP session, issues
// MAIL FROM / RCPT TO and quits before DATA, so the probe is invisible to
// the recipient. Every network dependency (DNS resolution and TCP dialing)
// is behind a small interface so tests can run against fakes with no
// network access at all.
package mailcheck

// Verdict is the outcome of verifying one address.
type Verdict string

const (
	// VerdictDeliverable means the MX host accepted RCPT TO for the address.
	VerdictDeliverable Verdict = "deliverable"
	// VerdictUndeliverable means the MX host rejected RCPT TO (5xx), or the
	// domain has no usable mail host.
	VerdictUndeliverable Verdict = "undeliverable"
	// VerdictCatchAll means the domain accepts mail for any local part, so
	// the probe cannot confirm this specific address exists.
	VerdictCatchAll Verdict = "catch-all"
	// VerdictUnknown means the check could not finish (temporary SMTP
	// failure, timeout, DNS error). The address may or may not exist.
	VerdictUnknown Verdict = "unknown"
	// VerdictInvalid means the address fails RFC 5321/5322 syntax checks.
	VerdictInvalid Verdict = "invalid"
)

// Result is the outcome of verifying a single address.
type Result struct {
	Email      string  `json:"email"`
	Verdict    Verdict `json:"verdict"`
	Reason     string  `json:"reason"`
	MXHost     string  `json:"mx_host,omitempty"`
	SMTPCode   int     `json:"smtp_code,omitempty"`
	Disposable bool    `json:"disposable,omitempty"`
	// DurationMs is the wall time the verification took.
	DurationMs int64 `json:"duration_ms"`
}
