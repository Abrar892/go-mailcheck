package mailcheck

import (
	"fmt"
	"strings"
)

// atext is the set of characters allowed in an unquoted local part
// (RFC 5322 section 3.2.3).
func isAtext(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	}
	switch c {
	case '!', '#', '$', '%', '&', '\'', '*', '+', '-', '/', '=', '?', '^', '_', '`', '{', '|', '}', '~':
		return true
	}
	return false
}

// validDotAtom reports whether s is a dot-atom: one or more atext runs
// separated by single dots, with no leading, trailing or doubled dot.
func validDotAtom(s string) bool {
	if s == "" || s[0] == '.' || s[len(s)-1] == '.' {
		return false
	}
	prevDot := false
	for i := 0; i < len(s); i++ {
		if s[i] == '.' {
			if prevDot {
				return false
			}
			prevDot = true
			continue
		}
		prevDot = false
		if !isAtext(s[i]) {
			return false
		}
	}
	return true
}

// validQuotedString reports whether s is a quoted-string: double quotes
// around printable ASCII (plus space) where '"' and '\' must be escaped.
func validQuotedString(s string) bool {
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return false
	}
	for i := 1; i < len(s)-1; i++ {
		c := s[i]
		if c == '\\' {
			i++
			if i >= len(s)-1 {
				return false
			}
			// Escaped character must be visible ASCII or space.
			if s[i] < 32 || s[i] > 126 {
				return false
			}
			continue
		}
		if c == '"' {
			return false
		}
		if c < 32 || c > 126 {
			return false
		}
	}
	return true
}

func validLocalPart(local string) bool {
	if local == "" || len(local) > 64 {
		return false
	}
	if local[0] == '"' {
		return validQuotedString(local)
	}
	return validDotAtom(local)
}

// validDomain reports whether s is a syntactically valid DNS domain:
// labels of letters/digits/hyphens (no leading or trailing hyphen),
// at most 63 bytes per label, at most 253 bytes total, and a TLD that
// contains at least one letter so bare numeric "domains" are rejected.
func validDomain(s string) bool {
	if s == "" || len(s) > 253 {
		return false
	}
	if s[0] == '.' || s[len(s)-1] == '.' {
		return false
	}
	labels := strings.Split(s, ".")
	if len(labels) < 2 {
		return false
	}
	for _, label := range labels {
		if label == "" || len(label) > 63 {
			return false
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	// The TLD must contain a letter: "user@127.0.0.1" is not a domain.
	tld := labels[len(labels)-1]
	hasLetter := false
	for i := 0; i < len(tld); i++ {
		if tld[i] >= 'a' && tld[i] <= 'z' || tld[i] >= 'A' && tld[i] <= 'Z' {
			hasLetter = true
			break
		}
	}
	return hasLetter
}

// SplitAddress splits an address into local part and domain. The split is
// at the last '@' outside a quoted local part, so
// `"weird@name"@example.com` parses correctly.
func SplitAddress(addr string) (local, domain string, err error) {
	if addr == "" || len(addr) > 254 {
		return "", "", fmt.Errorf("address must be 1-254 characters")
	}
	at := -1
	inQuotes := false
	escaped := false
	for i := 0; i < len(addr); i++ {
		c := addr[i]
		if escaped {
			escaped = false
			continue
		}
		switch c {
		case '\\':
			if inQuotes {
				escaped = true
			}
		case '"':
			inQuotes = !inQuotes
		case '@':
			if !inQuotes {
				at = i
			}
		}
	}
	if at <= 0 || at == len(addr)-1 {
		return "", "", fmt.Errorf("address must contain exactly one unquoted '@' separating local part and domain")
	}
	local, domain = addr[:at], addr[at+1:]
	if !validLocalPart(local) {
		return "", "", fmt.Errorf("invalid local part %q", local)
	}
	if !validDomain(domain) {
		return "", "", fmt.Errorf("invalid domain %q", domain)
	}
	return local, domain, nil
}

// ValidSyntax reports whether addr passes the RFC 5321/5322 syntax checks.
func ValidSyntax(addr string) bool {
	_, _, err := SplitAddress(addr)
	return err == nil
}
