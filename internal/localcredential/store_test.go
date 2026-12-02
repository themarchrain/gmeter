package localcredential

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"testing"
)

func TestMemoryStoreReadWriteDelete(t *testing.T) {
	store := NewMemoryStore()
	ctx := context.Background()

	if _, err := store.Lookup(ctx, "api-token"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Lookup(missing) error = %v, want ErrNotFound", err)
	}
	if err := store.Set("api-token", "Bearer secret-value"); err != nil {
		t.Fatalf("Set() error = %v", err)
	}
	value, err := store.Lookup(ctx, "api-token")
	if err != nil {
		t.Fatalf("Lookup() error = %v", err)
	}
	if value != "Bearer secret-value" {
		t.Errorf("Lookup() = %q, want the stored value", value)
	}
	if err := store.Delete("api-token"); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if _, err := store.Lookup(ctx, "api-token"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Lookup() after Delete error = %v, want ErrNotFound", err)
	}
	if err := store.Delete("api-token"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete(missing) error = %v, want ErrNotFound", err)
	}
}

func TestMemoryStoreRejectsEmptyNameAndValue(t *testing.T) {
	store := NewMemoryStore()
	if err := store.Set("", "value"); !errors.Is(err, ErrEmptyName) {
		t.Fatalf("Set(empty name) error = %v, want ErrEmptyName", err)
	}
	if err := store.Set("name", ""); !errors.Is(err, ErrEmptyValue) {
		t.Fatalf("Set(empty value) error = %v, want ErrEmptyValue", err)
	}
	if _, err := store.Lookup(context.Background(), ""); !errors.Is(err, ErrEmptyName) {
		t.Fatalf("Lookup(empty name) error = %v, want ErrEmptyName", err)
	}
}

func TestMemoryStoreBackendUnavailable(t *testing.T) {
	store := NewMemoryStore()
	if err := store.Set("api-token", "Bearer secret-value"); err != nil {
		t.Fatalf("Set() error = %v", err)
	}
	store.FailWith(errors.New("backend is offline"))

	if _, err := store.Lookup(context.Background(), "api-token"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Lookup() error = %v, want ErrUnavailable", err)
	} else if strings.Contains(err.Error(), "secret-value") {
		t.Error("Lookup() error exposed the stored value")
	}
	if err := store.Set("other", "value"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Set() error = %v, want ErrUnavailable", err)
	}
	if err := store.Delete("api-token"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Delete() error = %v, want ErrUnavailable", err)
	}
}

func TestSystemStoreUnavailableOutsideWindows(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows system credentials are verified on a real machine")
	}
	store := NewSystemStore()
	if store == nil {
		t.Fatal("NewSystemStore() = nil")
	}
	if _, err := store.Lookup(context.Background(), "gmeter-test"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Lookup() error = %v, want ErrUnavailable", err)
	}
}
