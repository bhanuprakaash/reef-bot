package connections

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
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

// Gmail is the name of the Gmail connection, which Reef provides through Google's own Gmail MCP
// server: its tools are mcp__gmail__<tool>.
const Gmail = "gmail"

const (
	// The owner fills in Reef's Google OAuth client here; with no client id Gmail is unavailable.
	_googleClientID     = ""
	_googleClientSecret = ""

	_googleKey   = "google"
	_gmailScope  = "https://www.googleapis.com/auth/gmail.readonly"
	_googleScope = _gmailScope + " openid email"
	_googleAuth  = "https://accounts.google.com"
	_googleToken = "https://oauth2.googleapis.com"
	_googleInfo  = "https://openidconnect.googleapis.com"
	_gmailMCP    = "https://gmailmcp.googleapis.com/mcp/v1"
	_gmailPrefix = "mcp__" + Gmail + "__"

	// _googleRefreshBefore is how little life a token may have left before a run refreshes it:
	// Google's last an hour.
	_googleRefreshBefore = 5 * time.Minute
	// _googleSignInWindow is how long a sign-in waits for the owner at Google before it is dropped.
	_googleSignInWindow = 10 * time.Minute
)

// errNoGmailToken is gmailToken finding no token a run may use: signed out, or the sign-in was lost
// because Google rejected the refresh.
var errNoGmailToken = errors.New("no usable Gmail token")

var (
	errInvalidGrant = errors.New("invalid_grant")
	// _gmailReads are the Gmail tools a bot may use. Google's server lists all 30 of its tools and
	// has no header to choose, so Reef hides the 25 it doesn't allow and the gate denies any other.
	_gmailReads = gmailTools("search_threads get_thread get_message list_labels list_drafts")
	// _gmailHidden are Google's other tools, hidden from the model: get_draft and list_filters, which
	// read, and 23 writes.
	_gmailHidden = gmailTools("get_draft list_filters " +
		"apply_sensitive_message_label apply_sensitive_thread_label " +
		"create_draft create_filter create_label forward label_message label_thread mark_message_spam " +
		"mark_thread_spam reply send_message trash_message trash_thread unlabel_message unlabel_thread " +
		"unmark_message_spam unmark_thread_spam untrash_message untrash_thread update_draft " +
		"update_label update_message_labels")
)

func gmailTools(names string) []string {
	tools := strings.Fields(names)
	for i, t := range tools {
		tools[i] = _gmailPrefix + t
	}
	return tools
}

// googleSignIn is a browser sign-in waiting for Google to send the owner back.
type googleSignIn struct {
	state, verifier, redirect, url string
	started                        time.Time
}

// GoogleRecord is what Reef keeps of the owner's Google sign-in, as one entry in the secret store.
// The tokens are empty once Google rejected the refresh; the email stays so the card can say who
// has to sign in again.
type GoogleRecord struct {
	AccessToken      string    `json:"access_token"`
	RefreshToken     string    `json:"refresh_token"`
	ExpiresAt        time.Time `json:"expires_at"`
	RefreshExpiresAt time.Time `json:"refresh_expires_at"`
	Email            string    `json:"email"`
}

// ReadGoogle returns the record kept for home, the zero record when there is none.
func ReadGoogle(home string) (GoogleRecord, error) {
	value, err := readSecret(_googleKey, home)
	if err != nil || value == "" {
		return GoogleRecord{}, err
	}
	var rec GoogleRecord
	if err := json.Unmarshal([]byte(value), &rec); err != nil {
		return GoogleRecord{}, fmt.Errorf("read Google record: %w", err)
	}
	return rec, nil
}

// DeleteGoogle removes the record kept for home.
func DeleteGoogle(home string) error { return deleteSecret(_googleKey, home) }

func writeGoogle(home string, rec GoogleRecord) error {
	b, err := json.Marshal(rec)
	if err != nil {
		return fmt.Errorf("encode Google record: %w", err)
	}
	return writeSecret(_googleKey, home, string(b))
}

