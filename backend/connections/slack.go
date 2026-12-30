package connections

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"reefbot/api"
)

const (
	// _slackClientID is Reef's public Slack app: a sign-in with PKCE, no secret.
	_slackClientID = "4481473092404.13038166131953"
	_slackScope    = "search:read.public search:read.private search:read.mpim search:read.im " +
		"search:read.files search:read.users channels:history groups:history mpim:history im:history " +
		"channels:read groups:read mpim:read im:read users:read users:read.email " +
		"files:read canvases:read lists:read reactions:read emoji:read chat:write"
	_slackSite = "https://slack.com"
	_slackMCP  = "https://mcp.slack.com/mcp"

	// _slackSignInWindow is how long a sign-in waits for the owner at Slack before it is dropped.
	_slackSignInWindow = 10 * time.Minute
	// _slackExchangeLimit is how long Reef's own requests after that may take.
	_slackExchangeLimit = 30 * time.Second
)

// slackSigning is a browser sign-in waiting for Slack to send the owner back.
type slackSigning struct {
	state, verifier, redirect, url string
	started                        time.Time
	spent                          bool // Slack sent the owner back: its state works once
}

// SlackRecord is what Reef keeps of the owner's Slack sign-in, as one entry in the secret store.
// The tokens are empty once Slack rejected them; the team stays so the card can say that the owner
// has to sign in again.
type SlackRecord struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	ExpiresAt    time.Time `json:"expires_at"`
	Team         string    `json:"team"`
}

func (r SlackRecord) tokens() (string, string, time.Time) {
	return r.AccessToken, r.RefreshToken, r.ExpiresAt
}

func (r SlackRecord) lost() SlackRecord { return SlackRecord{Team: r.Team} }

// ReadSlack returns the record kept for home, the zero record when there is none.
func ReadSlack(home string) (SlackRecord, error) {
	value, err := readSecret(Slack, home)
	if err != nil || value == "" {
		return SlackRecord{}, err
	}
	var rec SlackRecord
	if err := json.Unmarshal([]byte(value), &rec); err != nil {
		return SlackRecord{}, fmt.Errorf("read Slack record: %w", err)
	}
	return rec, nil
}

// DeleteSlack removes the record kept for home.
func DeleteSlack(home string) error { return deleteSecret(Slack, home) }

func writeSlack(home string, rec SlackRecord) error {
	b, err := json.Marshal(rec)
	if err != nil {
		return fmt.Errorf("encode Slack record: %w", err)
	}
	return writeSecret(Slack, home, string(b))
}

// slackSite is where the sign-in page, the tokens and auth.test are: REEF_SLACK_URL, else slack.com.
func slackSite() string {
	if u := os.Getenv("REEF_SLACK_URL"); u != "" {
		return strings.TrimRight(u, "/")
	}
	return _slackSite
}

// slackMCPURL is Slack's MCP server: REEF_SLACK_MCP_URL, else the hosted one.
func slackMCPURL() string {
	if u := os.Getenv("REEF_SLACK_MCP_URL"); u != "" {
		return u
	}
	return _slackMCP
}

func slackProvider() provider[SlackRecord] {
	return provider[SlackRecord]{
		name: Slack, label: "Slack", clientID: _slackClientID,
		tokenURL: slackSite() + "/api/oauth.v2.user.access",
		read:     ReadSlack, write: writeSlack,
		next: func(r tokenReply, start time.Time, old SlackRecord) (SlackRecord, error) {
			return r.slackRecord(start, old.Team)
		},
	}
}

func (r tokenReply) slackRecord(start time.Time, team string) (SlackRecord, error) {
	if r.AccessToken == "" {
		return SlackRecord{}, errors.New("OAuth reply has no access token")
	}
	return SlackRecord{AccessToken: r.AccessToken, RefreshToken: r.RefreshToken, ExpiresAt: r.expiry(start), Team: team}, nil
}

// addSlack gives run Slack's server, with its writes hidden. With no sign-in the run has none and
// reports Slack signed out; with a token that couldn't be read or refreshed it has none either, and
// the error is logged.
func (c *Connections) addSlack(ctx context.Context, run *Run) {
	token, err := token(ctx, c, slackProvider())
	if errors.Is(err, errNoToken) {
		run.SignedOut = append(run.SignedOut, Slack)
		return
	}
	if err != nil {
		c.log.Warn("Slack's token not available to a run", "err", err)
		return
	}
	run.add(Slack, token, map[string]any{
		"type": "http", "url": slackMCPURL(),
		"headers": map[string]string{"Authorization": "Bearer " + token},
	})
	run.Disallowed = slices.Clone(_writes)
}

