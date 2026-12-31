package memory

import (
	"regexp"
	"slices"
	"strings"
)

var (
	// _key is a key whose format names it, or a password in a URL, wherever it stands in the text.
	_key = regexp.MustCompile(`\b(?:sk-(?:ant|proj|svcacct|or)-[\w-]{20,}|sk-[A-Za-z0-9]{32,}|` +
		`[rs]k_live_[A-Za-z0-9]{16,}|gh[oprsu]_[A-Za-z0-9]{20,}|github_pat_\w{20,}|glpat-[\w-]{20,}|` +
		`npm_[A-Za-z0-9]{30,}|hf_[A-Za-z0-9]{30,}|xox[abeoprs]-[\w-]{10,}|xapp-[\w-]{10,}|` +
		`A[KS]IA[A-Z0-9]{16}|AIza[\w-]{35}|eyJ[\w-]{10,}\.eyJ[\w-]{10,}\.)|` +
		`://[^\s:/@]+:[^\s/@]+@|-----BEGIN [A-Z ]*PRIVATE KEY(?: BLOCK)?-----`)
	// _labelled is a value given as a password (1) or a key (2), the value last (3): "password for
	// staging: X", "API_KEY=X". Only "for the wiki" or "(wiki)" may stand between the two, so
	// "password policy is …" is no secret. The value may be the next line's, after its "- " and date.
	_labelled = regexp.MustCompile("(?i)(?:^|[^a-z])(?:(password|passwd|pwd|passphrase|passcode)|(token|" +
		"(?:api|private|(?:secret[ _-]?)?access|secret)[ _-]?key|secret))s?(?:_\\w+)?[\"'`*]*" +
		`(?:\s+(?:for|to|on|of|in)\s[^\n:=]{1,40}?|\s*\([^)\n]{1,40}\))?` +
		"\\s*(?::|=|\\s(?:is|are)[\\s:])[\\s\"'`*]*(?:- )?[\\s\"'`*]*(?:\\d{4}-\\d\\d-\\d\\d: )?[\\s\"'`*]*([^\\s\"'`*]+)")
	// _plain is a labelled value that is no secret: a ticket, "12-character", "SHA256-hashed", a path, a
	// link, 1Password, or what stands for a value in code: ${NAME}, <name>, {{name}}, resp.json().
	_plain = regexp.MustCompile(`^(?:[A-Z]+-\d+$|\d+-char|\w+-(?:hashed|encoded|signed|encrypted)$|~?/|` +
		`\w+://|(?i:1password)|\$\{\w+\}$|<[^>]*>$|\{\{\w+\}\}$|\w+(?:\.\w+)+\((?:\)|$))`)
	// _plainKey is the same for a key alone, as a password may look like it: k8s/staging-db, $NAME.
	_plainKey = regexp.MustCompile(`^(?:[a-z0-9-]+(?:/[a-z0-9-]+)+|\$[A-Z_][A-Z0-9_]*)$`)
	// _zoomCode is the passcode Zoom puts in a meeting's own link, which is of no use without the link.
	// Its few characters end the match at the next link, and a Zoom link inside another site's is no match.
	_zoomCode = regexp.MustCompile(`((?:^|[\s("'<|,])https://(?:[\w-]+\.)*zoom\.us/[\w/.-]*\?(?:[\w.%=+-]*&)*)pwd=[\w.-]+`)
	_digit    = regexp.MustCompile(`\d`)
	_letter   = regexp.MustCompile(`[A-Za-z]`)
	_numeric  = regexp.MustCompile(`^\d+$`)
)

// SecretIn is why text is not saved to memory, "" when it may be: it holds a password or key, and
// memory is plain text that later runs read. A password made of letters alone passes, since
// "password: ask Priya" looks the same; so does one with no ":", "=" or "is" before it.
func SecretIn(text string) string {
	return SecretAdded("", text)
}

// SecretAdded is SecretIn for an edit, also of what is no memory file: only a secret that before
// doesn't hold as often counts. It reads the whole texts, as the label of a new value may stand on a
// line the edit leaves alone.
func SecretAdded(before, after string) string {
	had := secrets(before)
	for _, value := range secrets(after) {
		i := slices.Index(had, value)
		if i < 0 {
			return "Not saved: this looks like a password or key, and memory is plain text. Tell them, and " +
				"suggest a password manager."
		}
		had = slices.Delete(had, i, i+1)
	}
	return ""
}

// secrets are the keys and the labelled passwords and keys in text.
func secrets(text string) []string {
	out := _key.FindAllString(text, -1)
	for _, m := range _labelled.FindAllStringSubmatch(_zoomCode.ReplaceAllString(text, "$1"), -1) {
		password, value := m[1] != "", strings.TrimRight(m[3], ".,;)")
		shortest := 12 // real keys are long, and "token: OAuth2" is a note
		if password {
			shortest = 6
		}
		mixed := _digit.MatchString(value) && _letter.MatchString(value)
		if len(value) >= shortest && !_plain.MatchString(value) &&
			(password || !_plainKey.MatchString(value)) &&
			(mixed || password && _numeric.MatchString(value)) {
			out = append(out, value)
		}
	}
	return out
}
