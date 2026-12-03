package mailcheck

import "strings"

// disposableDomains is a small built-in list of well-known throwaway-mail
// providers. A disposable address can still be deliverable, so this only
// sets a flag on the result — it never changes the verdict. Subdomains of
// a listed domain count as well (mail.mailinator.com, for example).
var disposableDomains = []string{
	"10minutemail.com",
	"20minutemail.com",
	"33mail.com",
	"anonbox.net",
	"discard.email",
	"fakeinbox.com",
	"getnada.com",
	"guerrillamail.com",
	"guerrillamailblock.com",
	"hide.biz.st",
	"mailcatch.com",
	"maildrop.cc",
	"mailinator.com",
	"mailnesia.com",
	"mintemail.com",
	"mytemp.email",
	"sharklasers.com",
	"spamgourmet.com",
	"tempmail.com",
	"temp-mail.org",
	"throwawaymail.com",
	"trashmail.com",
	"yopmail.com",
}

// IsDisposableDomain reports whether domain is (or is under) a known
// disposable-mail provider.
func IsDisposableDomain(domain string) bool {
	domain = strings.ToLower(strings.TrimSpace(domain))
	for _, d := range disposableDomains {
		if domain == d || strings.HasSuffix(domain, "."+d) {
			return true
		}
	}
	return false
}
