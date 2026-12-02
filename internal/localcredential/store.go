package localcredential

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

var (
	ErrNotFound    = errors.New("credential not found")
	ErrUnavailable = errors.New("credential backend is unavailable")
	ErrEmptyName   = errors.New("credential name is empty")
	ErrEmptyValue  = errors.New("credential value is empty")
)

// Store reads, writes, and deletes local credentials.
type Store interface {
	Lookup(ctx context.Context, name string) (string, error)
	Set(name, value string) error
	Delete(name string) error
}

// MemoryStore is an in-memory credential store for tests and injection.
type MemoryStore struct {
	mu         sync.Mutex
	values     map[string]string
	backendErr error
}

// NewMemoryStore returns an empty memory store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{values: make(map[string]string)}
}

// FailWith makes every operation return ErrUnavailable.
func (s *MemoryStore) FailWith(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.backendErr = err
}

func (s *MemoryStore) Lookup(ctx context.Context, name string) (string, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return "", err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.available(); err != nil {
		return "", err
	}
	if name == "" {
		return "", ErrEmptyName
	}
	value, ok := s.values[name]
	if !ok {
		return "", fmt.Errorf("%w: %s", ErrNotFound, name)
	}
	return value, nil
}

func (s *MemoryStore) Set(name, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.available(); err != nil {
		return err
	}
	if name == "" {
		return ErrEmptyName
	}
	if value == "" {
		return ErrEmptyValue
	}
	s.values[name] = value
	return nil
}

func (s *MemoryStore) Delete(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.available(); err != nil {
		return err
	}
	if name == "" {
		return ErrEmptyName
	}
	if _, ok := s.values[name]; !ok {
		return fmt.Errorf("%w: %s", ErrNotFound, name)
	}
	delete(s.values, name)
	return nil
}

func (s *MemoryStore) available() error {
	if s.backendErr != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, s.backendErr)
	}
	return nil
}
