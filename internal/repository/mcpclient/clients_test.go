package mcpclient

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"hop/internal/model"
)

func TestStoreDetectAndInstallAllClients(t *testing.T) {
	home := t.TempDir()
	cfg := t.TempDir()
	store := NewStore(home, cfg, runtime.GOOS)
	endpoint := "http://127.0.0.1:19095/mcp"
	token := "tok-initial-123"

	// Initially nothing exists.
	for _, info := range store.Detect(endpoint, token) {
		if info.State != model.MCPClientNotInstalled {
			t.Fatalf("client %s initial state = %s, want not_installed", info.ID, info.State)
		}
	}

	// Create client directories and verify available state.
	for _, dir := range []string{
		filepath.Join(home, ".claude"),
		filepath.Join(home, ".cursor"),
		filepath.Join(home, ".codex"),
		filepath.Join(cfg, "Code"),
		filepath.Join(home, ".codeium", "windsurf"),
	} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}
	for _, info := range store.Detect(endpoint, token) {
		if info.State != model.MCPClientAvailable {
			t.Fatalf("client %s available state = %s, want available", info.ID, info.State)
		}
	}

	// Install into every client and verify connected state.
	for _, id := range []string{"claude-code", "cursor", "codex", "vscode", "windsurf"} {
		info, err := store.Install(id, endpoint, token)
		if err != nil {
			t.Fatalf("Install(%s): %v", id, err)
		}
		if info.State != model.MCPClientConnected {
			t.Fatalf("Install(%s) state = %s, want connected", id, info.State)
		}
		if runtime.GOOS != "windows" {
			stat, err := os.Stat(info.ConfigPath)
			if err != nil {
				t.Fatalf("stat %s: %v", info.ConfigPath, err)
			}
			if perm := stat.Mode().Perm(); perm != 0o600 {
				t.Fatalf("client %s perm = %o, want 600", id, perm)
			}
		}
	}
	for _, info := range store.Detect(endpoint, token) {
		if info.State != model.MCPClientConnected {
			t.Fatalf("client %s state after install = %s, want connected", info.ID, info.State)
		}
	}

	// Rotating the token marks every installed client outdated.
	for _, info := range store.Detect(endpoint, "tok-rotated-456") {
		if info.State != model.MCPClientOutdated {
			t.Fatalf("client %s state after token rotation = %s, want outdated", info.ID, info.State)
		}
	}
}

func TestInstallJSONPreservesExistingKeysAndCreatesBackup(t *testing.T) {
	home := t.TempDir()
	cfg := t.TempDir()
	store := NewStore(home, cfg, runtime.GOOS)

	vscodePath := filepath.Join(cfg, "Code", "User", "mcp.json")
	if err := os.MkdirAll(filepath.Dir(vscodePath), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	orig := `{
  "inputs": [{"id": "keep-me"}],
  "servers": {
    "other": {"type": "http", "url": "http://127.0.0.1:9999/mcp"}
  }
}
`
	if err := os.WriteFile(vscodePath, []byte(orig), 0o600); err != nil {
		t.Fatalf("write seed: %v", err)
	}

	if _, err := store.Install("vscode", "http://127.0.0.1:19095/mcp", "secret-1"); err != nil {
		t.Fatalf("Install: %v", err)
	}
	bak, err := os.ReadFile(vscodePath + backupExt)
	if err != nil {
		t.Fatalf("read backup: %v", err)
	}
	if string(bak) != orig {
		t.Fatalf("backup mismatch: got %q, want %q", string(bak), orig)
	}
	raw, err := os.ReadFile(vscodePath)
	if err != nil {
		t.Fatalf("read updated: %v", err)
	}
	var parsed struct {
		Inputs  []map[string]string `json:"inputs"`
		Servers map[string]struct {
			Type    string            `json:"type"`
			URL     string            `json:"url"`
			Headers map[string]string `json:"headers"`
		} `json:"servers"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(parsed.Inputs) != 1 || parsed.Inputs[0]["id"] != "keep-me" {
		t.Fatalf("existing top-level key lost: %+v", parsed.Inputs)
	}
	if parsed.Servers["other"].URL != "http://127.0.0.1:9999/mcp" {
		t.Fatalf("sibling server lost: %+v", parsed.Servers)
	}
	hop := parsed.Servers["hop"]
	if hop.Type != "http" || hop.URL != "http://127.0.0.1:19095/mcp" || hop.Headers["Authorization"] != "Bearer secret-1" {
		t.Fatalf("unexpected hop entry: %+v", hop)
	}
}

func TestInstallCodexTOMLPreservesCommentsAndReplacesCleanly(t *testing.T) {
	home := t.TempDir()
	cfg := t.TempDir()
	store := NewStore(home, cfg, runtime.GOOS)

	codexPath := filepath.Join(home, ".codex", "config.toml")
	if err := os.MkdirAll(filepath.Dir(codexPath), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	orig := `# user comment
model = "o3"

[mcp_servers.other]
url = "http://127.0.0.1:8888/mcp"

[mcp_servers.hop]
url = "http://127.0.0.1:19095/mcp"
http_headers = { Authorization = "Bearer old-token" }

[mcp_servers.hop.http_headers]
Authorization = "Bearer old-token"

[profiles.fast]
model = "mini"
`
	if err := os.WriteFile(codexPath, []byte(orig), 0o600); err != nil {
		t.Fatalf("write seed: %v", err)
	}
	if _, err := store.Install("codex", "http://127.0.0.1:19095/mcp", "new-token"); err != nil {
		t.Fatalf("Install: %v", err)
	}
	raw, err := os.ReadFile(codexPath)
	if err != nil {
		t.Fatalf("read updated: %v", err)
	}
	text := string(raw)
	for _, want := range []string{
		"# user comment",
		`model = "o3"`,
		"[mcp_servers.other]",
		`url = "http://127.0.0.1:8888/mcp"`,
		`http_headers = { Authorization = "Bearer new-token" }`,
		"[profiles.fast]",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("updated TOML missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "old-token") {
		t.Errorf("old token remained in TOML:\n%s", text)
	}
	if strings.Count(text, "[mcp_servers.hop]") != 1 {
		t.Errorf("expected exactly one [mcp_servers.hop] block:\n%s", text)
	}
	if strings.Contains(text, "[mcp_servers.hop.http_headers]") {
		t.Errorf("stale [mcp_servers.hop.http_headers] remained:\n%s", text)
	}
}
