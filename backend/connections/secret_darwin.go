//go:build darwin

package connections

import (
	"errors"

	"github.com/zalando/go-keyring"
)

const _service = "Reef"

// readSecret returns the record kept under key ("github", "google") from the login keychain, "" when
// there is none. The entry is named for the home, so a test or dev home never touches the owner's
// sign-in.
func readSecret(key, home string) (string, error) {
	v, err := keyring.Get(_service, key+":"+home)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", nil
	}
	return v, err
}

func writeSecret(key, home, value string) error {
	return keyring.Set(_service, key+":"+home, value)
}

func deleteSecret(key, home string) error {
	if err := keyring.Delete(_service, key+":"+home); !errors.Is(err, keyring.ErrNotFound) {
		return err
	}
	return nil
}
