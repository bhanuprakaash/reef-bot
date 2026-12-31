package connections

// What Slack's and GitHub's sign-ins share: the token request, and the refresh of a stored token.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	// _refreshBefore is how little life a token may have left before a run refreshes it.
	_refreshBefore = time.Hour
	// _refreshLimit is how long a refresh may take, whoever waits for it.
	_refreshLimit = 10 * time.Second
)

// errNoToken is a connection with no token a run may use: signed out, or the sign-in was lost
// because its refresh token was refused.
var errNoToken = errors.New("no usable token")

var (
	errPending     = errors.New("authorization pending")
	errSlowDown    = errors.New("slow down")
	errSignInEnded = errors.New("sign-in expired or refused")
	errOAuth       = errors.New("OAuth error")
	errRejected    = errors.New("rejected the token")
	errBadRefresh  = errors.New("bad_refresh_token")
)

// record is a stored sign-in, as the refresh reads it.
type record[R any] interface {
	comparable
	tokens() (access, refresh string, expires time.Time)
	// lost is the record without its tokens: who signed in stays.
	lost() R
}

// provider is what the refresh needs of one connection's sign-in.
type provider[R record[R]] struct {
	name, label string // the connection's name, and as a sentence writes it
	tokenURL    string
	clientID    func(rec R) string
	read        func(home string) (R, error)
	write       func(home string, rec R) error
	next        func(reply tokenReply, start time.Time, old R) (R, error)
}

func refreshDue[R record[R]](rec R) bool {
	_, refresh, expires := rec.tokens()
	return refresh != "" && time.Until(expires) <= _refreshBefore
}

// token returns the token a run gives the connection's server. A token with under an hour left is
// refreshed first: refresh tokens are single use, so callers share one refresh, and a caller whose
// ctx ends stops waiting while the refresh goes on. errNoToken when there is none to use; a refused
// refresh token drops the tokens, keeps who signed in and makes the connection needs-auth.
// A refresh that gets no answer leaves the record alone and gives the token it has while it lasts.
func token[R record[R]](ctx context.Context, c *Connections, p provider[R]) (string, error) {
	c.mu.Lock()
	rec, err := p.read(c.home)
	c.mu.Unlock()
	if err != nil {
		return "", err
	}
	access, _, _ := rec.tokens()
	if access == "" {
		return "", errNoToken
	}
	if !refreshDue(rec) {
		return access, nil
	}
	done := c.refreshes.DoChan(p.name, func() (any, error) { return refresh(ctx, c, p) })
	select {
	case res := <-done:
		token, _ := res.Val.(string)
		return token, res.Err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// refresh refreshes the stored token, on a context that outlives ctx's cancellation, and returns
// the token to use. It stores the outcome only if the stored refresh token is still the one it
// spent: after Sign out or a new sign-in the stored record is what counts.
func refresh[R record[R]](ctx context.Context, c *Connections, p provider[R]) (string, error) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return "", errors.New("reef is stopping")
	}
	c.wg.Add(1)
	defer c.wg.Done()
	rec, err := p.read(c.home)
	c.mu.Unlock()
	if err != nil {
		return "", err
	}
	access, spent, _ := rec.tokens()
	if access == "" {
		return "", errNoToken
	}
	if !refreshDue(rec) {
		return access, nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), _refreshLimit)
	defer cancel()
	start := time.Now().UTC()
	var reply tokenReply
	form := url.Values{"client_id": {p.clientID(rec)}, "grant_type": {"refresh_token"}, "refresh_token": {spent}}
	err = c.oauth(ctx, p.tokenURL, form, &reply)
	var next R
	var failed error
	switch {
	case errors.Is(err, errBadRefresh):
		next = rec.lost()
	case err != nil:
		failed = err
	default:
		if next, err = p.next(reply, start, rec); err != nil {
			return "", err
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	stored, err := p.read(c.home)
	if err != nil {
		return "", err
	}
	access, latest, expires := stored.tokens()
	if latest != spent {
		if access == "" {
			return "", errNoToken
		}
		return access, nil
	}
	if failed != nil {
		if time.Now().Before(expires) {
			c.log.Warn(p.label+"'s token not refreshed, using the one it has", "err", failed)
			return access, nil
		}
		return "", failed
	}
	if err := p.write(c.home, next); err != nil {
		return "", err
	}
	if access, _, _ = next.tokens(); access == "" {
		return "", errNoToken
	}
	return access, nil
}

// drop drops the stored tokens of a connection that rejected token, as a refused refresh does, and
// is true, also when another run's drop came first. It is false, and changes nothing, when another
// token has replaced that one since, as a refresh by another bot does, or the owner signed out.
func drop[R record[R]](c *Connections, p provider[R], token string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	rec, err := p.read(c.home)
	if access, _, _ := rec.tokens(); err == nil && access != token {
		var none R
		return access == "" && rec != none
	}
	if err == nil {
		err = p.write(c.home, rec.lost())
	}
	if err != nil {
		c.log.Warn(p.label+"'s rejected token not dropped", "err", err)
	}
	return true
}

type tokenReply struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
}

// expiry counts the token's life from start, before the request: the token never outlives it. Zero
// when the reply gives none.
func (r tokenReply) expiry(start time.Time) time.Time {
	if r.ExpiresIn <= 0 {
		return time.Time{}
	}
	return start.Add(time.Duration(r.ExpiresIn) * time.Second)
}

// oauth posts form to an OAuth URL. GitHub and Slack answer 200 with an error field, and GitHub
// answers form-encoded unless asked for JSON.
func (c *Connections) oauth(ctx context.Context, endpoint string, form url.Values, result any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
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
		case "bad_refresh_token", "invalid_refresh_token", "token_revoked", "token_expired", "invalid_client_id":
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
