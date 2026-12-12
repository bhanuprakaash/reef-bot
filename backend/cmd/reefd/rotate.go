package main

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync"
)

const (
	_logMax  = 10 << 20
	_logKeep = 3
)

// A failed rotation never fails a write: the engine's stderr copy (io.MultiWriter) would stop with it.
type rotatingLog struct {
	mu   sync.Mutex
	path string
	f    *os.File
	size int64
}

func openLog(path string) (*rotatingLog, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return &rotatingLog{path: path, f: f, size: info.Size()}, nil
}

func (l *rotatingLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.size > 0 && l.size+int64(len(p)) > _logMax {
		l.rotate()
	}
	n, err := l.f.Write(p)
	l.size += int64(n)
	return n, err
}

func (l *rotatingLog) rotate() {
	l.size = 0
	for i := _logKeep; i > 1; i-- {
		_ = os.Rename(fmt.Sprintf("%s.%d", l.path, i-1), fmt.Sprintf("%s.%d", l.path, i))
	}
	renameErr := os.Rename(l.path, l.path+".1")
	f, openErr := os.OpenFile(l.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if openErr == nil {
		_ = l.f.Close()
		l.f = f
	}
	if err := errors.Join(renameErr, openErr); err != nil {
		slog.New(slog.NewTextHandler(l.f, nil)).Warn("rotate log", "err", err)
	}
}

func (l *rotatingLog) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.f.Close()
}
