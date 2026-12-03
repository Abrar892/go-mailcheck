package mailcheck_test

import (
	"testing"

	"github.com/Abrar892/go-mailcheck/internal/mailcheck"
)

func TestValidSyntax(t *testing.T) {
	valid := []string{
		"alice@example.com",
		"first.last+tag@sub.example.co.uk",
		"user_name@xn--nxasmq6b.example",
		`"quoted name"@example.com`,
		`"weird@name"@example.com`,
		"a@b.co",
		"1234567890@example.com",
		"!#$%&'*+-/=?^_`{|}~@example.com",
	}
	for _, addr := range valid {
		if !mailcheck.ValidSyntax(addr) {
			t.Errorf("ValidSyntax(%q) = false, want true", addr)
		}
	}

	invalid := []string{
		"",
		"plainaddress",
		"@example.com",
		"alice@",
		"alice@example",
		"alice@.example.com",
		"alice@example.com.",
		"alice..bob@example.com",
		".alice@example.com",
		"alice.@example.com",
		"alice@-example.com",
		"alice@example-.com",
		"alice@exam ple.com",
		"alice@example.c_m",
		"alice@127.0.0.1",
		"alice@[127.0.0.1]",
		"alice@example.com@extra.com",
		"\"unterminated@example.com",
		"alice@" + string(make([]byte, 250)),
	}
	for _, addr := range invalid {
		if mailcheck.ValidSyntax(addr) {
			t.Errorf("ValidSyntax(%q) = true, want false", addr)
		}
	}
}

func TestSplitAddress(t *testing.T) {
	local, domain, err := mailcheck.SplitAddress(`"weird@name"@example.com`)
	if err != nil {
		t.Fatalf("SplitAddress: %v", err)
	}
	if local != `"weird@name"` || domain != "example.com" {
		t.Fatalf("got local=%q domain=%q", local, domain)
	}

	if _, _, err := mailcheck.SplitAddress("no-at-sign"); err == nil {
		t.Error("SplitAddress(no-at-sign) should fail")
	}
	if _, _, err := mailcheck.SplitAddress("a@b@c.com"); err == nil {
		t.Error("SplitAddress with two unquoted @ should fail")
	}
}

func TestIsDisposableDomain(t *testing.T) {
	if !mailcheck.IsDisposableDomain("mailinator.com") {
		t.Error("mailinator.com should be disposable")
	}
	if !mailcheck.IsDisposableDomain("sub.mailinator.com") {
		t.Error("sub.mailinator.com should be disposable")
	}
	if !mailcheck.IsDisposableDomain("TEMP-MAIL.ORG") {
		t.Error("case-insensitive match should work")
	}
	if mailcheck.IsDisposableDomain("gmail.com") {
		t.Error("gmail.com should not be disposable")
	}
	if mailcheck.IsDisposableDomain("notmailinator.com") {
		t.Error("suffix without dot boundary should not match")
	}
}
