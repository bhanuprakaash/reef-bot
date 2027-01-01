package backup

// SetFree makes b see a disk with n bytes free.
func (b *Backups) SetFree(n uint64) {
	b.free = func(string) (uint64, error) { return n, nil }
}
