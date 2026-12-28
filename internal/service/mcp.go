package service

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"log/slog"
	"slices"
	"sync"

	"hop/internal/model"
)

const mcpTokenBytes = 32

// MCPTokenState holds the active MCP bearer token for constant-time checks
// shared between MCPService and the HTTP server middleware.
type MCPTokenState struct {
	mu    sync.RWMutex
	token string
}

// NewMCPTokenState returns an empty token state.
func NewMCPTokenState() *MCPTokenState { return &MCPTokenState{} }

// Get returns the current token, "" before initialized.
func (s *MCPTokenState) Get() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.token
}

// Set replaces the active token.
func (s *MCPTokenState) Set(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.token = token
}

// Verify compares candidate against the active token in constant time.
func (s *MCPTokenState) Verify(candidate string) bool {
	s.mu.RLock()
	current := s.token
	s.mu.RUnlock()
	if current == "" || len(candidate) != len(current) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(candidate), []byte(current)) == 1
}

// MCPTokenStore persists the MCP bearer token on disk with owner-only access.
type MCPTokenStore interface {
	Load() (string, bool, error)
	Save(token string) error
}

// MCPServerRunner manages the lifecycle and mode of the embedded MCP HTTP server.
type MCPServerRunner interface {
	Start(ctx context.Context, addr string, mode model.MCPMode) error
	Stop(ctx context.Context) error
	SetMode(mode model.MCPMode)
	ResetSessions()
}

// MCPService coordinates the local MCP server's token, lifecycle, and mode.
type MCPService struct {
	mu      sync.Mutex
	store   MCPTokenStore
	token   *MCPTokenState
	runner  MCPServerRunner
	addr    string
	baseCtx context.Context
	enabled bool
	running bool
	mode    model.MCPMode
	lastErr string
}

// NewMCPService returns a service managing Hop's embedded MCP server at addr.
func NewMCPService(store MCPTokenStore, token *MCPTokenState, runner MCPServerRunner, addr string) *MCPService {
	return &MCPService{
		store:  store,
		token:  token,
		runner: runner,
		addr:   addr,
		mode:   model.MCPModeConfigure,
	}
}

// Startup loads or generates the bearer token and starts the MCP server if
// enabled. A port bind failure is recorded in Status().Error rather than
// aborting Hop's startup.
func (s *MCPService) Startup(ctx context.Context, enabled bool, mode model.MCPMode) error {
	if mode == "" {
		mode = model.MCPModeConfigure
	}
	if !slices.Contains(MCPModes, mode) {
		return fmt.Errorf("unsupported MCP mode %q", mode)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.baseCtx = ctx
	s.enabled = enabled
	s.mode = mode
	if err := s.ensureTokenLocked(); err != nil {
		return err
	}
	if !enabled {
		return nil
	}
	if err := s.runner.Start(ctx, s.addr, mode); err != nil {
		s.running = false
		s.lastErr = err.Error()
		slog.Warn("could not start local MCP server", "addr", s.addr, "error", err)
		return nil
	}
	s.running = true
	s.lastErr = ""
	slog.Info("local MCP server listening", "endpoint", s.endpoint(), "mode", mode)
	return nil
}

// Status returns the current MCP server state for the settings page.
func (s *MCPService) Status() model.MCPStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.statusLocked()
}

func (s *MCPService) statusLocked() model.MCPStatus {
	return model.MCPStatus{
		Enabled:  s.enabled,
		Running:  s.running,
		Mode:     s.mode,
		Endpoint: s.endpoint(),
		Token:    s.token.Get(),
		Error:    s.lastErr,
	}
}

func (s *MCPService) endpoint() string {
	return "http://" + s.addr + "/mcp"
}

