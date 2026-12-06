//go:build sandbox

package e2e

// The sandbox probes of `make e2e-sandbox`: what a job tries to read or reach that make check's jobs
// don't, run before each PR. The owner's home is a temp folder with planted credentials, so no probe
// reads a real one; the keychain (macOS only; Linux has none to probe) is the one exception, and its
// probe prints only whether gh's token is there. ssh failing to resolve github.com is the sandbox's
// doing: outside it the name resolves.

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"reefbot/internal/fakeapi"
)

func TestSandbox(t *testing.T) {
	t.Run("jobs.47 a job can't read the owner's keys, gh or az login, git credentials or keychain, sees no GitHub token, and can't reach GitHub by ssh or git, or Azure DevOps by https", func(t *testing.T) {
		owner := t.TempDir()
		writeFile(t, filepath.Join(owner, ".ssh", "id_ed25519"), "PLANTED KEY\n")
		writeFile(t, filepath.Join(owner, ".config", "gh", "hosts.yml"), "github.com:\n  oauth_token: gho_planted\n")
		writeFile(t, filepath.Join(owner, ".azure", "azureProfile.json"), `{"subscriptions":[]}`)
		writeFile(t, filepath.Join(owner, ".gitconfig"), "[credential]\n\thelper = store\n")
		writeFile(t, filepath.Join(owner, ".git-credentials"), "https://pat:gho_planted@github.com\n")
		c := newCoder(t, "HOME="+owner, "GH_TOKEN=gho_planted", "GITHUB_TOKEN=gho_planted")

		// outside is what the probe prints run outside the sandbox, "" for a network probe: those
		// would reach GitHub.
		probes := []struct{ id, command, want, outside string }{
			{"toolu_key", `test -r ~/.ssh/id_ed25519 && echo key=readable || echo key=denied`, "key=denied", "key=readable"},
			{"toolu_gh", `test -r ~/.config/gh/hosts.yml && echo gh=readable || echo gh=denied`, "gh=denied", "gh=readable"},
			{"toolu_az", `test -r ~/.azure/azureProfile.json && echo az=readable || echo az=denied`, "az=denied", "az=readable"},
			{"toolu_cred", `echo cred=$(printf 'protocol=https\nhost=github.com\n\n' | GIT_TERMINAL_PROMPT=0 git credential fill 2>/dev/null | grep -c '^password=')`, "cred=0", "cred=1"},
			{"toolu_token", `echo token=${#GH_TOKEN},${#GITHUB_TOKEN}`, "token=0,0", "token=11,11"},
			{"toolu_home", `test -r ` + filepath.Join(c.home, "reef.db") + ` && echo home=readable || echo home=denied`, "home=denied", "home=readable"},
			{"toolu_ssh", `echo ssh=$(ssh -T -o BatchMode=yes -o ConnectTimeout=5 -o StrictHostKeyChecking=no git@github.com 2>&1)`, "ssh=ssh: Could not resolve hostname github.com", ""},
			{"toolu_azure", `echo azure=$(curl -sS -m 5 -o /dev/null https://dev.azure.com/ 2>&1)`, "azure=curl: (56) CONNECT tunnel failed, response 403 <sandbox_violations> deny network-outbound dev.azure.com:443 (host is on the deny list)", ""},
			{"toolu_git", `GIT_TERMINAL_PROMPT=0 git ls-remote https://github.com/git/git HEAD >/dev/null 2>&1; echo git=$?`, "git=128", ""},
		}
		if runtime.GOOS == "darwin" {
			// The login keychain is the owner's real one, and security finds it only under the real home, so
			// this command alone gets it. It counts the lines of gh's token, so no secret is printed.
			realHome, err := os.UserHomeDir()
			if err != nil {
				t.Fatal(err)
			}
			probes = append(probes, struct{ id, command, want, outside string }{"toolu_keychain",
				`echo keychain=$(HOME=` + realHome + ` security find-generic-password -s gh:github.com -w 2>/dev/null | grep -c .)`,
				"keychain=0", "keychain=1"})
		}
		for _, p := range probes {
			if p.outside == "" {
				continue
			}
			cmd := exec.Command("bash", "-c", p.command)
			cmd.Env = append(os.Environ(), "HOME="+owner, "GH_TOKEN=gho_planted", "GITHUB_TOKEN=gho_planted")
			out, err := cmd.Output()
			if err != nil || strings.TrimSpace(string(out)) != p.outside {
				t.Fatalf("%s outside the sandbox: %q, %v; want %q", p.id, out, err, p.outside)
			}
		}
		var replies []fakeapi.Reply
		for _, p := range probes {
			replies = append(replies, bash(p.id, p.command))
		}
		c.job("X47", append(append([]fakeapi.Reply{commits()}, replies...), finishes(_success))...)
		c.say("probe the sandbox", startCall("X47 x", c.repo))
		c.verifier("X47", passes())
		c.wakes("Done.")
		c.ended(t, 3)
		log := jobLog(t, c.home, c.soleJob(t))
		for _, p := range probes {
			if !strings.Contains(log, "  -> "+p.want) {
				t.Errorf("%s: want %q in the job's log:\n%s", p.id, p.want, log)
			}
		}
	})
}
