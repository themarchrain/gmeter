//go:build windows

package localcredential

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"
)

func TestSystemStoreRoundTrip(t *testing.T) {
	if os.Getenv("GMETER_NATIVE_SMOKE") == "" {
		t.Skip("set GMETER_NATIVE_SMOKE=1 for the Windows Credential Manager check")
	}
	store := NewSystemStore()
	name := fmt.Sprintf("native-smoke-%d", time.Now().UnixNano())
	value := "Bearer native-smoke-value"
	if err := store.Set(name, value); err != nil {
		t.Fatalf("Set() error = %v", err)
	}
	defer store.Delete(name)
	got, err := store.Lookup(context.Background(), name)
	if err != nil {
		t.Fatalf("Lookup() error = %v", err)
	}
	if got != value {
		t.Fatalf("Lookup() = %q, want %q", got, value)
	}
	if err := store.Delete(name); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if _, err := store.Lookup(context.Background(), name); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Lookup(after delete) error = %v, want ErrNotFound", err)
	}
}
