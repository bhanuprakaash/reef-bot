// Package fakegithub is a fake GitHub for tests: the device sign-in, the token refresh and
// GET /user, which reefd reaches when REEF_GITHUB_URL is the fake's address.
//
//	gh := fakegithub.New(t, fakegithub.Config{})
//	r := start(t, home, fake, "REEF_GITHUB_URL="+gh.URL())
//	…
//	gh.Requests()                                 // every request, in order
//
// POST /login/device/code answers a device code with a one second interval, so a test is fast. The
// first POST /login/oauth/access_token of a device code answers authorization_pending, the next a
// token pair; a refresh_token grant answers a new pair, or bad_refresh_token with
// Config.BadRefresh. Tokens are gho_1, gho_2, … with refresh tokens ghr_1, ghr_2, …; GET /user
// answers login "octocat" for a token the fake issued and 401 for any other.
//
// GitHub's MCP server is not served yet: mux in New is where its endpoint goes.
package fakegithub

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// Login is the owner the fake signs in.
const Login = "octocat"

// Config is what a test chooses.
type Config struct {
	// BadRefresh makes every refresh_token grant fail as GitHub does for a refresh token it no
	// longer accepts.
	BadRefresh bool
}

// Request is one request the fake received.
type Request struct {
	Method string
	Path   string
	Form   url.Values // a POST's form
	Auth   string     // the Authorization header
}

// Server is a running fake GitHub.
type Server struct {
	srv *httptest.Server
	cfg Config

	mu       sync.Mutex
	polls    int // device grant polls so far
	issued   map[string]bool
	requests []Request
}

// New starts a fake GitHub, stopped when the test ends.
func New(t testing.TB, cfg Config) *Server {
	t.Helper()
	s := &Server{cfg: cfg, issued: map[string]bool{}}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /login/device/code", s.deviceCode)
	mux.HandleFunc("POST /login/oauth/access_token", s.accessToken)
	mux.HandleFunc("GET /login/device", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("Enter your code"))
	})
	mux.HandleFunc("GET /user", s.user)
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		s.mu.Lock()
		s.requests = append(s.requests, Request{r.Method, r.URL.Path, r.PostForm, r.Header.Get("Authorization")})
		s.mu.Unlock()
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(s.srv.Close)
	return s
}

// URL is the fake's address, for REEF_GITHUB_URL.
func (s *Server) URL() string { return s.srv.URL }

// Requests returns every request received, in order.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.requests...)
}

func (s *Server) deviceCode(w http.ResponseWriter, _ *http.Request) {
	reply(w, http.StatusOK, map[string]any{
		"device_code": "device-1", "user_code": "WDJB-MJHT", "verification_uri": s.srv.URL + "/login/device",
		"expires_in": 900, "interval": 1,
	})
}

func (s *Server) accessToken(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.PostForm.Get("grant_type") == "refresh_token" {
		if s.cfg.BadRefresh {
			reply(w, http.StatusOK, map[string]any{"error": "bad_refresh_token"})
			return
		}
	} else {
		s.polls++
		if s.polls == 1 {
			reply(w, http.StatusOK, map[string]any{"error": "authorization_pending"})
			return
		}
	}
	n := strconv.Itoa(len(s.issued) + 1)
	s.issued["gho_"+n] = true
	reply(w, http.StatusOK, map[string]any{
		"access_token": "gho_" + n, "refresh_token": "ghr_" + n, "token_type": "bearer",
		"expires_in": 28800, "refresh_token_expires_in": 15811200,
	})
}

func (s *Server) user(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	known := s.issued[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
	s.mu.Unlock()
	if !known {
		reply(w, http.StatusUnauthorized, map[string]any{"message": "Bad credentials"})
		return
	}
	reply(w, http.StatusOK, map[string]any{"login": Login})
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
