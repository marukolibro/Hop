package service

import (
	"context"
	"encoding/json/v2"
	"errors"
	"strings"
	"testing"

	"hop/internal/model"
)

type fakeMCPTokenStore struct {
	token string
	saves int
}

func (f *fakeMCPTokenStore) Load() (string, bool, error) {
	if f.token == "" {
		return "", false, nil
	}
	return f.token, true, nil
}

func (f *fakeMCPTokenStore) Save(token string) error {
	f.token = token
	f.saves++
	return nil
}

type fakeMCPRunner struct {
	started  bool
	addr     string
	mode     model.MCPMode
	resets   int
	startErr error
}

func (r *fakeMCPRunner) Start(ctx context.Context, addr string, mode model.MCPMode) error {
	_ = ctx
	if r.startErr != nil {
		return r.startErr
	}
	r.started = true
	r.addr = addr
	r.mode = mode
	return nil
}

func (r *fakeMCPRunner) Stop(ctx context.Context) error {
	_ = ctx
	r.started = false
	return nil
}

func (r *fakeMCPRunner) SetMode(mode model.MCPMode) { r.mode = mode }
func (r *fakeMCPRunner) ResetSessions()             { r.resets++ }

func TestMCPServiceLifecycleAndToken(t *testing.T) {
	store := &fakeMCPTokenStore{}
	tokenState := NewMCPTokenState()
	runner := &fakeMCPRunner{}
	svc := NewMCPService(store, tokenState, runner, "127.0.0.1:19096")

	if tokenState.Verify("") || tokenState.Verify("anything") {
		t.Fatal("empty token state must never verify")
	}
	if err := svc.Startup(t.Context(), false, model.MCPModeReadOnly); err != nil {
		t.Fatalf("Startup disabled error: %v", err)
	}
	st := svc.Status()
	if st.Enabled || st.Running || st.Mode != model.MCPModeReadOnly || len(st.Token) != 64 {
		t.Fatalf("unexpected startup status: %+v", st)
	}
	if !tokenState.Verify(st.Token) || tokenState.Verify(st.Token+"x") {
		t.Fatal("token verification mismatch")
	}

	st, err := svc.Apply(t.Context(), true, model.MCPModeReadOnly)
	if err != nil || !st.Enabled || !st.Running || !runner.started {
		t.Fatalf("Apply enable failed: st=%+v err=%v", st, err)
	}

	st, err = svc.Apply(t.Context(), true, model.MCPModeConfigure)
	if err != nil || runner.mode != model.MCPModeConfigure || st.Mode != model.MCPModeConfigure {
		t.Fatalf("Apply mode switch failed: st=%+v runnerMode=%q err=%v", st, runner.mode, err)
	}

	oldToken := st.Token
	st, err = svc.ResetToken(t.Context())
	if err != nil || st.Token == oldToken || runner.resets != 1 {
		t.Fatalf("ResetToken failed: err=%v resets=%d", err, runner.resets)
	}
	if tokenState.Verify(oldToken) || !tokenState.Verify(st.Token) {
		t.Fatal("old token must stop verifying after reset")
	}

	if err := svc.Shutdown(t.Context()); err != nil || runner.started {
		t.Fatalf("Shutdown failed: err=%v started=%v", err, runner.started)
	}

	runner.startErr = errors.New("address already in use")
	if err := svc.Startup(t.Context(), true, model.MCPModeConfigure); err != nil {
		t.Fatalf("Startup with bind error must not fail hard: %v", err)
	}
	if got := svc.Status(); got.Running || !strings.Contains(got.Error, "already in use") {
		t.Fatalf("expected bind error recorded in status, got %+v", got)
	}
}

func TestMCPClientSnippets(t *testing.T) {
	endpoint := "http://127.0.0.1:19095/mcp"
	token := "abc123"
	cmd := MCPClaudeCodeCommand(endpoint, token)
	if !strings.Contains(cmd, endpoint) || !strings.Contains(cmd, "Authorization: Bearer "+token) {
		t.Fatalf("unexpected Claude Code command: %q", cmd)
	}
	snippet := MCPClientConfigJSON(endpoint, token)
	var parsed mcpClientConfig
	if err := json.Unmarshal([]byte(snippet), &parsed); err != nil {
		t.Fatalf("MCPClientConfigJSON invalid JSON (%v): %s", err, snippet)
	}
	hop := parsed.MCPServers["hop"]
	if hop.Type != "http" || hop.URL != endpoint || hop.Headers["Authorization"] != "Bearer "+token {
		t.Fatalf("unexpected parsed MCP config: %+v", hop)
	}
	vscode := MCPVSCodeConfigJSON(endpoint, token)
	var vsParsed vscodeMCPConfig
	if err := json.Unmarshal([]byte(vscode), &vsParsed); err != nil {
		t.Fatalf("MCPVSCodeConfigJSON invalid JSON (%v): %s", err, vscode)
	}
	if vsParsed.Servers["hop"].URL != endpoint || vsParsed.Servers["hop"].Headers["Authorization"] != "Bearer "+token {
		t.Fatalf("unexpected parsed VS Code MCP config: %+v", vsParsed.Servers["hop"])
	}
	toml := MCPCodexConfigTOML(endpoint, token)
	if !strings.Contains(toml, "[mcp_servers.hop]") || !strings.Contains(toml, endpoint) || !strings.Contains(toml, token) {
		t.Fatalf("unexpected Codex TOML: %q", toml)
	}
	zhPrompt := MCPSetupPrompt(endpoint, token, model.MCPModeConfigure, "zh-Hans")
	if !strings.Contains(zhPrompt, endpoint) || !strings.Contains(zhPrompt, token) || !strings.Contains(zhPrompt, "get_overview") {
		t.Fatalf("unexpected zh prompt: %q", zhPrompt)
	}
	enPrompt := MCPSetupPrompt(endpoint, token, model.MCPModeReadOnly, "en")
	if !strings.Contains(enPrompt, endpoint) || !strings.Contains(enPrompt, "read-only") || !strings.Contains(enPrompt, "get_overview") {
		t.Fatalf("unexpected en prompt: %q", enPrompt)
	}
}
