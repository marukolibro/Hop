//go:build linux

package sysdns

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestRestoreAbsentKeepsTheSystemResolver(t *testing.T) {
	if !RestoreAbsent(Backup{}, "system") {
		t.Fatal("RestoreAbsent(system) = false, want restore of the resolver file")
	}
	if RestoreAbsent(Backup{}, "eth0") {
		t.Fatal("RestoreAbsent(eth0) = true, want a missing link skipped")
	}
}

func TestParseResolvectlDNS(t *testing.T) {
	got := parseResolvectlDNS("Link 2 (eth0): 192.168.1.1 1.1.1.1\n")
	want := []string{"192.168.1.1", "1.1.1.1"}
	if !slices.Equal(got, want) {
		t.Fatalf("parseResolvectlDNS = %v, want %v", got, want)
	}
}

func TestResolvConfBackupKeepsSearchAndOptions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "resolv.conf")
	original := "# corporate resolver\nsearch lan.example\noptions ndots:2\nnameserver 192.168.1.1\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	restoreResolvConfPath(t, path)

	backup := Backup{Services: map[string][]string{"system": {"192.168.1.1"}}}
	if err := FillBackup(context.Background(), &backup); err != nil {
		t.Fatal(err)
	}
	if err := Write(context.Background(), "system", []string{"223.5.5.5"}); err != nil {
		t.Fatal(err)
	}
	taken, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(taken), "nameserver 223.5.5.5") {
		t.Fatalf("takeover resolv.conf = %q", taken)
	}
	if err := Restore(context.Background(), backup, "system"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != original {
		t.Fatalf("restored resolv.conf = %q, want %q", got, original)
	}
}

func TestWriteResolvConfDoesNotFollowStubSymlink(t *testing.T) {
	dir := t.TempDir()
	stub := filepath.Join(dir, "stub-resolv.conf")
	stubBody := "nameserver 127.0.0.53\n"
	if err := os.WriteFile(stub, []byte(stubBody), 0o644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "resolv.conf")
	if err := os.Symlink(stub, path); err != nil {
		t.Fatal(err)
	}
	restoreResolvConfPath(t, path)

	backup := Backup{Services: map[string][]string{"system": {"127.0.0.53"}}}
	if err := FillBackup(context.Background(), &backup); err != nil {
		t.Fatal(err)
	}
	if backup.ResolvConf == nil || backup.ResolvConf.LinkTarget != stub {
		t.Fatalf("FillBackup = %+v, want symlink %q", backup.ResolvConf, stub)
	}
	if err := Write(context.Background(), "system", []string{"223.5.5.5"}); err != nil {
		t.Fatal(err)
	}
	gotStub, err := os.ReadFile(stub)
	if err != nil {
		t.Fatal(err)
	}
	if string(gotStub) != stubBody {
		t.Fatalf("stub resolv.conf = %q, want unchanged", gotStub)
	}
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		t.Fatal("takeover left resolv.conf as a symlink")
	}
	if err := Restore(context.Background(), backup, "system"); err != nil {
		t.Fatal(err)
	}
	target, err := os.Readlink(path)
	if err != nil {
		t.Fatal(err)
	}
	if target != stub {
		t.Fatalf("restored symlink = %q, want %q", target, stub)
	}
}

func TestRestoreRevertsResolvedLinkAndReportsRevertFailure(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "calls")
	script := filepath.Join(dir, "resolvectl")
	body := "#!/bin/sh\n" +
		"echo \"$@\" >> \"" + logPath + "\"\n" +
		"if [ \"$1\" = status ]; then exit 0; fi\n" +
		"if [ \"$1\" = revert ]; then echo revert failed >&2; exit 1; fi\n" +
		"if [ \"$1\" = dns ] && [ \"$#\" -eq 2 ]; then echo \"Link 2 ($2): 192.168.1.1\"; fi\n" +
		"exit 0\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	restoreResolvectl(t, script)

	backup := Backup{Services: map[string][]string{"eth0": {"192.168.1.1"}}}
	err := Restore(context.Background(), backup, "eth0")
	if err == nil {
		t.Fatal("Restore succeeded after resolvectl revert failed")
	}
	if !strings.Contains(err.Error(), "revert") {
		t.Fatalf("Restore error = %v, want a revert failure", err)
	}
}

func TestRestoreRevertsWithoutRoutingDomain(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "calls")
	script := filepath.Join(dir, "resolvectl")
	body := "#!/bin/sh\n" +
		"echo \"$@\" >> \"" + logPath + "\"\n" +
		"if [ \"$1\" = status ]; then exit 0; fi\n" +
		"if [ \"$1\" = dns ] && [ \"$#\" -eq 2 ]; then echo \"Link 2 ($2): 192.168.1.1\"; fi\n" +
		"exit 0\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	restoreResolvectl(t, script)

	backup := Backup{Services: map[string][]string{"eth0": {"192.168.1.1"}}}
	if err := Restore(context.Background(), backup, "eth0"); err != nil {
		t.Fatal(err)
	}
	calls, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	got := string(calls)
	if !strings.Contains(got, "revert eth0") {
		t.Fatalf("restore calls = %q, want revert", got)
	}
	if strings.Contains(got, "domain") {
		t.Fatalf("restore calls = %q, want no routing domain", got)
	}
}

func restoreResolvConfPath(t *testing.T, path string) {
	t.Helper()
	previous := resolvConfPath
	resolvConfPath = path
	t.Cleanup(func() { resolvConfPath = previous })
	previousCmd := resolvectlCommand
	resolvectlCommand = filepath.Join(t.TempDir(), "missing-resolvectl")
	t.Cleanup(func() { resolvectlCommand = previousCmd })
}

func restoreResolvectl(t *testing.T, path string) {
	t.Helper()
	previous := resolvectlCommand
	resolvectlCommand = path
	t.Cleanup(func() { resolvectlCommand = previous })
}
