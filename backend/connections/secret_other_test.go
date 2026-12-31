//go:build !darwin

package connections

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSecret_writeMakesAnExistingFileOwnerOnly(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Dir(secretPath(GitHub, home)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(secretPath(GitHub, home), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeSecret(GitHub, home, "new"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(secretPath(GitHub, home))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%s after a write: %s", secretPath(GitHub, home), info.Mode())
	if got := info.Mode().String(); got != "-rw-------" {
		t.Fatalf("mode = %s, want -rw-------", got)
	}
	if got, _ := readSecret(GitHub, home); got != "new" {
		t.Fatalf("record = %q, want %q", got, "new")
	}
}
