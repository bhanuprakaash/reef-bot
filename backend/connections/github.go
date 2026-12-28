package connections

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"reefbot/api"
)

// GitHub is the name of the GitHub connection, which Reef provides: it signs the owner in and keeps
// the token. A bot's groups of it are named "github:<group id>".
const GitHub = "github"

const (
	// _githubClientID is Reef's public GitHub OAuth app: device flow, no secret.
	_githubClientID = "Ov23li5N8B8tlXHi1Rza"
	_githubScope    = "repo read:org"
	_githubSite     = "https://github.com"
	_githubAPI      = "https://api.github.com"
	_githubMCP      = "https://api.githubcopilot.com/mcp/"

	// _refreshBefore is how little life a token may have left before a run refreshes it.
	_refreshBefore = time.Hour
	// _refreshLimit is how long a refresh may take, whoever waits for it.
	_refreshLimit = 10 * time.Second
	_slowDownBy   = 5 * time.Second
)

// errNoToken is githubToken finding no token a run may use: signed out, or the sign-in was
// lost because GitHub rejected the refresh.
var errNoToken = errors.New("no usable GitHub token")

var (
	errPending       = errors.New("authorization pending")
	errSlowDown      = errors.New("slow down")
	errSignInEnded   = errors.New("sign-in expired or refused")
	errOAuth         = errors.New("OAuth error")
	errRejected      = errors.New("GitHub rejected the token")
	errBadRefresh    = errors.New("bad_refresh_token")
	_githubGroupData = []Group{
		{ID: "code", Name: "Code", Tools: []string{"get_me", "search_repositories", "get_file_contents",
			"search_code", "list_branches", "list_commits", "get_commit"}},
		{ID: "pulls", Name: "Pull requests", Tools: []string{"list_pull_requests", "pull_request_read",
			"search_pull_requests"}},
		{ID: "issues", Name: "Issues", Tools: []string{"list_issues", "issue_read", "search_issues"}},
		{ID: "ci", Name: "CI", Tools: []string{"actions_list", "get_job_logs"}},
	}
)

// Group is a set of GitHub's tools a bot turns on together. A bot with the group on has the group's
// connection name, "github:<ID>", in its connections.
type Group struct {
	ID    string
	Name  string
	Tools []string // GitHub's own tool names
}

// GroupName is what the owner calls the group with the connection name conn: "GitHub CI".
func GroupName(conn string) string {
	for _, g := range _githubGroupData {
		if conn == GitHub+":"+g.ID {
			return "GitHub " + g.Name
		}
	}
	return conn
}

// GitHubOff is the line <known> gets for a bot with GitHub on and some groups off, naming them in
// group order; "" when none is off.
func GitHubOff(names []string) string {
	if !slices.Contains(names, GitHub) {
		return ""
	}
	var off []string
	for _, g := range _githubGroupData {
		if !slices.Contains(names, GitHub+":"+g.ID) {
			off = append(off, g.Name)
		}
	}
	if len(off) == 0 {
		return ""
	}
	return "GitHub: " + strings.Join(off, ", ") + " off for you; the owner turns them on in your Profile."
}

// addGitHub gives run GitHub's server with the tools of the groups among names. GitHub's server
// lists every read tool when it has no X-MCP-Tools, so a bot with no group gets no server. With the
// token lost the run has none and reports GitHub signed out; with a token that couldn't be read or
// refreshed it has none either, and the error is logged.
func (c *Connections) addGitHub(ctx context.Context, names []string, run *Run) {
	var tools []string
	for _, g := range _githubGroupData {
		if slices.Contains(names, GitHub+":"+g.ID) {
			tools = append(tools, g.Tools...)
		}
	}
	if len(tools) == 0 {
		return
	}
	token, err := c.githubToken(ctx)
	if errors.Is(err, errNoToken) {
		run.SignedOut = append(run.SignedOut, GitHub)
		return
	}
	if err != nil {
		c.log.Warn("GitHub's token not available to a run", "err", err)
		return
	}
	config, _ := json.Marshal(map[string]any{
		"type": "http", "url": githubMCPURL() + "readonly",
		"headers": map[string]string{
			"Authorization": "Bearer " + token, "X-MCP-Tools": strings.Join(tools, ","),
		},
	})
	if run.MCPServers == nil {
		run.MCPServers = map[string]json.RawMessage{}
	}
	run.MCPServers[GitHub] = config
	if run.Tokens == nil {
		run.Tokens = map[string]string{}
	}
	run.Tokens[GitHub] = token
	for _, t := range tools {
		run.GitHub = append(run.GitHub, "mcp__"+GitHub+"__"+t)
	}
}

