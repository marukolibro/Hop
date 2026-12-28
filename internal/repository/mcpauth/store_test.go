package mcpauth

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestStoreRoundTrip(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)

	if _, found, err := store.Load(); err != nil || found {
		t.Fatalf("initial Load() = found:%v err:%v, want false, nil", found, err)
	}
	if err := store.Save("   "); err == nil {
		t.Fatal("Save empty token succeeded, want error")
	}

	const want = "0123456789abcdef0123456789abcdef"
	if err := store.Save(want); err != nil {
		t.Fatalf("Save() error: %v", err)
	}
	got, found, err := store.Load()
	if err != nil || !found || got != want {
		t.Fatalf("Load() = %q found:%v err:%v, want %q, true, nil", got, found, err, want)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(dir, tokenFile))
		if err != nil {
			t.Fatalf("Stat() error: %v", err)
		}
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("token file perm = %o, want 0600", perm)
		}
	}

	if err := os.WriteFile(filepath.Join(dir, tokenFile), []byte(" \n "), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Load(); err == nil {
		t.Fatal("Load() on empty file succeeded, want error")
	}
}
