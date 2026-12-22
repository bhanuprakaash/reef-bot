package e2e

import (
	"net/http"
	"slices"
	"testing"

	"reefbot/api"
	"reefbot/internal/fakeapi"
)

func TestAvatar(t *testing.T) {
	t.Parallel()

	t.Run("avatar.1 a fresh home gets one of the 12 and a restart keeps it", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		r := start(t, home, fake)
		first := r.avatar(t)
		if !slices.Contains(api.Avatars, first) {
			t.Fatalf("avatar %q is not one of the 12", first)
		}
		r.quit(t)
		if got := start(t, home, fake).avatar(t); got != first {
			t.Fatalf("avatar after the restart %q, want %q", got, first)
		}
	})

	t.Run("bots.37 the sidebar's width is kept when Reef restarts, and one outside its limits is a 400", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		r := start(t, home, fake)
		width := func() int {
			var o api.Owner
			decode(t, r.get(t, "/api/owner"), &o)
			return o.SidebarWidth
		}
		if got := width(); got != 0 {
			t.Errorf("a fresh home's sidebar is %d px, want 0", got)
		}
		for body, want := range map[string]int{`{"width":350}`: http.StatusNoContent,
			`{"width":219}`: http.StatusBadRequest, `{"width":421}`: http.StatusBadRequest} {
			if got := request(t, r.client, http.MethodPut, r.url+"/api/owner/sidebar", body).StatusCode; got != want {
				t.Errorf("PUT %s = %d, want %d", body, got, want)
			}
		}
		r.quit(t)
		r = start(t, home, fake)
		if got := width(); got != 350 {
			t.Errorf("after the restart the sidebar is %d px, want 350", got)
		}
	})

	t.Run("avatar.3 an unknown name is a 400 and changes nothing, a stored unknown value is served as is", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		r := start(t, home, fakeapi.New(t))
		put := func(body string) int {
			return request(t, r.client, http.MethodPut, r.url+"/api/owner/avatar", body).StatusCode
		}
		if got := put(`{"avatar":"moon"}`); got != http.StatusNoContent {
			t.Fatalf("a known name: %d", got)
		}
		for _, body := range []string{`{"avatar":"kraken"}`, `{"avatar":""}`, `{"avatar":"Moon"}`, `{}`} {
			if got := put(body); got != http.StatusBadRequest {
				t.Errorf("%s: %d, want 400", body, got)
			}
		}
		if got := r.avatar(t); got != "moon" {
			t.Errorf("avatar %q after the refused saves, want moon", got)
		}
		if _, err := openDB(t, home).Exec(`UPDATE settings SET value = 'kraken' WHERE key = 'owner_avatar'`); err != nil {
			t.Fatal(err)
		}
		if got := r.avatar(t); got != "kraken" {
			t.Errorf("a stored unknown avatar is served as %q, want kraken", got)
		}
	})
}
