//go:build darwin

package connections

import (
	"errors"

	"github.com/zalando/go-keyring"
)

const _service = "Reef"

// readSecret returns GitHub's record from the login keychain, "" when there is none. The entry is
// named for the home, so a test or dev home never touches the owner's sign-in.
func readSecret(home string) (string, error) {
	v, err := keyring.Get(_service, "github:"+home)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", nil
	}
	return v, err
}

func writeSecret(home, value string) error {
	return keyring.Set(_service, "github:"+home, value)
}

func deleteSecret(home string) error {
	if err := keyring.Delete(_service, "github:"+home); !errors.Is(err, keyring.ErrNotFound) {
		return err
	}
	return nil
}
