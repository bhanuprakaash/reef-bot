//go:build !linux

package backup_test

import "testing"

// bound runs do where file modes hold, as they do for the owner's own user.
func bound(_ *testing.T, do func()) { do() }
