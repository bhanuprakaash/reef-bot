package jobs

import "testing"

func TestMasked(t *testing.T) {
	for cmd, want := range map[string]bool{
		"npm test":                                false,
		"npm test 2>&1":                           false,
		"npm test &> out.txt":                     false,
		"cd web && npm test":                      false,
		`go test -run 'TestA|TestB' ./...`:        false,
		`pytest -k "a; b"`:                        false,
		`grep -c a\|b x`:                          false,
		"go test $(go list ./... | grep -v /gen)": false,
		"npm test 2>&1 | tail -40":                true,
		"pytest || true":                          true,
		"npm test; echo $?":                       true,
		"npm test & wait":                         true,
		"npm test &":                              true,
	} {
		t.Run(cmd, func(t *testing.T) {
			if got := _masked.MatchString(_quoted.ReplaceAllString(cmd, "")); got != want {
				t.Errorf("masked = %v, want %v", got, want)
			}
		})
	}
}
