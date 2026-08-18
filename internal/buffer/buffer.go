package buffer

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type Store struct {
	Dir string
}

var ErrBadID = errors.New("unusable message id")

func (s Store) dir(messageID string) (string, error) {
	name := clean(messageID)
	if name == "" {
		return "", fmt.Errorf("%w: %q", ErrBadID, messageID)
	}
	return filepath.Join(s.Dir, name), nil
}

func clean(id string) string {
	keep := func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			return r
		case r == '-', r == '_':
			return r
		}
		return -1
	}
	name := strings.Map(keep, id)
	if len(name) > 128 {
		name = name[:128]
	}
	return name
}

func name(index int) string { return fmt.Sprintf("%06d.txt", index) }

func (s Store) Append(messageID string, index int, delta string) error {
	dir, err := s.dir(messageID)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}

	final := filepath.Join(dir, name(index))
	temp, err := os.CreateTemp(dir, ".part-*")
	if err != nil {
		return err
	}
	_, err = temp.WriteString(delta)
	if cerr := temp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(temp.Name())
		return err
	}
	if err := os.Rename(temp.Name(), final); err != nil {
		os.Remove(temp.Name())
		return err
	}
	return nil
}

func (s Store) Read(messageID string, upto int, wait time.Duration) (string, bool, error) {
	dir, err := s.dir(messageID)
	if err != nil {
		return "", false, err
	}

	deadline := time.Now().Add(wait)
	for {
		parts, missing, err := collect(dir, upto)
		if err != nil {
			return "", false, err
		}
		if missing == 0 || !time.Now().Before(deadline) {
			return strings.Join(parts, ""), missing == 0, nil
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func collect(dir string, upto int) ([]string, int, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, upto + 1, err
	}

	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".txt") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	parts := make([]string, 0, len(names))
	for _, n := range names {
		body, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			return nil, upto + 1, err
		}
		parts = append(parts, string(body))
	}
	return parts, upto + 1 - len(names), nil
}

func (s Store) Drop(messageID string) error {
	dir, err := s.dir(messageID)
	if err != nil {
		return err
	}
	return os.RemoveAll(dir)
}

func (s Store) Sweep(olderThan time.Duration) error {
	entries, err := os.ReadDir(s.Dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}

	cutoff := time.Now().Add(-olderThan)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.ModTime().Before(cutoff) {
			continue
		}
		os.RemoveAll(filepath.Join(s.Dir, e.Name()))
	}
	return nil
}
