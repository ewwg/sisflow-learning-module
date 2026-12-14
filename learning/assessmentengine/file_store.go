package assessmentengine

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// FileStore persists each attempt as an atomic JSON document. The application
// can later replace it with a transactional database implementation without
// changing the engine contract.
type FileStore struct {
	Dir string
	mu  sync.Mutex
}

func (s *FileStore) path(id string) string { return filepath.Join(s.Dir, id+".json") }
func (s *FileStore) Create(a Attempt) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.Dir, 0700); err != nil {
		return err
	}
	p := s.path(a.ID)
	if _, err := os.Stat(p); err == nil {
		return fmt.Errorf("attempt %q already exists", a.ID)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return s.write(p, a)
}
func (s *FileStore) Get(id string) (Attempt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := os.ReadFile(s.path(id))
	if errors.Is(err, os.ErrNotExist) {
		return Attempt{}, ErrNotFound
	}
	if err != nil {
		return Attempt{}, err
	}
	var a Attempt
	if err = json.Unmarshal(b, &a); err != nil {
		return Attempt{}, err
	}
	return a, nil
}
func (s *FileStore) Update(a Attempt) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.path(a.ID)
	if _, err := os.Stat(p); errors.Is(err, os.ErrNotExist) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	return s.write(p, a)
}
func (s *FileStore) write(path string, a Attempt) error {
	b, err := json.MarshalIndent(a, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if _, err = f.Write(b); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err = f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err = f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err = os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