// googleClient is Reef's Google OAuth client: REEF_GOOGLE_CLIENT_ID and REEF_GOOGLE_CLIENT_SECRET
// when set, else the build's.
func googleClient() (id, secret string) {
	id, secret = _googleClientID, _googleClientSecret
	if v, ok := os.LookupEnv("REEF_GOOGLE_CLIENT_ID"); ok {
		id = v
	}
	if v, ok := os.LookupEnv("REEF_GOOGLE_CLIENT_SECRET"); ok {
		secret = v
	}
	return id, secret
}

// googleSite is where sign-in pages, tokens and the userinfo check come from: REEF_GOOGLE_URL
// replaces all of Google's hosts, else accounts.google.com, oauth2.googleapis.com and
// openidconnect.googleapis.com.
func googleSite(host string) string {
	if u := os.Getenv("REEF_GOOGLE_URL"); u != "" {
		return strings.TrimRight(u, "/")
	}
	return host
}

// gmailMCPURL is Google's Gmail MCP server: REEF_GMAIL_MCP_URL, else the hosted one.
func gmailMCPURL() string {
	if u := os.Getenv("REEF_GMAIL_MCP_URL"); u != "" {
		return u
	}
	return _gmailMCP
}

// addGmail gives run Google's Gmail server with Reef's read tools. With the token lost the run has
// none and reports Gmail signed out; with a token that couldn't be read or refreshed it has none
// either, and the error is logged.
func (c *Connections) addGmail(ctx context.Context, run *Run) {
	token, err := c.gmailToken(ctx)
	if errors.Is(err, errNoGmailToken) {
		run.SignedOut = append(run.SignedOut, Gmail)
		return
	}
	if err != nil {
		c.log.Warn("Gmail's token not available to a run", "err", err)
		return
	}
	config, _ := json.Marshal(map[string]any{
		"type": "http", "url": gmailMCPURL(), "alwaysLoad": true,
		"headers": map[string]string{"Authorization": "Bearer " + token},
	})
	if run.MCPServers == nil {
		run.MCPServers = map[string]json.RawMessage{}
	}
	run.MCPServers[Gmail] = config
	run.GmailToken = token
	run.Disallowed = append(run.Disallowed, _gmailHidden...)
}

// gmailSentence is the status line for a Gmail tool call, from the real server's input fields.
func gmailSentence(tool string, input json.RawMessage) string {
	var in struct {
		Query string `json:"query"`
	}
	_ = json.Unmarshal(input, &in)
	switch tool {
	case "search_threads":
		if in.Query != "" {
			return `Searching your email for "` + in.Query + `"…`
		}
	case "get_thread", "get_message":
		return "Reading an email…"
	case "list_labels":
		return "Looking at your labels…"
	case "list_drafts":
		return "Checking your drafts…"
	}
	return "Checking your email…"
}

// SignInGmail starts Google's browser sign-in and returns the connection as signing-in, with the
// URL of Google's sign-in page. host is reefd's own address, where Google sends the browser back
// (CompleteGmail); a sign-in already open is replaced.
func (c *Connections) SignInGmail(host string) (api.Connection, error) {
	id, _ := googleClient()
	if id == "" {
		return api.Connection{}, errors.New("this build has no Google client, so Gmail isn't set up")
	}
	s := &googleSignIn{
		state: rand.Text(), verifier: rand.Text() + rand.Text(), redirect: "http://" + host + "/oauth/google",
		started: time.Now(),
	}
	sum := sha256.Sum256([]byte(s.verifier))
	s.url = googleSite(_googleAuth) + "/o/oauth2/v2/auth?" + url.Values{
		"client_id": {id}, "redirect_uri": {s.redirect}, "response_type": {"code"},
		"scope": {_googleScope}, "access_type": {"offline"}, "prompt": {"consent"},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"},
		"state": {s.state},
	}.Encode()
	c.gmMu.Lock()
	defer c.gmMu.Unlock()
	c.gmSigning, c.gmError = s, ""
	return c.gmail(), nil
}