// SignInSlack starts Slack's browser sign-in and returns the connection as signing-in, with the URL
// of Slack's page. host is reefd's own address: Slack sends the browser back to its port on
// localhost (CompleteSlack). A sign-in already open is replaced.
func (c *Connections) SignInSlack(host string) (api.Connection, error) {
	_, port, err := net.SplitHostPort(host)
	if err != nil {
		return api.Connection{}, fmt.Errorf("sign in to Slack: reefd's address: %w", err)
	}
	s := &slackSigning{
		state: rand.Text(), verifier: rand.Text() + rand.Text(),
		redirect: "http://localhost:" + port + "/oauth/slack", started: time.Now(),
	}
	sum := sha256.Sum256([]byte(s.verifier))
	s.url = slackSite() + "/oauth/v2_user/authorize?" + url.Values{
		"client_id": {_slackClientID}, "scope": {_slackScope}, "redirect_uri": {s.redirect},
		"response_type": {"code"}, "state": {s.state}, "code_challenge_method": {"S256"},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])},
	}.Encode()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return api.Connection{}, errors.New("reef is stopping")
	}
	c.slackSigning, c.slackError = s, ""
	return c.slack(), nil
}

// CompleteSlack finishes the sign-in Slack sent the browser back for: state must be the open
// sign-in's, and code is what Slack gave, or denied is why it gave none. A sign-in ends here once,
// done or not; another state leaves it open.
func (c *Connections) CompleteSlack(ctx context.Context, state, code, denied string) error {
	notOpen := errors.New("not the Slack sign-in Reef is waiting for")
	c.mu.Lock()
	s := c.slackSigning
	if s == nil || s.spent || s.state != state || time.Since(s.started) > _slackSignInWindow {
		c.mu.Unlock()
		return notOpen
	}
	s.spent = true
	c.mu.Unlock()

	// The code works once, so the owner closing the tab doesn't cut the exchange.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), _slackExchangeLimit)
	defer cancel()
	rec, err := c.exchangeSlack(ctx, s, code, denied)

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.slackSigning != s { // signed out, or signing in anew, meanwhile
		return notOpen
	}
	c.slackSigning = nil
	if err == nil {
		err = writeSlack(c.home, rec)
	}
	switch {
	case denied == "access_denied":
		c.slackError = "Slack didn't allow the sign-in."
	case err != nil:
		c.log.Warn("Slack sign-in failed", "err", err)
		c.slackError = "Slack's sign-in didn't finish: connect Slack again."
	}
	return err
}

func (c *Connections) exchangeSlack(ctx context.Context, s *slackSigning, code, denied string) (SlackRecord, error) {
	if denied != "" {
		return SlackRecord{}, fmt.Errorf("%w: %q", errSignInEnded, denied)
	}
	start := time.Now().UTC()
	var reply tokenReply
	form := url.Values{"client_id": {_slackClientID}, "grant_type": {"authorization_code"}, "code": {code},
		"code_verifier": {s.verifier}, "redirect_uri": {s.redirect}}
	if err := c.oauth(ctx, slackProvider().tokenURL, form, &reply); err != nil {
		return SlackRecord{}, err
	}
	team, err := c.slackTeam(ctx, reply.AccessToken)
	if err != nil {
		return SlackRecord{}, err
	}
	return reply.slackRecord(start, team)
}

// SignOutSlack deletes the token. Bots keep their Slack switch.
func (c *Connections) SignOutSlack() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.slackSigning, c.slackError = nil, ""
	return DeleteSlack(c.home)
}

// SlackRejected asks Slack whether it rejects token, the one a run gave its server, and when it
// does, drops the stored tokens as a refused refresh does: the team stays and the connection is
// needs-auth. Any other answer, or none, is false and changes nothing; so is a rejected token that
// another token has replaced since.
func (c *Connections) SlackRejected(ctx context.Context, token string) bool {
	if _, err := c.slackTeam(ctx, token); !errors.Is(err, errRejected) {
		return false
	}
	return drop(c, slackProvider(), token)
}

// slackTeam asks Slack which workspace the token is for.
func (c *Connections) slackTeam(ctx context.Context, token string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, slackSite()+"/api/auth.test", nil)
	if err != nil {
		return "", fmt.Errorf("create Slack request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("send Slack request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("auth.test: HTTP status %d", resp.StatusCode)
	}
	var reply struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
		Team  string `json:"team"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&reply); err != nil {
		return "", fmt.Errorf("decode Slack reply: %w", err)
	}
	switch reply.Error {
	case "invalid_auth", "token_revoked", "token_expired":
		return "", fmt.Errorf("auth.test: Slack %w", errRejected)
	}
	if !reply.OK || reply.Team == "" {
		return "", fmt.Errorf("auth.test names no team: %q", reply.Error)
	}
	return reply.Team, nil
}

// slack is the connection as the owner sees it; mu is held.
func (c *Connections) slack() api.Connection {
	if s := c.slackSigning; s != nil && !s.spent && time.Since(s.started) > _slackSignInWindow {
		c.slackSigning = nil
	}
	rec, err := ReadSlack(c.home)
	conn := api.Connection{Name: Slack, Login: rec.Team, Error: c.slackError}
	switch {
	case err != nil:
		conn.Status, conn.Error = api.ConnectionFailed, err.Error()
	case c.slackSigning != nil:
		conn.Status, conn.URL = api.ConnectionSigningIn, c.slackSigning.url
	case rec.AccessToken != "":
		conn.Status = api.ConnectionConnected
	case rec.Team != "":
		conn.Status = api.ConnectionNeedsAuth
	default:
		conn.Status = api.ConnectionMissing
	}
	return conn
}