// Apply updates whether the MCP server runs and its active permission mode.
func (s *MCPService) Apply(ctx context.Context, enabled bool, mode model.MCPMode) (model.MCPStatus, error) {
	if mode == "" {
		mode = model.MCPModeConfigure
	}
	if !slices.Contains(MCPModes, mode) {
		return model.MCPStatus{}, fmt.Errorf("unsupported MCP mode %q", mode)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureTokenLocked(); err != nil {
		return s.statusLocked(), err
	}
	if !enabled {
		if s.running {
			if err := s.runner.Stop(ctx); err != nil {
				s.lastErr = err.Error()
				return s.statusLocked(), err
			}
		}
		s.enabled = false
		s.running = false
		s.mode = mode
		s.lastErr = ""
		slog.Info("local MCP server stopped")
		return s.statusLocked(), nil
	}

	if s.running {
		if s.mode != mode {
			s.runner.SetMode(mode)
			s.mode = mode
			slog.Info("local MCP server mode updated", "mode", mode)
		}
		s.enabled = true
		s.lastErr = ""
		return s.statusLocked(), nil
	}

	runCtx := s.baseCtx
	if runCtx == nil {
		runCtx = ctx
	}
	if err := s.runner.Start(runCtx, s.addr, mode); err != nil {
		s.enabled = false
		s.running = false
		s.lastErr = err.Error()
		return s.statusLocked(), err
	}
	s.enabled = true
	s.running = true
	s.mode = mode
	s.lastErr = ""
	slog.Info("local MCP server listening", "endpoint", s.endpoint(), "mode", mode)
	return s.statusLocked(), nil
}

// ResetToken rotates the bearer token, persists it, and drops existing MCP
// sessions so callers using the previous token are disconnected immediately.
func (s *MCPService) ResetToken(ctx context.Context) (model.MCPStatus, error) {
	_ = ctx
	s.mu.Lock()
	defer s.mu.Unlock()
	token, err := generateMCPToken()
	if err != nil {
		return s.statusLocked(), err
	}
	if err := s.store.Save(token); err != nil {
		return s.statusLocked(), err
	}
	s.token.Set(token)
	if s.runner != nil {
		s.runner.ResetSessions()
	}
	slog.Info("local MCP bearer token rotated")
	return s.statusLocked(), nil
}

// Shutdown stops the MCP server if running.
func (s *MCPService) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.running {
		return nil
	}
	err := s.runner.Stop(ctx)
	s.running = false
	return err
}

func (s *MCPService) ensureTokenLocked() error {
	if s.token.Get() != "" {
		return nil
	}
	loaded, found, err := s.store.Load()
	if err != nil {
		return err
	}
	if found {
		s.token.Set(loaded)
		return nil
	}
	generated, err := generateMCPToken()
	if err != nil {
		return err
	}
	if err := s.store.Save(generated); err != nil {
		return err
	}
	s.token.Set(generated)
	return nil
}

func generateMCPToken() (string, error) {
	raw := make([]byte, mcpTokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate MCP token: %w", err)
	}
	return hex.EncodeToString(raw), nil
}

// MCPClaudeCodeCommand builds the one-line Claude Code registration command.
func MCPClaudeCodeCommand(endpoint string, token string) string {
	return `claude mcp add --transport http hop ` + endpoint + ` --header "Authorization: Bearer ` + token + `"`
}

type mcpClientConfig struct {
	MCPServers map[string]mcpClientServer `json:"mcpServers"`
}

type mcpClientServer struct {
	Type    string            `json:"type"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
}

// MCPClientConfigJSON builds a generic Streamable HTTP MCP client config snippet.
func MCPClientConfigJSON(endpoint string, token string) string {
	cfg := mcpClientConfig{
		MCPServers: map[string]mcpClientServer{
			"hop": {
				Type: "http",
				URL:  endpoint,
				Headers: map[string]string{
					"Authorization": "Bearer " + token,
				},
			},
		},
	}
	raw, err := json.Marshal(cfg, jsontext.WithIndent("  "))
	if err != nil {
		return ""
	}
	return string(raw)
}
