//go:build !windows

package localcredential

import (
	"context"
)

type unavailableStore struct{}

// NewSystemStore returns the platform credential backend.
func NewSystemStore() Store {
	return unavailableStore{}
}

func (unavailableStore) Lookup(ctx context.Context, name string) (string, error) {
	return "", ErrUnavailable
}

func (unavailableStore) Set(name, value string) error {
	return ErrUnavailable
}

func (unavailableStore) Delete(name string) error {
	return ErrUnavailable
}
