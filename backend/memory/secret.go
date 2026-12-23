package memory

import (
	"regexp"
	"strings"
)

var (
	// _key is a key whose format names it, wherever it stands in the text.
	_key = regexp.MustCompile(`\b(?:sk-(?:ant|proj|svcacct)-[\w-]{20,}|sk-[A-Za-z0-9]{32,}|` +
		`[rs]k_live_[A-Za-z0-9]{16,}|gh[oprsu]_[A-Za-z0-9]{20,}|github_pat_\w{20,}|glpat-[\w-]{20,}|` +
		`xox[abeoprs]-[\w-]{10,}|xapp-[\w-]{10,}|A[KS]IA[A-Z0-9]{16}|AIza[\w-]{35}|` +
		`eyJ[\w-]{10,}\.eyJ[\w-]{10,}\.)|-----BEGIN [A-Z ]*PRIVATE KEY-----`)
	// _labelled is a value given as a password or key: "password for staging: X", "API_KEY=X". Only
	// "for the wiki" or "(wiki)" may stand between the two, so "password policy is …" is no secret.
	_labelled = regexp.MustCompile("(?i)(?:^|[^a-z])(?:password|passwd|pwd|passphrase|passcode|token|" +
		"(?:api|private|(?:secret[ _-]?)?access|secret)[ _-]?key|secret)[\"'`*]*" +
		`(?:\s+(?:for|to|on|of|in)\s[^\n:=]{1,40}?|\s*\([^)\n]{1,40}\))?` +
		"\\s*(?::|=|\\sis\\s)[\\s\"'`*]*([^\\s\"'`*]+)")
	_digit  = regexp.MustCompile(`\d`)
	_letter = regexp.MustCompile(`[A-Za-z]`)
)

// SecretIn is why text is not saved to memory, "" when it may be: it holds a password or key, and
// memory is plain text that later runs read. A password made of words alone passes, since "password:
// ask Priya" looks the same.
func SecretIn(text string) string {
	found := _key.MatchString(text)
	for _, m := range _labelled.FindAllStringSubmatch(text, -1) {
		value := strings.TrimRight(m[1], ".,;)")
		found = found || len(value) >= 6 && _digit.MatchString(value) && _letter.MatchString(value) &&
			!strings.Contains(value, "://") && !strings.HasPrefix(strings.ToLower(value), "1password")
	}
	if !found {
		return ""
	}
	return "Not saved: this looks like a password or key, and memory is plain text. Tell them, and " +
		"suggest a password manager."
}