// githubSentence is the status line for a GitHub tool call, from the real server's input fields.
func githubSentence(tool string, input json.RawMessage) string {
	var in struct {
		Owner      string      `json:"owner"`
		Repo       string      `json:"repo"`
		PullNumber json.Number `json:"pullNumber"`
		Query      string      `json:"query"`
	}
	_ = json.Unmarshal(input, &in)
	switch tool {
	case "get_file_contents", "list_branches", "list_commits", "get_commit":
		if in.Owner != "" && in.Repo != "" {
			return "Reading " + in.Owner + "/" + in.Repo + "…"
		}
	case "pull_request_read":
		if in.PullNumber != "" {
			return "Checking PR #" + in.PullNumber.String() + "…"
		}
	case "list_issues", "issue_read":
		return "Looking at issues…"
	case "actions_list", "get_job_logs":
		return "Checking CI…"
	case "search_repositories", "search_code", "search_pull_requests", "search_issues":
		return `Searching GitHub for "` + in.Query + `"…`
	}
	return "Checking GitHub…"
}

// GitHubRecord is what Reef keeps of the owner's GitHub sign-in, as one entry in the secret store.
// The tokens are empty once GitHub rejected the refresh; the login stays so the card can say who
// has to sign in again.
type GitHubRecord struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	ExpiresAt    time.Time `json:"expires_at"`
	Login        string    `json:"login"`
}

// refreshDue is true for a record whose token a run refreshes before using it.
func (r GitHubRecord) refreshDue() bool {
	return r.RefreshToken != "" && time.Until(r.ExpiresAt) <= _refreshBefore
}

// ReadGitHub returns the record kept for home, the zero record when there is none.
func ReadGitHub(home string) (GitHubRecord, error) {
	value, err := readSecret(home)
	if err != nil || value == "" {
		return GitHubRecord{}, err
	}
	var rec GitHubRecord
	if err := json.Unmarshal([]byte(value), &rec); err != nil {
		return GitHubRecord{}, fmt.Errorf("read GitHub record: %w", err)
	}
	return rec, nil
}

// DeleteGitHub removes the record kept for home.
func DeleteGitHub(home string) error { return deleteSecret(home) }

func writeGitHub(home string, rec GitHubRecord) error {
	b, err := json.Marshal(rec)
	if err != nil {
		return fmt.Errorf("encode GitHub record: %w", err)
	}
	return writeSecret(home, string(b))
}

// githubMCPURL is GitHub's MCP server: REEF_GITHUB_MCP_URL, else the hosted one.
func githubMCPURL() string {
	if u := os.Getenv("REEF_GITHUB_MCP_URL"); u != "" {
		return u
	}
	return _githubMCP
}

// githubSite is where the device code and the tokens come from: REEF_GITHUB_URL, else github.com.
func githubSite() string {
	if u := os.Getenv("REEF_GITHUB_URL"); u != "" {
		return strings.TrimRight(u, "/")
	}
	return _githubSite
}

// githubAPI is GitHub's REST API: REEF_GITHUB_URL, else api.github.com.
func githubAPI() string {
	if os.Getenv("REEF_GITHUB_URL") != "" {
		return githubSite()
	}
	return _githubAPI
}

// signing is a device-flow sign-in in progress.
type signing struct {
	code, url string
	cancel    context.CancelFunc
}

// SignInGitHub starts GitHub's device flow and returns the connection as signing-in, with the code
// the owner enters and where. A goroutine polls until the owner approves, the code expires or is
// refused, or Close; a new sign-in or SignOutGitHub stops it.
func (c *Connections) SignInGitHub(ctx context.Context) (api.Connection, error) {
	var dev struct {
		DeviceCode      string `json:"device_code"`
		UserCode        string `json:"user_code"`
		VerificationURI string `json:"verification_uri"`
		Interval        int    `json:"interval"`
		ExpiresIn       int    `json:"expires_in"`
	}
	form := url.Values{"client_id": {_githubClientID}, "scope": {_githubScope}}
	if err := c.oauth(ctx, "/login/device/code", form, &dev); err != nil {
		return api.Connection{}, err
	}
	c.ghMu.Lock()
	defer c.ghMu.Unlock()
	if c.closed {
		return api.Connection{}, errors.New("reef is stopping")
	}
	c.stopSigning()
	pollCtx, cancel := context.WithTimeout(context.Background(), time.Duration(dev.ExpiresIn)*time.Second)
	s := &signing{code: dev.UserCode, url: dev.VerificationURI, cancel: cancel}
	c.signing, c.signInError = s, ""
	c.wg.Go(func() {
		c.poll(pollCtx, s, dev.DeviceCode, time.Duration(dev.Interval)*time.Second)
	})
	return c.github(), nil
}