// CompleteGmail finishes the sign-in Google sent the browser back for: state must be the open
// sign-in's, and code is what Google gave, or denied is why it gave none. A sign-in ends here once,
// done or not.
func (c *Connections) CompleteGmail(ctx context.Context, state, code, denied string) error {
	c.gmMu.Lock()
	defer c.gmMu.Unlock()
	s := c.gmSigning
	if s == nil || s.state != state || time.Since(s.started) > _googleSignInWindow {
		return errors.New("this isn't the sign-in Reef is waiting for: start it again in Settings › Connections")
	}
	c.gmSigning = nil
	err := c.exchange(ctx, s, code, denied)
	if err != nil {
		c.gmError = err.Error()
	}
	return err
}

func (c *Connections) exchange(ctx context.Context, s *googleSignIn, code, denied string) error {
	if denied != "" {
		return fmt.Errorf("the sign-in was refused: %s", denied)
	}
	start := time.Now().UTC()
	reply, err := c.googleToken(ctx, url.Values{"grant_type": {"authorization_code"}, "code": {code},
		"code_verifier": {s.verifier}, "redirect_uri": {s.redirect}})
	if err != nil {
		return err
	}
	if !slices.Contains(strings.Fields(reply.Scope), _gmailScope) {
		return errors.New("the sign-in didn't allow Gmail: tick Read your email and sign in again")
	}
	email, err := reply.email()
	if err != nil {
		return err
	}
	rec, err := reply.googleRecord(start, email)
	if err != nil {
		return err
	}
	return writeGoogle(c.home, rec)
}

// SignOutGmail deletes the token. Bots keep their Gmail switch.
func (c *Connections) SignOutGmail() error {
	c.gmMu.Lock()
	defer c.gmMu.Unlock()
	c.gmSigning, c.gmError = nil, ""
	return DeleteGoogle(c.home)
}

// gmailToken returns the token a run gives Google's server. A token with under five minutes left is
// refreshed first, one refresh at a time. errNoGmailToken when there is none to use; Google
// rejecting the refresh token drops the tokens, keeps the email and makes the connection
// needs-auth. A refresh that gets no answer is an error and changes nothing.
func (c *Connections) gmailToken(ctx context.Context) (string, error) {
	c.gmMu.Lock()
	defer c.gmMu.Unlock()
	rec, err := ReadGoogle(c.home)
	if err != nil {
		return "", err
	}
	if rec.AccessToken == "" {
		return "", errNoGmailToken
	}
	if time.Until(rec.ExpiresAt) > _googleRefreshBefore {
		return rec.AccessToken, nil
	}
	start := time.Now().UTC()
	reply, err := c.googleToken(ctx, url.Values{"grant_type": {"refresh_token"},
		"refresh_token": {rec.RefreshToken}})
	if errors.Is(err, errInvalidGrant) {
		if err := writeGoogle(c.home, GoogleRecord{Email: rec.Email}); err != nil {
			return "", err
		}
		return "", errNoGmailToken
	}
	if err != nil {
		return "", err
	}
	next, err := reply.googleRecord(start, rec.Email)
	if err != nil {
		return "", err
	}
	if next.RefreshToken == "" { // Google's refresh reply holds no new refresh token
		next.RefreshToken, next.RefreshExpiresAt = rec.RefreshToken, rec.RefreshExpiresAt
	}
	if err := writeGoogle(c.home, next); err != nil {
		return "", err
	}
	return next.AccessToken, nil
}

// GmailRejected asks Google whether it rejects token, the one a run gave its server, and when it
// does, drops the stored tokens as a rejected refresh does: the email stays and the connection is
// needs-auth. Any other answer, or none, is false and changes nothing.
func (c *Connections) GmailRejected(ctx context.Context, token string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, googleSite(_googleInfo)+"/v1/userinfo", nil)
	if err != nil {
		return false
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := c.http.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		return false
	}
	c.gmMu.Lock()
	defer c.gmMu.Unlock()
	rec, err := ReadGoogle(c.home)
	if err == nil && rec.AccessToken == token {
		err = writeGoogle(c.home, GoogleRecord{Email: rec.Email})
	}
	if err != nil {
		c.log.Warn("Gmail's rejected token not dropped", "err", err)
	}
	return true
}

