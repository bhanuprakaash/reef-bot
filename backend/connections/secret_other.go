//go:build !darwin

package connections

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// Without the macOS keychain (tests, Linux) the record is a file under the home.
func secretPath(home string) string { return filepath.Join(home, "secrets", "github.json") }

// readSecret returns GitHub's record, "" when there is none.
func readSecret(home string) (string, error) {
	b, err := os.ReadFile(secretPath(home))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return string(b), err
}

func writeSecret(home, value string) error {
	if err := os.MkdirAll(filepath.Dir(secretPath(home)), 0o700); err != nil {
		return err
	}
	return os.WriteFile(secretPath(home), []byte(value), 0o600)
}

func deleteSecret(home string) error {
	if err := os.Remove(secretPath(home)); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
