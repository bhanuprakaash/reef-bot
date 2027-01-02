package store

import (
	"context"
	"fmt"
	"os"
)

// CopyTo writes the database as it is at one moment to path, which must not exist. Reads and writes
// go on meanwhile.
func (s *Store) CopyTo(ctx context.Context, path string) error {
	// VACUUM INTO takes an empty file; one it made itself would be 0644.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("create database copy: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("create database copy: %w", err)
	}
	// VACUUM INTO is a consistent copy under WAL; copying the file can miss pages still in the WAL.
	if _, err := s.db.ExecContext(ctx, "VACUUM INTO ?", path); err != nil {
		return fmt.Errorf("copy database: %w", err)
	}
	return nil
}
