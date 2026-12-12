package fakegithub

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
	"time"
)

func postForm(gh *Server, form url.Values) (map[string]any, error) {
	res, err := http.PostForm(gh.URL()+"/login/oauth/access_token", form)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	var got map[string]any
	err = json.NewDecoder(res.Body).Decode(&got)
	return got, err
}

func post(t *testing.T, gh *Server, form url.Values) map[string]any {
	t.Helper()
	got, err := postForm(gh, form)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func refresh(t *testing.T, gh *Server, token string) map[string]any {
	t.Helper()
	return post(t, gh, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {token}})
}

func userStatus(t *testing.T, gh *Server, token string) int {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, gh.URL()+"/user", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	return res.StatusCode
}

// signIn completes the device sign-in: the first poll is pending, the second gets gho_1 and ghr_1.
func signIn(t *testing.T, gh *Server) {
	t.Helper()
	form := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}, "device_code": {"device-1"}}
	if got := post(t, gh, form)["error"]; got != "authorization_pending" {
		t.Fatalf("first poll: %v", got)
	}
	if got := post(t, gh, form)["access_token"]; got != "gho_1" {
		t.Fatalf("second poll: %v", got)
	}
}

func TestRefreshTokenIsSingleUse(t *testing.T) {
	t.Parallel()
	gh := New(t, Config{})
	signIn(t, gh)

	got := refresh(t, gh, "ghr_1")
	if got["access_token"] != "gho_2" || got["refresh_token"] != "ghr_2" {
		t.Fatalf("refresh with ghr_1 answered %v, want gho_2 and ghr_2", got)
	}
	if got := refresh(t, gh, "ghr_1"); got["error"] != "bad_refresh_token" {
		t.Errorf("a second refresh with ghr_1 answered %v, want bad_refresh_token", got)
	}
	if got := refresh(t, gh, "ghr_9"); got["error"] != "bad_refresh_token" {
		t.Errorf("a refresh with a token never issued answered %v, want bad_refresh_token", got)
	}
	if status := userStatus(t, gh, "gho_1"); status != http.StatusUnauthorized {
		t.Errorf("GET /user with the replaced gho_1: %d, want 401", status)
	}
	if status := userStatus(t, gh, "gho_2"); status != http.StatusOK {
		t.Errorf("GET /user with gho_2: %d, want 200", status)
	}
}

func TestHoldRefreshSpendsTheTokenAtOnce(t *testing.T) {
	t.Parallel()
	hold := make(chan struct{})
	gh := New(t, Config{HoldRefresh: hold})
	signIn(t, gh)

	answer := make(chan map[string]any)
	go func() {
		got, err := postForm(gh, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {"ghr_1"}})
		if err != nil {
			t.Error(err)
		}
		answer <- got
	}()
	for deadline := time.Now().Add(5 * time.Second); len(gh.Requests()) < 3; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the refresh never arrived")
		}
	}
	if got := refresh(t, gh, "ghr_1"); got["error"] != "bad_refresh_token" {
		t.Errorf("ghr_1 while its refresh is held answered %v, want bad_refresh_token", got)
	}
	if status := userStatus(t, gh, "gho_1"); status != http.StatusOK {
		t.Errorf("GET /user with gho_1 while the refresh is held: %d, want 200", status)
	}
	select {
	case got := <-answer:
		t.Fatalf("the held refresh answered %v", got)
	default:
	}
	close(hold)
	if got := <-answer; got["access_token"] != "gho_2" {
		t.Errorf("the held refresh answered %v, want gho_2", got)
	}
	if status := userStatus(t, gh, "gho_1"); status != http.StatusUnauthorized {
		t.Errorf("GET /user with the replaced gho_1: %d, want 401", status)
	}
}
