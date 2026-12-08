//go:build !darwin

package connections

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// Without the macOS keychain (tests, Linux) the record is a file under the home.
func secretPath(key, home string) string { return filepath.Join(home, "secrets", key+".json") }

// readSecret returns the record kept under key ("github", "google"), "" when there is none.
func readSecret(key, home string) (string, error) {
	b, err := os.ReadFile(secretPath(key, home))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return string(b), err
}

func writeSecret(key, home, value string) error {
	if err := os.MkdirAll(filepath.Dir(secretPath(key, home)), 0o700); err != nil {
		return err
	}
	return os.WriteFile(secretPath(key, home), []byte(value), 0o600)
}

func deleteSecret(key, home string) error {
	if err := os.Remove(secretPath(key, home)); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
