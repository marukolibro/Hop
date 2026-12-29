package service

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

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

// MCPServerInspector exposes optional runtime stats, audit history, undo, and
// cache invalidation on an MCPServerRunner implementation.
type MCPServerInspector interface {
	Stats() (int64, time.Time)
	AuditLog() []model.MCPAuditEntry
	Undo(ctx context.Context, id string) (model.MCPAuditEntry, error)
	InvalidateCache()
}

// MCPClientStore detects and updates Hop's MCP entry inside local AI clients.
type MCPClientStore interface {
	Detect(endpoint string, token string) []model.MCPClientInfo
	Install(clientID string, endpoint string, token string) (model.MCPClientInfo, error)
}

// MCPService coordinates the local MCP server's token, lifecycle, mode,
// detected client registrations, and audit/undo operations.
type MCPService struct {
	mu      sync.Mutex
	store   MCPTokenStore
	clients MCPClientStore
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

// SetClientStore attaches a local AI client config store for auto-detection
// and one-click setup.
func (s *MCPService) SetClientStore(clients MCPClientStore) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clients = clients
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
	var (
		calls int64
		last  time.Time
	)
	if insp, ok := s.runner.(MCPServerInspector); ok {
		calls, last = insp.Stats()
	}
	return model.MCPStatus{
		Enabled:      s.enabled,
		Running:      s.running,
		Mode:         s.mode,
		Endpoint:     s.endpoint(),
		Token:        s.token.Get(),
		Error:        s.lastErr,
		CallCount:    calls,
		LastActivity: last,
	}
}

// Clients detects supported local AI clients against Hop's current endpoint
// and token.
func (s *MCPService) Clients() []model.MCPClientInfo {
	s.mu.Lock()
	clients := s.clients
	endpoint := s.endpoint()
	token := s.token.Get()
	s.mu.Unlock()
	if clients == nil || token == "" {
		return nil
	}
	return clients.Detect(endpoint, token)
}

// InstallClient writes or updates Hop's MCP entry in the named local client.
func (s *MCPService) InstallClient(clientID string) (model.MCPClientInfo, error) {
	s.mu.Lock()
	if err := s.ensureTokenLocked(); err != nil {
		s.mu.Unlock()
		return model.MCPClientInfo{}, err
	}
	clients := s.clients
	endpoint := s.endpoint()
	token := s.token.Get()
	s.mu.Unlock()
	if clients == nil {
		return model.MCPClientInfo{}, errors.New("local client auto-setup is unavailable")
	}
	return clients.Install(clientID, endpoint, token)
}

// SyncOutdatedClients updates every detected local client whose stored Hop URL
// or bearer token no longer matches the active endpoint/token.
func (s *MCPService) SyncOutdatedClients() (int, error) {
	s.mu.Lock()
	if err := s.ensureTokenLocked(); err != nil {
		s.mu.Unlock()
		return 0, err
	}
	clients := s.clients
	endpoint := s.endpoint()
	token := s.token.Get()
	s.mu.Unlock()
	if clients == nil {
		return 0, errors.New("local client auto-setup is unavailable")
	}
	detected := clients.Detect(endpoint, token)
	updated := 0
	var errs []error
	for _, info := range detected {
		if info.State != model.MCPClientOutdated {
			continue
		}
		if _, err := clients.Install(info.ID, endpoint, token); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", info.Name, err))
			continue
		}
		updated++
	}
	return updated, errors.Join(errs...)
}

// AuditLog returns recent recorded MCP write operations, newest first.
func (s *MCPService) AuditLog() []model.MCPAuditEntry {
	s.mu.Lock()
	runner := s.runner
	s.mu.Unlock()
	if insp, ok := runner.(MCPServerInspector); ok {
		return insp.AuditLog()
	}
	return nil
}

// Undo reverts one recorded undoable MCP write operation by ID.
func (s *MCPService) Undo(ctx context.Context, id string) (model.MCPAuditEntry, error) {
	s.mu.Lock()
	runner := s.runner
	s.mu.Unlock()
	insp, ok := runner.(MCPServerInspector)
	if !ok {
		return model.MCPAuditEntry{}, errors.New("MCP undo is unavailable")
	}
	return insp.Undo(ctx, id)
}

// InvalidateCache invalidates cached MCP proxy/rule state after UI changes.
func (s *MCPService) InvalidateCache() {
	s.mu.Lock()
	runner := s.runner
	s.mu.Unlock()
	if insp, ok := runner.(MCPServerInspector); ok {
		insp.InvalidateCache()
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

type vscodeMCPConfig struct {
	Servers map[string]mcpClientServer `json:"servers"`
}

// MCPVSCodeConfigJSON builds a VS Code mcp.json snippet using the "servers"
// top-level key.
func MCPVSCodeConfigJSON(endpoint string, token string) string {
	cfg := vscodeMCPConfig{
		Servers: map[string]mcpClientServer{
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

// MCPCodexConfigTOML builds a Codex CLI config.toml block for Hop.
func MCPCodexConfigTOML(endpoint string, token string) string {
	return fmt.Sprintf("[mcp_servers.hop]\nurl = %q\nhttp_headers = { Authorization = %q }\n", endpoint, "Bearer "+token)
}

// MCPSetupPrompt builds a self-contained natural-language onboarding prompt a
// user can paste into any AI coding agent so the agent configures Hop's MCP
// server itself and verifies the connection immediately.
func MCPSetupPrompt(endpoint string, token string, mode model.MCPMode, locale string) string {
	isZH := strings.HasPrefix(strings.ToLower(strings.TrimSpace(locale)), "zh")
	if isZH {
		access := "可配置（读写）"
		if mode == model.MCPModeReadOnly {
			access = "只读"
		}
		return fmt.Sprintf(
			"请帮我将本地代理客户端 Hop 接入你当前的 MCP 配置（保留我已有的其他 MCP 服务器配置，不要覆盖）：\n"+
				"- 服务器名称：hop\n"+
				"- 传输协议：Streamable HTTP（type: http）\n"+
				"- 连接地址：%s\n"+
				"- 请求头：Authorization: Bearer %s\n"+
				"- 当前权限级别：%s\n\n"+
				"请按你自身支持的配置文件格式写入（如 Claude Code 使用 `mcpServers`、Cursor 使用 `~/.cursor/mcp.json`、VS Code 使用 `servers`、Codex CLI 使用 `[mcp_servers.hop]`），修改前先备份原文件；如果工具支持直接添加则优先用 CLI 命令。配置完成后，请调用 `get_overview` 验证连接是否成功并向我汇报结果。请注意不要在对话回复中回显我的 Bearer Token。",
			endpoint, token, access,
		)
	}
	access := "configure (read & write)"
	if mode == model.MCPModeReadOnly {
		access = "read-only"
	}
	return fmt.Sprintf(
		"Please add my local Hop proxy client to your MCP configuration while preserving all existing servers:\n"+
			"- Server name: hop\n"+
			"- Transport: Streamable HTTP (type: http)\n"+
			"- Endpoint: %s\n"+
			"- Header: Authorization: Bearer %s\n"+
			"- Access mode: %s\n\n"+
			"Use your native configuration format (e.g., `mcpServers` for Claude Code/Cursor, `servers` for VS Code, `[mcp_servers.hop]` for Codex CLI) and back up any existing config file before editing (or use your built-in MCP CLI if supported). After connecting, call `get_overview` to verify everything works and report the status. Do not echo the Bearer token back in your reply.",
		endpoint, token, access,
	)
}
