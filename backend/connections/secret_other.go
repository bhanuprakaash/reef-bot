//go:build !darwin

package connections

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// Without the macOS keychain (tests, Linux) a connection's record is a file under the home.
func secretPath(provider, home string) string {
	return filepath.Join(home, "secrets", provider+".json")
}

// readSecret returns a connection's record, "" when there is none.
func readSecret(provider, home string) (string, error) {
	b, err := os.ReadFile(secretPath(provider, home))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return string(b), err
}

func writeSecret(provider, home, value string) error {
	if err := os.MkdirAll(filepath.Dir(secretPath(provider, home)), 0o700); err != nil {
		return err
	}
	// WriteFile's mode applies only when it creates the file, so an older file is narrowed first.
	if err := os.Chmod(secretPath(provider, home), 0o600); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.WriteFile(secretPath(provider, home), []byte(value), 0o600)
}

func deleteSecret(provider, home string) error {
	if err := os.Remove(secretPath(provider, home)); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