// gmail is the connection as the owner sees it; gmMu is held.
func (c *Connections) gmail() api.Connection {
	rec, err := ReadGoogle(c.home)
	id, _ := googleClient()
	if c.gmSigning != nil && time.Since(c.gmSigning.started) > _googleSignInWindow {
		c.gmSigning = nil
	}
	conn := api.Connection{Name: Gmail, Login: rec.Email, Error: c.gmError}
	if !rec.RefreshExpiresAt.IsZero() {
		conn.Expires = rec.RefreshExpiresAt.Format(time.RFC3339)
	}
	switch {
	case err != nil:
		conn.Status, conn.Error = api.ConnectionFailed, err.Error()
	case id == "":
		conn.Status = api.ConnectionUnavailable
	case c.gmSigning != nil:
		conn.Status, conn.URL = api.ConnectionSigningIn, c.gmSigning.url
	case rec.AccessToken != "" && (rec.RefreshExpiresAt.IsZero() || time.Now().Before(rec.RefreshExpiresAt)):
		conn.Status = api.ConnectionConnected
	case rec.Email != "":
		conn.Status = api.ConnectionNeedsAuth
	default:
		conn.Status = api.ConnectionMissing
	}
	return conn
}

// googleRecord counts the lifetimes from start, before the request: the token never outlives them.
func (r tokenReply) googleRecord(start time.Time, email string) (GoogleRecord, error) {
	if r.AccessToken == "" {
		return GoogleRecord{}, errors.New("OAuth reply has no access token")
	}
	rec := GoogleRecord{AccessToken: r.AccessToken, RefreshToken: r.RefreshToken, Email: email}
	if r.ExpiresIn > 0 {
		rec.ExpiresAt = start.Add(time.Duration(r.ExpiresIn) * time.Second)
	}
	if r.RefreshExpiresIn > 0 {
		rec.RefreshExpiresAt = start.Add(time.Duration(r.RefreshExpiresIn) * time.Second)
	}
	return rec, nil
}

// email reads the address from the id_token's payload. The token came from Google's token endpoint
// over TLS, so its signature isn't checked.
func (r tokenReply) email() (string, error) {
	parts := strings.Split(r.IDToken, ".")
	if len(parts) != 3 {
		return "", errors.New("the token reply has no id_token")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", fmt.Errorf("decode id_token: %w", err)
	}
	var claims struct {
		Email string `json:"email"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil || claims.Email == "" {
		return "", errors.New("the id_token has no email")
	}
	return claims.Email, nil
}

// googleToken posts form, with Reef's client, to Google's token endpoint. Google answers an error
// with status 400 and a JSON error field.
func (c *Connections) googleToken(ctx context.Context, form url.Values) (tokenReply, error) {
	id, secret := googleClient()
	form.Set("client_id", id)
	form.Set("client_secret", secret)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, googleSite(_googleToken)+"/token",
		strings.NewReader(form.Encode()))
	if err != nil {
		return tokenReply{}, fmt.Errorf("create token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.http.Do(req)
	if err != nil {
		return tokenReply{}, fmt.Errorf("send token request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	var raw json.RawMessage
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return tokenReply{}, fmt.Errorf("token HTTP status %d: decode reply: %w", resp.StatusCode, err)
	}
	var failure struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(raw, &failure) == nil && failure.Error != "" {
		if failure.Error == errInvalidGrant.Error() {
			return tokenReply{}, errInvalidGrant
		}
		return tokenReply{}, fmt.Errorf("OAuth error: %s", failure.Error)
	}
	if resp.StatusCode != http.StatusOK {
		return tokenReply{}, fmt.Errorf("token HTTP status: %d", resp.StatusCode)
	}
	var reply tokenReply
	if err := json.Unmarshal(raw, &reply); err != nil {
		return tokenReply{}, fmt.Errorf("decode token reply: %w", err)
	}
	return reply, nil
}
