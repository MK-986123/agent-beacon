package asymptoteobserve

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
)

// ErrSinkPathRequired is returned when a JSONL sink has no output path.
var ErrSinkPathRequired = errors.New("sink path is required")

// ErrSinkFileNotPrivate requires the operator to replace a previously shared destination.
var ErrSinkFileNotPrivate = errors.New("JSONL sink file is not private; replace it with a fresh private file before writing")

// JSONLSink writes sanitized canonical Beacon events to an owner-only local JSONL file.
type JSONLSink struct {
	path string
	mu   sync.Mutex
}

// NewJSONLSink creates a local, non-rotating JSONL sink for canonical
// Beacon events. On POSIX, newly created parents use mode 0700 and private files
// use mode 0600. On Windows, destination files use a protected account-only ACL.
// Previously shared destinations are refused without modifying their contents.
// It performs no network I/O.
func NewJSONLSink(path string) *JSONLSink {
	return &JSONLSink{path: path}
}

func (s *JSONLSink) WriteBatch(ctx context.Context, events []Event) (err error) {
	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
	}
	if s.path == "" {
		return ErrSinkPathRequired
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	f, err := openJSONLSinkFile(s.path)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := f.Close(); cerr != nil {
			if err != nil {
				err = errors.Join(err, cerr)
			} else {
				err = cerr
			}
		}
	}()
	// Tightening a previously shared inode cannot revoke existing readers. Refuse
	// it before writing; the operator can archive it and create a fresh file.
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || (os.PathSeparator == '/' && info.Mode().Perm()&0o077 != 0) {
		return ErrSinkFileNotPrivate
	}
	if os.PathSeparator == '/' {
		if err := f.Chmod(0o600); err != nil {
			return err
		}
	}

	for _, event := range events {
		line, err := json.Marshal(prepareEventForSink(event, DefaultMaxEventBytes))
		if err != nil {
			return err
		}
		line, err = FitEventLine(line, DefaultMaxEventBytes, nil)
		if err != nil {
			return err
		}
		if _, err := f.Write(append(line, '\n')); err != nil {
			return err
		}
	}
	return nil
}

func (s *JSONLSink) Flush(context.Context) error {
	return nil
}

func (s *JSONLSink) Close() error {
	return nil
}
