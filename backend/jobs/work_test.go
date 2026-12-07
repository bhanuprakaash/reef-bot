package jobs

import "testing"

func TestReportName(t *testing.T) {
	for question, want := range map[string]string{
		"Fares from BLR to DEL?": "fares-from-blr-to-del.md",
		"What are the cheapest flights from Bengaluru to Delhi in March, and which airline is best?": "what-are-the-cheapest-flights-from-bengaluru-to-delhi-in-mar.md",
		"???": "report.md",
	} {
		if got := reportName(question); got != want {
			t.Errorf("reportName(%q) = %q, want %q", question, got, want)
		}
	}
}
