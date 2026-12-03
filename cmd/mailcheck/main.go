// Command mailcheck verifies whether email addresses are deliverable.
//
// It checks syntax, looks up the domain's MX records and asks the mail
// server itself — MAIL FROM / RCPT TO, then QUIT before DATA — so no
// message is ever sent. See the README for the full usage guide.
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/Abrar892/go-mailcheck/internal/mailcheck"
)

const version = "0.1.0"

const usage = `mailcheck — check whether email addresses are deliverable.

Usage:
  mailcheck check <email> [flags]     verify one address
  mailcheck bulk <file|-> [flags]     verify addresses listed one per line
                                      (use "-" to read from stdin)
  mailcheck version                   print the version

Flags:
  --from <addr>      envelope sender for MAIL FROM (default mailcheck@example.com)
  --timeout <dur>    per-lookup / per-probe timeout (default 10s)
  --jobs <n>         bulk mode: concurrent checks (default 5)
  --json             print results as JSON
  --no-smtp          DNS-only check: skip the live SMTP probe
  --fail-on <list>   comma-separated verdicts that force exit 1
                     (default: undeliverable,invalid)

Exit codes:
  0  every address deliverable or catch-all
  1  at least one address undeliverable / invalid (or listed in --fail-on)
  2  at least one check inconclusive (unknown), or a usage error

The SMTP probe only asks the server whether it accepts RCPT TO and quits
before DATA, so no email is sent. Some providers (notably Gmail and
Outlook) accept every RCPT TO at the edge and filter later; those domains
report as catch-all or deliverable and the verdict is only as strong as
the server's answer.
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	switch os.Args[1] {
	case "check":
		os.Exit(runCheck(os.Args[2:]))
	case "bulk":
		os.Exit(runBulk(os.Args[2:]))
	case "version":
		fmt.Printf("mailcheck %s\n", version)
	case "-h", "--help", "help":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", os.Args[1], usage)
		os.Exit(2)
	}
}

type options struct {
	from    string
	timeout time.Duration
	jobs    int
	json    bool
	noSMTP  bool
	failOn  string
}

// splitFlags separates flag arguments from positional ones so flags may
// appear before or after the address, e.g. both of these work:
//
//	mailcheck check alice@example.com --json
//	mailcheck check --json alice@example.com
//
// Go's flag package stops parsing at the first non-flag argument, so this
// pre-pass moves every flag (with its value, when it takes one) ahead of
// the positionals.
func splitFlags(args []string) (flags, rest []string) {
	valueFlags := map[string]bool{
		"-from": true, "--from": true,
		"-timeout": true, "--timeout": true,
		"-jobs": true, "--jobs": true,
		"-fail-on": true, "--fail-on": true,
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			rest = append(rest, args[i+1:]...)
			return flags, rest
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			rest = append(rest, a)
			continue
		}
		flags = append(flags, a)
		name := a
		if eq := strings.Index(a, "="); eq >= 0 {
			name = a[:eq]
		}
		if valueFlags[name] && !strings.Contains(a, "=") && i+1 < len(args) {
			i++
			flags = append(flags, args[i])
		}
	}
	return flags, rest
}

func parseFlags(args []string) (options, []string, error) {
	var o options
	fs := flag.NewFlagSet("mailcheck", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&o.from, "from", mailcheck.DefaultFrom, "")
	fs.DurationVar(&o.timeout, "timeout", 10*time.Second, "")
	fs.IntVar(&o.jobs, "jobs", 5, "")
	fs.BoolVar(&o.json, "json", false, "")
	fs.BoolVar(&o.noSMTP, "no-smtp", false, "")
	fs.StringVar(&o.failOn, "fail-on", "undeliverable,invalid", "")
	flags, rest := splitFlags(args)
	if err := fs.Parse(flags); err != nil {
		return o, nil, err
	}
	return o, rest, nil
}

func newVerifier(o options) *mailcheck.Verifier {
	return &mailcheck.Verifier{
		Resolver: mailcheck.NetResolver{},
		Dialer:   mailcheck.NetDialer{Timeout: o.timeout},
		From:     o.from,
		Timeout:  o.timeout,
		NoSMTP:   o.noSMTP,
	}
}

func render(o options, results []mailcheck.Result) error {
	if o.json {
		return mailcheck.RenderJSON(os.Stdout, results)
	}
	mailcheck.RenderText(os.Stdout, results)
	return nil
}

func exitFor(o options, results []mailcheck.Result) int {
	if strings.TrimSpace(o.failOn) != "" {
		want := map[mailcheck.Verdict]bool{}
		for _, v := range strings.Split(o.failOn, ",") {
			want[mailcheck.Verdict(strings.TrimSpace(v))] = true
		}
		for _, r := range results {
			if want[r.Verdict] {
				return 1
			}
		}
	}
	// Anything --fail-on did not catch still follows the standard
	// mapping (unknown checks report exit 2).
	return mailcheck.ExitCode(results)
}

func runCheck(args []string) int {
	o, rest, err := parseFlags(args)
	if err != nil || len(rest) != 1 {
		fmt.Fprint(os.Stderr, usage)
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	results := []mailcheck.Result{newVerifier(o).Verify(ctx, rest[0])}
	if err := render(o, results); err != nil {
		fmt.Fprintf(os.Stderr, "render: %v\n", err)
		return 2
	}
	return exitFor(o, results)
}

func readAddresses(r io.Reader) ([]string, error) {
	var out []string
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out = append(out, line)
	}
	return out, sc.Err()
}

func runBulk(args []string) int {
	o, rest, err := parseFlags(args)
	if err != nil || len(rest) != 1 {
		fmt.Fprint(os.Stderr, usage)
		return 2
	}
	var input io.Reader
	if rest[0] == "-" {
		input = os.Stdin
	} else {
		f, err := os.Open(rest[0])
		if err != nil {
			fmt.Fprintf(os.Stderr, "open %s: %v\n", rest[0], err)
			return 2
		}
		defer f.Close()
		input = f
	}
	emails, err := readAddresses(input)
	if err != nil {
		fmt.Fprintf(os.Stderr, "read addresses: %v\n", err)
		return 2
	}
	if len(emails) == 0 {
		fmt.Fprintln(os.Stderr, "no addresses to check")
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	results := newVerifier(o).VerifyMany(ctx, emails, o.jobs)
	if err := render(o, results); err != nil {
		fmt.Fprintf(os.Stderr, "render: %v\n", err)
		return 2
	}
	return exitFor(o, results)
}
