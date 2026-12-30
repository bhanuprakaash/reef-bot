package jobs

// push.go is what happens to a job that is done: its verified commit goes to the URL taken at start,
// and on GitHub or Azure DevOps it gets a draft pull request, unless its branch has an open one. Reef
// does this from the owner repo; the job never pushes (its sandbox has no GitHub, and its git config
// is not read here).

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"reefbot/store"
)

var (
	_github = regexp.MustCompile(`^(?:https://(?:[^@/]+@)?github\.com/|ssh://git@github\.com/|git@github\.com:)([^/]+/[^/]+?)(?:\.git)?/?$`)
	// _azure are the forms of an Azure DevOps remote, each with the organization, project and repo.
	_azure = []*regexp.Regexp{
		regexp.MustCompile(`^https://(?:[^@/]+@)?dev\.azure\.com/([^/]+)/([^/]+)/_git/([^/]+?)/?$`),
		regexp.MustCompile(`^(?:ssh://)?git@ssh\.dev\.azure\.com[:/]v3/([^/]+)/([^/]+)/([^/]+?)/?$`),
	}
	// _saysBranch and _saysPR match a reply that says what becomes of a job's branch, or that a PR
	// follows. A branch or a PR that is only named says neither.
	_saysBranch = regexp.MustCompile(`(?i)\b(?:pushe[ds]|no remote|stays?\b[^.\n]{0,30}\bbranch|branch\b[^.\n]{0,30}\bstays?)\b`)
	_saysPR     = regexp.MustCompile(`(?i)\b(?:draft (?:pull request|PR)|open(?:s|ed|ing)?\b[^.\n]{0,30}\b(?:pull request|PR)|(?:pull request|PR)\b[^.\n]{0,30}\b(?:opens?|opened|follows?|once|when))\b`)
	// _head finds the branch the remote's HEAD names in `git ls-remote --symref`.
	_head = regexp.MustCompile(`(?m)^ref: refs/heads/(\S+)\tHEAD$`)
)

// push pushes the commit the verifier passed to the job's branch at the URL taken at start, never
// to main and never forced, with the repo's hooks off. The job's PR is then the one findPR finds, also
// one made just before a stop or a restart cut Reef off, else a new draft. outcome is how it went, in
// words for the bot: the PR's URL, or why there is none; pr is the PR's URL, "" when there is none or
// Reef can't tell.
func (r *Runner) push(ctx context.Context, j store.Job, b Brief, end store.JobEnd, sha string) (outcome, pr string) {
	if j.Remote == "" {
		return "not pushed: the repo has no origin remote", ""
	}
	if tip, err := git(ctx, j.Repo, "rev-parse", "refs/heads/"+j.Branch); err != nil || strings.TrimSpace(tip) != sha {
		return fmt.Sprintf("not pushed: %s moved after the verifier checked %s", j.Branch, sha[:12]), ""
	}
	if _, err := git(ctx, j.Repo, "-c", "core.hooksPath=/dev/null", "push", j.Remote, sha+":refs/heads/"+j.Branch); err != nil {
		return "not pushed: " + short(err.Error(), 300), ""
	}
	gh, az := _github.FindStringSubmatch(j.Remote), azure(j.Remote)
	if gh == nil && az == nil {
		return "pushed, no PR (the remote isn't GitHub or Azure DevOps)", ""
	}
	pr, err := findPR(ctx, j, gh, az, sha)
	if err != nil {
		return "pushed, PR not checked: " + short(err.Error(), 300), ""
	}
	why := ""
	if pr == "" {
		if pr, err = draft(ctx, j, b, end, gh, az); err != nil {
			why = "pushed, PR not opened: " + short(err.Error(), 300)
			if pr, err = findPR(ctx, j, gh, az, sha); err != nil { // the PR may be made and only the answer lost
				return why, ""
			}
		}
	}
	// Not left for the job's end, which a stop may skip and which keeps the last run's PR when this one has none.
	if err := r.st.SetJobPR(context.WithoutCancel(ctx), j.ID, pr); err != nil {
		r.broke(err)
		return "", ""
	}
	if pr == "" {
		return why, ""
	}
	return pr, pr
}

// Landings are where the code jobs a run started leave their work, each place once.
type Landings struct{ remotes []string }

func (l *Landings) add(j store.Job) {
	if j.Kind == KindCode && !slices.Contains(l.remotes, j.Remote) {
		l.remotes = append(l.remotes, j.Remote)
	}
}

// Line tells the owner where the work goes when reply leaves it out, as the model often does. "" when
// the run started no code job, or jobs in repos with different remotes.
func (l *Landings) Line(reply string) string {
	if len(l.remotes) != 1 || _saysBranch.MatchString(reply) {
		return ""
	}
	remote := l.remotes[0]
	switch {
	case remote == "" && _saysPR.MatchString(reply): // start's result tells the model of a PR, whatever the repo
		return "No draft PR will open, though: the repo has no remote, so the work stays on its own branch."
	case remote == "":
		return "The work stays on its own branch: the repo has no remote to push it to."
	case !_github.MatchString(remote) && azure(remote) == nil:
		return "Its branch is pushed once the work is checked."
	case _saysPR.MatchString(reply):
		return ""
	}
	return "A draft PR opens once the work is checked."
}

