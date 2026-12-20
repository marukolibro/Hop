//go:build linux

package netservice

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseResolvectlLinks(t *testing.T) {
	got := parseResolvectlLinks(`Global:
Link 2 (eth0): 192.168.1.1
Link 3 (lo): 127.0.0.53
`)
	if len(got) != 1 || got[0].Name != "eth0" || len(got[0].DNS) != 1 || got[0].DNS[0] != "192.168.1.1" {
		t.Fatalf("parseResolvectlLinks = %+v", got)
	}
}

func TestLinuxServicesDoesNotFallBackWhenResolvectlFails(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "resolvectl")
	body := "#!/bin/sh\n" +
		"if [ \"$1\" = status ]; then exit 0; fi\n" +
		"echo listing failed >&2\nexit 1\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	previous := resolvectlCommand
	resolvectlCommand = script
	t.Cleanup(func() { resolvectlCommand = previous })

	_, err := linuxServices(context.Background())
	if err == nil {
		t.Fatal("linuxServices fell back after resolvectl dns failed")
	}
	if !strings.Contains(err.Error(), "list resolved links") {
		t.Fatalf("linuxServices error = %v", err)
	}
}

func TestLinuxServicesFallsBackWhenResolvedIsDown(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "resolvectl")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho resolved down >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	previous := resolvectlCommand
	resolvectlCommand = script
	t.Cleanup(func() { resolvectlCommand = previous })

	got, err := linuxServices(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Name != "system" {
		t.Fatalf("linuxServices = %+v, want the system resolver file", got)
	}
}
