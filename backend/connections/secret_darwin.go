//go:build darwin

package connections

import (
	"errors"

	"github.com/zalando/go-keyring"
)

const _service = "Reef"

// readSecret returns a connection's record from the login keychain, "" when there is none. The
// entry is named for the connection and the home, so a test or dev home never touches the owner's
// sign-in.
func readSecret(provider, home string) (string, error) {
	v, err := keyring.Get(_service, provider+":"+home)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", nil
	}
	return v, err
}

func writeSecret(provider, home, value string) error {
	return keyring.Set(_service, provider+":"+home, value)
}

func deleteSecret(provider, home string) error {
	if err := keyring.Delete(_service, provider+":"+home); !errors.Is(err, keyring.ErrNotFound) {
		return err
	}
	return nil
}