// azure is the organization, project and repo of an Azure DevOps remote, nil for any other.
func azure(remote string) []string {
	for _, re := range _azure {
		if m := re.FindStringSubmatch(remote); m != nil {
			project, err := url.PathUnescape(m[2])
			if err != nil {
				return nil
			}
			return []string{m[1], project, m[3]}
		}
	}
	return nil
}

// findPR is the URL of the PR that holds sha: the open one of the job's branch, or a merged or closed
// one that ended at sha, when a run committed nothing new. "" when there is none. gh and az are as for
// draft.
func findPR(ctx context.Context, j store.Job, gh, az []string, sha string) (string, error) {
	if gh != nil {
		owner, _, _ := strings.Cut(gh[1], "/") // in head, it leaves out the PRs of forks
		out, err := run(ctx, ghAs(ctx, gh[1]), "gh", "api", "--hostname", "github.com",
			"repos/"+gh[1]+"/pulls?state=all&head="+owner+":"+j.Branch,
			"--jq", `.[] | select(.state == "open" or .head.sha == "`+sha+`") | .html_url`)
		first, _, _ := strings.Cut(out, "\n")
		return first, err
	}
	out, err := run(ctx, nil, "az", "repos", "pr", "list",
		"--organization", "https://dev.azure.com/"+az[0], "--project", az[1], "--repository", az[2],
		"--source-branch", j.Branch, "--status", "all", "--query",
		"[?status=='active' || lastMergeSourceCommit.commitId=='"+sha+"'].pullRequestId", "--output", "tsv")
	ids := strings.Fields(out)
	if err != nil || len(ids) == 0 {
		return "", err
	}
	// az[2] is as the remote's URL spells it, so it is escaped already.
	return "https://dev.azure.com/" + az[0] + "/" + url.PathEscape(az[1]) + "/_git/" + az[2] + "/pullrequest/" + ids[0], nil
}

// draft opens the draft PR of the job's branch with gh (gh is the GitHub remote's match, whose
// second item is `owner/repo`) or az (az is the Azure DevOps organization, project and repo) and
// returns its URL. Its title and description are the goal, the verdict and the brief's checks. The
// tests a verifier found stay out: it reads them from files the job can write.
func draft(ctx context.Context, j store.Job, b Brief, end store.JobEnd, gh, az []string) (string, error) {
	base, err := defaultBranch(ctx, j.Repo, j.Remote, b.Ref)
	if err != nil {
		return "", err
	}
	var results []string
	if len(b.Check) > 0 {
		for _, c := range readChecks(end.Checks) {
			results = append(results, c.Command+": "+c.result())
		}
	}
	title := short(b.Goal, 70)
	body := paragraphs("Goal: "+b.Goal, "Verifier verdict: "+end.Verdict, bullets("Checks:", results))
	var out string
	if gh != nil {
		out, err = run(ctx, ghAs(ctx, gh[1]), "gh", "pr", "create", "--draft", "--repo", gh[1],
			"--head="+j.Branch, "--base="+base, "--title="+title, "--body="+body)
	} else {
		out, err = run(ctx, nil, "az", "repos", "pr", "create", "--draft",
			"--organization", "https://dev.azure.com/"+az[0], "--project", az[1], "--repository", az[2],
			"--source-branch", j.Branch, "--target-branch", base, "--title", title, "--description", body,
			"--query", "join('/', [repository.webUrl, 'pullrequest', to_string(pullRequestId)])", "--output", "tsv")
	}
	if err != nil {
		return "", err
	}
	words := strings.Fields(out)
	if len(words) == 0 {
		return "", errors.New("it printed no URL")
	}
	return words[len(words)-1], nil
}

// ghAs is the environment that makes gh act as the owner of the repo (`owner/repo`) when gh has an
// account of that name, else none: gh then acts as its active account. The owner of a repo in an
// organization is not an account.
func ghAs(ctx context.Context, slug string) []string {
	owner, _, _ := strings.Cut(slug, "/")
	token, err := run(ctx, nil, "gh", "auth", "token", "--hostname", "github.com", "--user", owner)
	if token = strings.TrimSpace(token); err != nil || token == "" {
		return nil
	}
	return []string{"GH_TOKEN=" + token}
}

// defaultBranch is the branch a PR for the job goes into: the brief's ref when the remote has it as
// a branch, else the branch the remote's HEAD names.
func defaultBranch(ctx context.Context, repo, remote, ref string) (string, error) {
	if ref != "" {
		out, err := git(ctx, repo, "ls-remote", "--heads", remote, "refs/heads/"+ref)
		if err != nil {
			return "", err
		}
		if strings.TrimSpace(out) != "" {
			return ref, nil
		}
	}
	out, err := git(ctx, repo, "ls-remote", "--symref", remote, "HEAD")
	if err != nil {
		return "", err
	}
	m := _head.FindStringSubmatch(out)
	if m == nil {
		return "", errors.New("the remote doesn't say its default branch")
	}
	return m[1], nil
}
