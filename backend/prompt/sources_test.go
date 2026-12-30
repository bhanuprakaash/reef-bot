package prompt

import (
	"strings"
	"testing"

	"reefbot/api"
	"reefbot/store"
)

func TestUnusable(t *testing.T) {
	t.Parallel()
	const (
		head   = "\nYou can't use these now. Set no routine or follow-up that needs one, and bring one up only when Sam asks for something that needs it; to an answer you have without it, don't add that you couldn't check it:"
		coding = "\n- Coding (repo jobs): off; turn on in this bot's Profile"
		web    = "\n- Web: off; turn on in this bot's Profile"
	)
	all := []string{"slack", "github", "github:code", "github:pulls", "github:issues", "github:ci"}
	some := []string{"slack", "github", "github:code", "github:issues"}
	signedIn := map[string]string{"slack": api.ConnectionConnected, "github": api.ConnectionConnected}
	tests := []struct {
		name   string
		conns  []string
		coding string
		web    bool
		status map[string]string
		want   string
	}{
		{"all usable", all, api.CodingCode, true, signedIn, ""},
		{"all off", nil, api.CodingOff, false, signedIn, head +
			"\n- Slack: off; turn on in this bot's Profile\n- GitHub: off; turn on in this bot's Profile" + coding + web},
		{"off and signed out", nil, api.CodingCode, true,
			map[string]string{"slack": api.ConnectionNeedsAuth, "github": api.ConnectionMissing}, head +
				"\n- Slack: off, signed out; sign in under Settings › Connections, then turn on in this bot's Profile" +
				"\n- GitHub: off, signed out; sign in under Settings › Connections, then turn on in this bot's Profile"},
		{"on and signed out", all, api.CodingCode, true,
			map[string]string{"slack": api.ConnectionMissing, "github": api.ConnectionNeedsAuth}, head +
				"\n- Slack: signed out; sign in under Settings › Connections\n- GitHub: signed out; sign in under Settings › Connections"},
		{"some GitHub groups off", some, api.CodingCode, true, signedIn, head +
			"\n- GitHub pull requests, CI: off; turn on the one needed in this bot's Profile (GitHub code, issues: on, use it)"},
		{"some GitHub groups off, signing in", some, api.CodingCode, true,
			map[string]string{"github": api.ConnectionSigningIn}, head +
				"\n- GitHub: sign-in in progress (pull requests, CI also off); finish it under Settings › Connections, then turn those on in this bot's Profile"},
		{"groups kept with GitHub off", all[2:], api.CodingCode, true, signedIn, head +
			"\n- Slack: off; turn on in this bot's Profile\n- GitHub: off; turn on in this bot's Profile"},
		{"explore only", all, api.CodingExplore, true, signedIn, head +
			"\n- Coding (repo edits): off; switch Coding to Code and explore in this bot's Profile"},
		{"Slack's sign-in can't be read", all, api.CodingCode, true, map[string]string{"slack": api.ConnectionFailed}, head +
			"\n- Slack: couldn't be checked; check again under Settings › Connections"},
	}
	for _, tt := range tests {
		t.Run("bots.43 "+tt.name, func(t *testing.T) {
			t.Parallel()
			got := Unusable(store.Claim{Owner: "Sam", Connections: tt.conns, Coding: tt.coding, Web: tt.web}, tt.status)
			if got != tt.want {
				t.Errorf("got:%s\nwant:%s", got, tt.want)
			}
		})
	}
	if setup := capabilities(store.Claim{}); strings.Count(setup, "Not connected yet") != len(Needs()) {
		t.Errorf("setup lists:\n%s\nwant every one of %v as not connected", setup, Needs())
	}
}