// SignOutGitHub deletes the token. Bots keep their GitHub switch.
func (c *Connections) SignOutGitHub() error {
	c.ghMu.Lock()
	defer c.ghMu.Unlock()
	c.stopSigning()
	c.signInError = ""
	return DeleteGitHub(c.home)
}

// Close stops the sign-in in progress and a probe in flight, and waits for them and for a token
// refresh in flight, which it lets finish. No sign-in, probe or refresh starts after it.
func (c *Connections) Close() {
	c.ghMu.Lock()
	c.closed = true
	c.stopSigning()
	c.ghMu.Unlock()
	c.stopProbe()
	c.wg.Wait()
}

// githubToken returns the token a run gives GitHub's server. A token with under an hour left is
// refreshed first: refresh tokens are single use, so callers share one refresh, and a caller whose
// ctx ends stops waiting while the refresh goes on. errNoToken when there is none to use; GitHub
// rejecting the refresh token drops the tokens, keeps the login and makes the connection needs-auth.
// A refresh that gets no answer leaves the record alone and gives the token it has while it lasts.
func (c *Connections) githubToken(ctx context.Context) (string, error) {
	c.ghMu.Lock()
	rec, err := ReadGitHub(c.home)
	c.ghMu.Unlock()
	if err != nil {
		return "", err
	}
	if rec.AccessToken == "" {
		return "", errNoToken
	}
	if !rec.refreshDue() {
		return rec.AccessToken, nil
	}
	done := c.refreshes.DoChan(GitHub, func() (any, error) { return c.refreshGitHub(ctx) })
	select {
	case res := <-done:
		token, _ := res.Val.(string)
		return token, res.Err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// refreshGitHub refreshes the stored token, on a context that outlives ctx's cancellation, and
// returns the token to use. It stores the outcome only if the stored refresh token is still the one
// it spent: after Sign out or a new sign-in the stored record is what counts.
func (c *Connections) refreshGitHub(ctx context.Context) (string, error) {
	c.ghMu.Lock()
	if c.closed {
		c.ghMu.Unlock()
		return "", errors.New("reef is stopping")
	}
	c.wg.Add(1)
	defer c.wg.Done()
	rec, err := ReadGitHub(c.home)
	c.ghMu.Unlock()
	if err != nil {
		return "", err
	}
	if rec.AccessToken == "" {
		return "", errNoToken
	}
	if !rec.refreshDue() {
		return rec.AccessToken, nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), _refreshLimit)
	defer cancel()
	start := time.Now().UTC()
	var reply tokenReply
	form := url.Values{"client_id": {_githubClientID}, "grant_type": {"refresh_token"},
		"refresh_token": {rec.RefreshToken}}
	err = c.oauth(ctx, "/login/oauth/access_token", form, &reply)
	var next GitHubRecord
	var failed error
	switch {
	case errors.Is(err, errBadRefresh):
		next = GitHubRecord{Login: rec.Login}
	case err != nil:
		failed = err
	default:
		if next, err = reply.record(start, rec.Login); err != nil {
			return "", err
		}
	}
	c.ghMu.Lock()
	defer c.ghMu.Unlock()
	stored, err := ReadGitHub(c.home)
	if err != nil {
		return "", err
	}
	if stored.RefreshToken != rec.RefreshToken {
		if stored.AccessToken == "" {
			return "", errNoToken
		}
		return stored.AccessToken, nil
	}
	if failed != nil {
		if time.Now().Before(stored.ExpiresAt) {
			c.log.Warn("GitHub's token not refreshed, using the one it has", "err", failed)
			return stored.AccessToken, nil
		}
		return "", failed
	}
	if err := writeGitHub(c.home, next); err != nil {
		return "", err
	}
	if next.AccessToken == "" {
		return "", errNoToken
	}
	return next.AccessToken, nil
}

// GitHubRejected asks GitHub whether it rejects token, the one a run gave its server, and when it
// does, drops the stored tokens as a rejected refresh does: the login stays and the connection is
// needs-auth. Any other answer, or none, is false and changes nothing; so is a rejected token that
// another token has replaced since, as a refresh by another bot does: that sign-in is fine.
func (c *Connections) GitHubRejected(ctx context.Context, token string) bool {
	if _, err := c.githubLogin(ctx, token); !errors.Is(err, errRejected) {
		return false
	}
	c.ghMu.Lock()
	defer c.ghMu.Unlock()
	rec, err := ReadGitHub(c.home)
	if err == nil && rec.AccessToken != token {
		return false
	}
	if err == nil {
		err = writeGitHub(c.home, GitHubRecord{Login: rec.Login})
	}
	if err != nil {
		c.log.Warn("GitHub's rejected token not dropped", "err", err)
	}
	return true
}

// github is the connection as the owner sees it; ghMu is held.
func (c *Connections) github() api.Connection {
	rec, err := ReadGitHub(c.home)
	conn := api.Connection{Name: GitHub, Login: rec.Login, Error: c.signInError}
	switch {
	case err != nil:
		conn.Status, conn.Error = api.ConnectionFailed, err.Error()
	case c.signing != nil:
		conn.Status, conn.Code, conn.URL = api.ConnectionSigningIn, c.signing.code, c.signing.url
	case rec.AccessToken != "":
		conn.Status = api.ConnectionConnected
	case rec.Login != "":
		conn.Status = api.ConnectionNeedsAuth
	default:
		conn.Status = api.ConnectionMissing
	}
	return conn
}

// stopSigning ends the sign-in in progress, if any; ghMu is held.
func (c *Connections) stopSigning() {
	if c.signing != nil {
		c.signing.cancel()
		c.signing = nil
	}
}

// poll asks for the token at GitHub's interval until s ends. It records the outcome unless s was
// replaced or stopped meanwhile.
func (c *Connections) poll(ctx context.Context, s *signing, deviceCode string, interval time.Duration) {
	defer s.cancel()
	form := url.Values{"client_id": {_githubClientID}, "device_code": {deviceCode},
		"grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}}
	for {
		select {
		case <-ctx.Done():
			c.endSignIn(s, GitHubRecord{}, errors.New("the code expired: sign in again"))
			return
		case <-time.After(interval):
		}
		start := time.Now().UTC()
		var reply tokenReply
		err := c.oauth(ctx, "/login/oauth/access_token", form, &reply)
		switch {
		case errors.Is(err, errSlowDown):
			interval += _slowDownBy
		case errors.Is(err, errPending):
		case errors.Is(err, errSignInEnded) || errors.Is(err, errOAuth):
			c.endSignIn(s, GitHubRecord{}, err)
			return
		case err != nil: // GitHub didn't answer: ask again
		default:
			login, err := c.githubLogin(ctx, reply.AccessToken)
			if err != nil {
				c.endSignIn(s, GitHubRecord{}, err)
				return
			}
			rec, err := reply.record(start, login)
			c.endSignIn(s, rec, err)
			return
		}
	}
}

// endSignIn stores rec, or the failure err, as the outcome of s, if s is still the sign-in.
func (c *Connections) endSignIn(s *signing, rec GitHubRecord, err error) {
	c.ghMu.Lock()
	defer c.ghMu.Unlock()
	if c.signing != s {
		return
	}
	c.signing = nil
	if err == nil {
		err = writeGitHub(c.home, rec)
	}
	if err != nil {
		c.signInError = err.Error()
	}
}

// githubLogin asks GitHub who the token belongs to.
func (c *Connections) githubLogin(ctx context.Context, token string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, githubAPI()+"/user", nil)
	if err != nil {
		return "", fmt.Errorf("create GitHub request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("send GitHub request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusUnauthorized {
		return "", errRejected
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GitHub HTTP status: %d", resp.StatusCode)
	}
	var user struct {
		Login string `json:"login"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&user); err != nil || user.Login == "" {
		return "", errors.New("GitHub's reply has no login")
	}
	return user.Login, nil
}

type tokenReply struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
}

// record counts the lifetimes from start, before the request: the token never outlives them.
func (r tokenReply) record(start time.Time, login string) (GitHubRecord, error) {
	if r.AccessToken == "" {
		return GitHubRecord{}, errors.New("OAuth reply has no access token")
	}
	rec := GitHubRecord{AccessToken: r.AccessToken, RefreshToken: r.RefreshToken, Login: login}
	if r.ExpiresIn > 0 {
		rec.ExpiresAt = start.Add(time.Duration(r.ExpiresIn) * time.Second)
	}
	return rec, nil
}

// oauth posts form to GitHub's OAuth path. GitHub answers 200 with an error field, and form-encoded
// unless asked for JSON.
func (c *Connections) oauth(ctx context.Context, path string, form url.Values, result any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, githubSite()+path, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("create OAuth request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("send OAuth request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("OAuth HTTP status: %d", resp.StatusCode)
	}
	var raw json.RawMessage
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return fmt.Errorf("decode OAuth response: %w", err)
	}
	var failure struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(raw, &failure) == nil && failure.Error != "" {
		switch failure.Error {
		case "authorization_pending":
			return errPending
		case "slow_down":
			return fmt.Errorf("%w: %w", errPending, errSlowDown)
		case "bad_refresh_token":
			return errBadRefresh
		case "expired_token", "access_denied":
			return fmt.Errorf("%w: %s", errSignInEnded, failure.Error)
		}
		return fmt.Errorf("%w: %s", errOAuth, failure.Error)
	}
	if err := json.Unmarshal(raw, result); err != nil {
		return fmt.Errorf("decode OAuth response: %w", err)
	}
	return nil
}
