package mailcheck

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// RenderText writes one human-readable line per result, plus a summary
// line, e.g.:
//
//	alice@example.com  deliverable  server mx.example.com accepted RCPT TO
//	bob@example.com    undeliverable  server mx.example.com rejected RCPT TO with 550: ...
//	2 checked: 1 deliverable, 1 undeliverable
func RenderText(w io.Writer, results []Result) {
	counts := map[Verdict]int{}
	for _, r := range results {
		counts[r.Verdict]++
		fmt.Fprintf(w, "%s\t%s\t%s\n", r.Email, r.Verdict, r.Reason)
		if r.Disposable {
			fmt.Fprintln(w, "\tnote: disposable-mail domain")
		}
	}
	var parts []string
	for _, v := range []Verdict{VerdictDeliverable, VerdictUndeliverable, VerdictCatchAll, VerdictUnknown, VerdictInvalid} {
		if counts[v] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", counts[v], v))
		}
	}
	fmt.Fprintf(w, "%d checked: %s\n", len(results), strings.Join(parts, ", "))
}

// RenderJSON writes the results as a JSON array.
func RenderJSON(w io.Writer, results []Result) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(results)
}

// ExitCode maps results to a process exit code for CI use:
//
//	0 — every address is deliverable or catch-all (no failures found)
//	1 — at least one address is undeliverable or invalid
//	2 — at least one check was inconclusive (unknown), nothing worse
func ExitCode(results []Result) int {
	code := 0
	for _, r := range results {
		switch r.Verdict {
		case VerdictUndeliverable, VerdictInvalid:
			return 1
		case VerdictUnknown:
			code = 2
		}
	}
	return code
}
