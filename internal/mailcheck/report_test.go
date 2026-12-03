package mailcheck_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Abrar892/go-mailcheck/internal/mailcheck"
)

func sampleResults() []mailcheck.Result {
	return []mailcheck.Result{
		{Email: "a@example.com", Verdict: mailcheck.VerdictDeliverable, Reason: "accepted"},
		{Email: "b@example.com", Verdict: mailcheck.VerdictUndeliverable, Reason: "rejected 550"},
		{Email: "c@example.com", Verdict: mailcheck.VerdictUnknown, Reason: "timeout"},
	}
}

func TestExitCode(t *testing.T) {
	cases := []struct {
		name    string
		results []mailcheck.Result
		want    int
	}{
		{"all deliverable", []mailcheck.Result{{Verdict: mailcheck.VerdictDeliverable}}, 0},
		{"catch-all is ok", []mailcheck.Result{{Verdict: mailcheck.VerdictCatchAll}}, 0},
		{"empty is ok", nil, 0},
		{"undeliverable fails", sampleResults(), 1},
		{"invalid fails", []mailcheck.Result{{Verdict: mailcheck.VerdictInvalid}}, 1},
		{"unknown alone is 2", []mailcheck.Result{{Verdict: mailcheck.VerdictUnknown}}, 2},
		{"undeliverable beats unknown", []mailcheck.Result{
			{Verdict: mailcheck.VerdictUnknown},
			{Verdict: mailcheck.VerdictUndeliverable},
		}, 1},
	}
	for _, c := range cases {
		if got := mailcheck.ExitCode(c.results); got != c.want {
			t.Errorf("%s: ExitCode = %d, want %d", c.name, got, c.want)
		}
	}
}

func TestRenderText(t *testing.T) {
	var buf bytes.Buffer
	mailcheck.RenderText(&buf, sampleResults())
	out := buf.String()
	for _, want := range []string{"a@example.com", "deliverable", "b@example.com", "undeliverable", "3 checked"} {
		if !strings.Contains(out, want) {
			t.Errorf("RenderText output missing %q:\n%s", want, out)
		}
	}
}

func TestRenderJSON(t *testing.T) {
	var buf bytes.Buffer
	if err := mailcheck.RenderJSON(&buf, sampleResults()); err != nil {
		t.Fatalf("RenderJSON: %v", err)
	}
	var decoded []mailcheck.Result
	if err := json.Unmarshal(buf.Bytes(), &decoded); err != nil {
		t.Fatalf("rendered JSON does not decode: %v", err)
	}
	if len(decoded) != 3 || decoded[0].Email != "a@example.com" || decoded[1].Verdict != mailcheck.VerdictUndeliverable {
		t.Fatalf("unexpected decoded results: %+v", decoded)
	}
}
