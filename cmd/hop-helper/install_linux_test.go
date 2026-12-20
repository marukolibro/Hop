//go:build linux

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCopyPlainFileRefusesASymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "secret")
	if err := os.WriteFile(target, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "core")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "installed")
	if err := copyPlainFile(link, dst, 0o755, 1024); err == nil {
		t.Fatal("copyPlainFile followed a symlink")
	}
	if _, err := os.Stat(dst); err == nil {
		t.Fatal("copyPlainFile wrote a destination from a symlink")
	}
}

func TestCopyPlainFileRefusesAnOversizedFile(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "core")
	if err := os.WriteFile(src, []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := copyPlainFile(src, filepath.Join(dir, "installed"), 0o755, 4); err == nil {
		t.Fatal("copyPlainFile copied a file over the size limit")
	}
}

func TestCopyPlainFileCopiesARegularFile(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "core")
	if err := os.WriteFile(src, []byte("mihomo"), 0o644); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "installed")
	if err := copyPlainFile(src, dst, 0o755, 1024); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "mihomo" {
		t.Fatalf("installed = %q, want mihomo", got)
	}
}
