# mailcheck — Email Deliverability Checker CLI

`mailcheck` answers a question every signup form, CRM import and newsletter
list quietly needs: **does this mailbox actually exist?** It checks syntax,
looks up the domain's MX records, then asks the mail server itself — `MAIL
FROM` / `RCPT TO`, then `QUIT` before `DATA` — so no email is ever sent.

```text
$ mailcheck check alice@example.com
alice@example.com  deliverable  server mx.example.com accepted RCPT TO
1 checked: 1 deliverable

$ mailcheck bulk list.txt --json
[
  {
    "email": "alice@example.com",
    "verdict": "deliverable",
    "reason": "server mx.example.com accepted RCPT TO",
    "mx_host": "mx.example.com",
    "smtp_code": 250,
    "duration_ms": 412
  },
  {
    "email": "ghost@example.com",
    "verdict": "undeliverable",
    "reason": "server mx.example.com rejected RCPT TO with 550: no such user",
    "mx_host": "mx.example.com",
    "smtp_code": 550,
    "duration_ms": 388
  }
]
2 checked: 1 deliverable, 1 undeliverable
```

## Verdicts

| Verdict | Meaning |
|---|---|
| `deliverable` | The MX host accepted `RCPT TO` for the address. |
| `undeliverable` | The MX host rejected it (5xx), or the domain has no mail host at all. |
| `catch-all` | The server accepts mail for *any* local part, so this address cannot be confirmed either way. |
| `unknown` | The check could not finish — temporary SMTP failure (4xx), timeout, or DNS error. |
| `invalid` | The address fails RFC 5321/5322 syntax checks. |

Disposable-mail domains (Mailinator, Guerrilla Mail, Temp Mail and friends)
are flagged on the result but never change the verdict — a throwaway
address can still be deliverable.

## Install

Requires Go 1.23 or later. Zero runtime dependencies — only the standard
library.

```sh
go install github.com/Abrar892/go-mailcheck/cmd/mailcheck@latest
```

Or build from source:

```sh
git clone https://github.com/Abrar892/go-mailcheck.git
cd go-mailcheck
go build -o mailcheck ./cmd/mailcheck
```

## Usage

```sh
# One address
mailcheck check alice@example.com

# A whole list, one address per line (# comments and blank lines skipped)
mailcheck bulk emails.txt
cat emails.txt | mailcheck bulk -

# DNS-only check — no live SMTP probe, verdict rests on MX presence
mailcheck check alice@example.com --no-smtp

# JSON output for scripts and CI
mailcheck check alice@example.com --json

# Use your own envelope sender (some servers reject unknown senders)
mailcheck check alice@example.com --from you@yourdomain.com

# Bulk with more parallelism and a tighter per-probe timeout
mailcheck bulk emails.txt --jobs 10 --timeout 5s
```

### Exit codes (CI-friendly)

| Code | Meaning |
|---|---|
| 0 | Every address deliverable or catch-all. |
| 1 | At least one address undeliverable or invalid. |
| 2 | At least one check inconclusive (`unknown`), or a usage error. |

`--fail-on` overrides the default: `--fail-on undeliverable,invalid,unknown`
exits 1 if any result matches, `--fail-on ""` disables the gate entirely.

## Design decisions

1. **The probe never sends mail.** The SMTP session ends after `RCPT TO`,
   before `DATA`. The recipient sees nothing and no message is queued.
2. **Catch-all detection comes first.** A server that accepts a random
   local part accepts everything, so probing the real address would only
   produce a false positive. The random local part (`mailcheck-<16 hex
   chars>`) is generated per check.
3. **MX hosts are tried in preference order, with the RFC 5321 fallback.**
   If a host refuses the connection or times out, the next MX is tried. A
   domain with no MX records falls back to its A/AAAA records (implicit MX).
4. **Every network dependency is an interface.** DNS resolution and TCP
   dialing sit behind `Resolver` and `Dialer`, so the whole verifier —
   including the SMTP state machine — is tested against in-process fakes
   with no network access. The test suite includes a scripted fake SMTP
   server covering accept, reject, greylisting, bad greetings, EHLO/HELO
   fallback and MAIL FROM rejection.

## Honest limits

A verdict is only as strong as the server's answer. Large providers
(Gmail, Outlook) accept almost every `RCPT TO` at the edge and filter
later, so their domains usually report `catch-all` or `deliverable`
regardless of whether the mailbox exists. Some servers also rate-limit or
block RCPT probing entirely; those addresses come back `unknown`, not
`undeliverable`.

## Tests

```sh
go test ./...
go vet ./...
```

## License

MIT — see [LICENSE](LICENSE).
