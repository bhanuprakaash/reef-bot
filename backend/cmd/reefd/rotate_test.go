package main

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestRotatingLog(t *testing.T) {
	t.Run("home.11 reefd.log rotates on every write past 10 MB, keeping 3 old files", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "reefd.log")
		l, err := openLog(path)
		if err != nil {
			t.Fatal(err)
		}
		chunk := _logMax * 2 / 5
		var wrote []string
		write := func(letter byte) {
			t.Helper()
			if _, err := l.Write([]byte(strings.Repeat(string(letter), chunk))); err != nil {
				t.Fatal(err)
			}
			wrote = append(wrote, string(letter))
		}
		letters := func(name string) string {
			t.Helper()
			b, err := os.ReadFile(path + name)
			if err != nil {
				t.Fatal(err)
			}
			if len(b)%chunk != 0 {
				t.Errorf("reefd.log%s is %d bytes, want a whole number of %d-byte writes", name, len(b), chunk)
			}
			var got strings.Builder
			for i := 0; i < len(b); i += chunk {
				got.WriteByte(b[i])
			}
			return got.String()
		}
		check := func(name, want string) {
			t.Helper()
			if got := letters(name); got != want {
				t.Errorf("after writing %s: reefd.log%s holds %q, want %q", strings.Join(wrote, ""), name, got, want)
			}
		}

		// Each write of 4 MB is 40% of the limit: the third write since a rotation always crosses it.
		after := map[byte]map[string]string{
			'c': {"": "c", ".1": "ab"},
			'e': {"": "e", ".1": "cd", ".2": "ab"},
			'g': {"": "g", ".1": "ef", ".2": "cd", ".3": "ab"},
			'i': {"": "i", ".1": "gh", ".2": "ef", ".3": "cd"},
		}
		for _, c := range []byte("abcdefghi") {
			write(c)
			for name, want := range after[c] {
				check(name, want)
			}
		}
		if _, err := os.Stat(path + ".4"); !os.IsNotExist(err) {
			t.Errorf("reefd.log.4: %v, want it absent", err)
		}
		if err := l.Close(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("home.11 writes from many goroutines rotate without splitting a write or passing 10 MB", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "reefd.log")
		l, err := openLog(path)
		if err != nil {
			t.Fatal(err)
		}
		const block = 100 << 10
		var wg sync.WaitGroup
		for g := 0; g < 8; g++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				p := []byte(strings.Repeat(string(rune('a'+g)), block))
				for range 60 {
					if _, err := l.Write(p); err != nil {
						t.Error(err)
						return
					}
				}
			}()
		}
		wg.Wait()
		if err := l.Close(); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"", ".1", ".2", ".3"} {
			b, err := os.ReadFile(path + name)
			if err != nil {
				t.Fatal(err)
			}
			if len(b) > _logMax || len(b)%block != 0 {
				t.Errorf("reefd.log%s is %d bytes, want whole %d-byte writes and at most %d", name, len(b), block, _logMax)
			}
			for i := 0; i < len(b); i += block {
				if strings.Trim(string(b[i:i+block]), string(b[i])) != "" {
					t.Fatalf("reefd.log%s: the write at byte %d is mixed with another", name, i)
				}
			}
		}
		if _, err := os.Stat(path + ".4"); !os.IsNotExist(err) {
			t.Errorf("reefd.log.4: %v, want it absent", err)
		}
	})
}
