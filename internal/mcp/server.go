// Package mcp exposes Hop's local Streamable HTTP Model Context Protocol server.
package mcp

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"hop/internal/model"
	"hop/internal/service"
)

const (
	mcpPath           = "/mcp"
	sessionTimeout    = 30 * time.Minute
	maxRequestBytes   = 1 << 20
	readHeaderTimeout = 5 * time.Second
	coreWaitTimeout   = 5 * time.Second
	ruleCacheTTL      = 10 * time.Second
	defaultListLimit  = 50
	maxListLimit      = 200
)

// Narrow service interfaces consumed by the MCP layer.

type ProxyService interface {
	View(ctx context.Context, epoch int) (model.ProxyView, error)
	Select(ctx context.Context, group string, proxy string) error
	Reset(ctx context.Context, group string) error
	FlushDNSCache(ctx context.Context) error
	TestDelay(ctx context.Context, group string, testURL string, timeout time.Duration) error
	TestNode(ctx context.Context, node string, testURL string, timeout time.Duration) (int, error)
	TestAutoGroups(ctx context.Context, testURL string, timeout time.Duration) error
}

type ModeService interface {
	Current(ctx context.Context) (string, error)
	Set(ctx context.Context, mode string) error
}

type SubscriptionService interface {
	List(ctx context.Context) (model.SubscriptionsView, error)
	Use(ctx context.Context, id string) error
	UpdateMeta(ctx context.Context, id string, name *string, rules *model.RuleSource) (model.SubscriptionSummary, error)
	Update(ctx context.Context, id string) error
	UpdateAll(ctx context.Context) error
}

type CustomRulesService interface {
	List() ([]model.CustomRule, error)
	Save(ctx context.Context, rules []model.CustomRule) error
	Upsert(ctx context.Context, incoming []model.CustomRule, insertAt *int) ([]model.CustomRule, int, int, error)
	Delete(ctx context.Context, targets []model.CustomRule, indexes []int) ([]model.CustomRule, int, error)
	SetEnabled(ctx context.Context, ruleType string, value string, index *int, enabled bool) ([]model.CustomRule, error)
	Move(ctx context.Context, fromIndex int, toIndex int) ([]model.CustomRule, error)
}

type RuleInspectService interface {
	ListRules(ctx context.Context) ([]model.ActiveRule, error)
	ListProviders(ctx context.Context) ([]model.ProviderSummary, error)
	UpdateProvider(ctx context.Context, kind string, name string) error
	UpdateAllProviders(ctx context.Context, providers []model.ProviderSummary) error
}

type MonitorService interface {
	Connections(ctx context.Context) (model.Connections, error)
	CloseConnection(ctx context.Context, id string) error
	CloseAllConnections(ctx context.Context) error
	RecentLogs(minLevel string, query string, limit int) []model.LogEntry
	LatestMemory() (model.Memory, bool)
}

type TrafficService interface {
	Summary(now time.Time) model.TrafficView
}

type CoreService interface {
	Info(ctx context.Context) (model.CoreInfo, error)
}

type SettingsService interface {
	Load() (model.Settings, error)
	Update(fn func(*model.Settings) error) (model.Settings, error)
}

type GeodataService interface {
	Status() (model.GeodataStatus, error)
}

type FakeIPService interface {
	List() []string
	Update(ctx context.Context, add []string, remove []string, replace *[]string) ([]string, error)
}

type SystemProxyService interface {
	Status(ctx context.Context) (model.SystemProxyStatus, error)
	BypassList() []string
	UpdateBypass(ctx context.Context, add []string, remove []string, replace *[]string) ([]string, error)
}

type TunService interface {
	Status(ctx context.Context) (model.TunStatus, error)
}

type UnlockService interface {
	CheckServices(ctx context.Context, report func(model.UnlockResult)) error
}

type LANService interface {
	Status(ctx context.Context) (model.LANStatus, error)
}

type PortService interface {
	Current() int
	Skipped() int
	Change(ctx context.Context, port int) error
}

// Deps groups the services and metadata required by the MCP server.
type Deps struct {
	Proxies       ProxyService
	Modes         ModeService
	Subscriptions SubscriptionService
	Rules         CustomRulesService
	RuleInspect   RuleInspectService
	Monitor       MonitorService
	Traffic       TrafficService
	Core          CoreService
	Settings      SettingsService
	Geodata       GeodataService
	FakeIP        FakeIPService
	SystemProxy   SystemProxyService
	Tun           TunService
	Unlock        UnlockService
	LAN           LANService
	Port          PortService

	AppVersion string
	IsDev      bool
	ProxyHost  string
	GOOS       string
}

// Server hosts Hop's embedded loopback Streamable HTTP MCP endpoint.
type Server struct {
	deps        Deps
	verifyToken func(string) bool

	onChangeMu sync.RWMutex
	onChange   func(model.MCPChangeEvent)

	waitCoreMu sync.RWMutex
	waitCoreFn func(context.Context) error

	ruleCacheMu    sync.Mutex
	ruleCacheEpoch int
	ruleCacheAt    time.Time
	ruleCacheRules []model.ActiveRule
	ruleCacheIndex *service.RuleIndex

	auditMu  sync.Mutex
	audit    []auditRecord
	auditSeq atomic.Int64

	callCount    atomic.Int64
	lastActivity atomic.Int64

	mu            sync.Mutex
	mode          atomic.Pointer[model.MCPMode]
	mcpServer     *mcp.Server
	streamHandler atomic.Pointer[mcp.StreamableHTTPHandler]
	httpSrv       *http.Server
	serveDone     chan struct{}
	boundPort     string
	viewEpoch     atomic.Int64
}

// NewServer creates a stopped MCP server wired to deps.
func NewServer(deps Deps, verifyToken func(string) bool, onChange func(model.MCPChangeEvent)) *Server {
	deps.AppVersion = strings.TrimSpace(deps.AppVersion)
	if deps.AppVersion == "" {
		deps.AppVersion = "dev"
	}
	s := &Server{
		deps:        deps,
		verifyToken: verifyToken,
		onChange:    onChange,
	}
	s.viewEpoch.Store(1)
	initialMode := model.MCPModeReadOnly
	s.mode.Store(&initialMode)
	s.mcpServer = mcp.NewServer(
		&mcp.Implementation{
			Name:    "hop",
			Title:   "Hop",
			Version: deps.AppVersion,
		},
		&mcp.ServerOptions{
			Instructions: serverInstructions(),
		},
	)
	s.mcpServer.AddReceivingMiddleware(s.requestMiddleware)
	s.registerReadTools()
	s.registerResources()
	s.registerPrompts()
	s.ResetSessions()
	return s
}

// SetCoreReady installs a gate invoked before tools/call and resources/read so
// requests arriving during async core startup wait cleanly instead of failing.
func (s *Server) SetCoreReady(fn func(context.Context) error) {
	s.waitCoreMu.Lock()
	defer s.waitCoreMu.Unlock()
	s.waitCoreFn = fn
}

func (s *Server) waitCore(ctx context.Context) error {
	s.waitCoreMu.RLock()
	fn := s.waitCoreFn
	s.waitCoreMu.RUnlock()
	if fn == nil {
		return nil
	}
	waitCtx, cancel := context.WithTimeout(ctx, coreWaitTimeout)
	defer cancel()
	return fn(waitCtx)
}

func (s *Server) requestMiddleware(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		if method == "tools/call" || method == "resources/read" {
			if err := s.waitCore(ctx); err != nil {
				slog.Warn("MCP request blocked waiting for core", "method", method, "error", err)
				return nil, fmt.Errorf("Hop core is not ready yet: %w", err)
			}
		}
		start := time.Now()
		res, err := next(ctx, method, req)
		dur := time.Since(start)
		if method == "tools/call" || method == "resources/read" {
			s.callCount.Add(1)
			s.lastActivity.Store(time.Now().UnixNano())
			tool := ""
			if callReq, ok := req.(*mcp.CallToolRequest); ok && callReq.Params != nil {
				tool = callReq.Params.Name
			}
			if err != nil {
				slog.Warn("MCP request failed", "method", method, "tool", tool, "duration_ms", dur.Milliseconds(), "ok", false)
			} else {
				slog.Info("MCP request handled", "method", method, "tool", tool, "duration_ms", dur.Milliseconds(), "ok", true)
			}
		}
		return res, err
	}
}

// Stats returns the total handled tool/resource call count and last activity time.
func (s *Server) Stats() (int64, time.Time) {
	calls := s.callCount.Load()
	ns := s.lastActivity.Load()
	if ns == 0 {
		return calls, time.Time{}
	}
	return calls, time.Unix(0, ns)
}

// SetOnChange installs or replaces the callback invoked after any write tool succeeds.
func (s *Server) SetOnChange(fn func(model.MCPChangeEvent)) {
	s.onChangeMu.Lock()
	defer s.onChangeMu.Unlock()
	s.onChange = fn
}

// Start binds addr synchronously and serves MCP requests over Streamable HTTP.
func (s *Server) Start(ctx context.Context, addr string, mode model.MCPMode) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid MCP listen address %q: %w", addr, err)
	}
	if host != "127.0.0.1" {
		return fmt.Errorf("MCP server must bind loopback 127.0.0.1 (got %q)", host)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.httpSrv != nil {
		return errors.New("MCP server is already running")
	}
	s.applyModeLocked(mode)
	s.ResetSessions()

	lc := net.ListenConfig{}
	listener, err := lc.Listen(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("listen on MCP address %s: %w", addr, err)
	}
	_, actualPort, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		_ = listener.Close()
		return fmt.Errorf("parse bound MCP address %q: %w", listener.Addr().String(), err)
	}
	s.boundPort = cmpPort(actualPort, port)

	mux := http.NewServeMux()
	mux.Handle(mcpPath, s.securityMiddleware(s.boundPort, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler := s.streamHandler.Load()
		if handler == nil {
			http.Error(w, "MCP server unavailable", http.StatusServiceUnavailable)
			return
		}
		handler.ServeHTTP(w, r)
	})))

	httpSrv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: readHeaderTimeout,
	}
	done := make(chan struct{})
	s.httpSrv = httpSrv
	s.serveDone = done
	// Goroutine ownership: created by Start, ends when Stop calls httpSrv.Shutdown.
	go func() {
		defer close(done)
		_ = httpSrv.Serve(listener)
	}()
	return nil
}

// Stop gracefully shuts down the HTTP server and waits for its goroutine to exit.
func (s *Server) Stop(ctx context.Context) error {
	s.mu.Lock()
	httpSrv := s.httpSrv
	done := s.serveDone
	s.httpSrv = nil
	s.serveDone = nil
	s.boundPort = ""
	s.mu.Unlock()
	if httpSrv == nil {
		return nil
	}
	err := httpSrv.Shutdown(ctx)
	if done != nil {
		<-done
	}
	s.ResetSessions()
	return err
}

// SetMode switches between readonly and configure modes dynamically.
func (s *Server) SetMode(mode model.MCPMode) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.applyModeLocked(mode)
}

func (s *Server) applyModeLocked(mode model.MCPMode) {
	if mode != model.MCPModeReadOnly && mode != model.MCPModeConfigure {
		mode = model.MCPModeReadOnly
	}
	prev := s.currentMode()
	s.mode.Store(new(mode))
	if mode == model.MCPModeConfigure && prev != model.MCPModeConfigure {
		s.registerWriteTools()
	} else if mode == model.MCPModeReadOnly && prev == model.MCPModeConfigure {
		s.mcpServer.RemoveTools(writeToolNames...)
	}
}

// ResetSessions swaps the StreamableHTTPHandler so existing sessions are dropped.
func (s *Server) ResetSessions() {
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		return s.mcpServer
	}, &mcp.StreamableHTTPOptions{
		SessionTimeout:             sessionTimeout,
		MaxRequestBodyBytes:        maxRequestBytes,
		DisableLocalhostProtection: false,
	})
	s.streamHandler.Store(handler)
}

// BoundAddr returns the active listener address ("127.0.0.1:<port>") when running.
func (s *Server) BoundAddr() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.boundPort == "" {
		return ""
	}
	return net.JoinHostPort("127.0.0.1", s.boundPort)
}

func (s *Server) currentMode() model.MCPMode {
	if p := s.mode.Load(); p != nil {
		return *p
	}
	return model.MCPModeReadOnly
}

func (s *Server) requireConfigure() error {
	if s.currentMode() != model.MCPModeConfigure {
		return errors.New("MCP server is in read-only mode; switch to configure mode in Hop Settings")
	}
	return nil
}

func (s *Server) notify(kind model.MCPChangeKind, tool string, action model.MCPChangeAction, fields model.MCPChangeFields) {
	s.onChangeMu.RLock()
	fn := s.onChange
	s.onChangeMu.RUnlock()
	if fn != nil {
		fn(model.MCPChangeEvent{Kind: kind, Tool: tool, Action: action, Fields: fields})
	}
}

func (s *Server) currentEpoch() int {
	return int(s.viewEpoch.Load())
}

// InvalidateCache advances the proxy-view epoch and drops the cached rule index
// after any mutation that can change active rules, groups, or config.
func (s *Server) InvalidateCache() {
	s.viewEpoch.Add(1)
	s.ruleCacheMu.Lock()
	s.ruleCacheRules = nil
	s.ruleCacheIndex = nil
	s.ruleCacheEpoch = 0
	s.ruleCacheAt = time.Time{}
	s.ruleCacheMu.Unlock()
}

func (s *Server) cachedRulesAndIndex(ctx context.Context) ([]model.ActiveRule, *service.RuleIndex, error) {
	epoch := s.currentEpoch()
	now := time.Now()
	s.ruleCacheMu.Lock()
	if s.ruleCacheIndex != nil && s.ruleCacheEpoch == epoch && now.Sub(s.ruleCacheAt) < ruleCacheTTL {
		rules, idx := s.ruleCacheRules, s.ruleCacheIndex
		s.ruleCacheMu.Unlock()
		return rules, idx, nil
	}
	s.ruleCacheMu.Unlock()

	rules, err := s.deps.RuleInspect.ListRules(ctx)
	if err != nil {
		return nil, nil, err
	}
	idx := service.NewRuleIndex(rules)
	s.ruleCacheMu.Lock()
	if s.currentEpoch() == epoch {
		s.ruleCacheRules = rules
		s.ruleCacheIndex = idx
		s.ruleCacheEpoch = epoch
		s.ruleCacheAt = time.Now()
	}
	s.ruleCacheMu.Unlock()
	return rules, idx, nil
}

func (s *Server) securityMiddleware(port string, next http.Handler) http.Handler {
	allowedHosts := []string{
		"127.0.0.1:" + port,
		"localhost:" + port,
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := strings.ToLower(strings.TrimSpace(r.Host))
		if !slices.Contains(allowedHosts, host) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
			if !isLoopbackOrigin(origin) {
				http.Error(w, "forbidden origin", http.StatusForbidden)
				return
			}
		}
		token, ok := parseBearerToken(r.Header.Get("Authorization"))
		if !ok || s.verifyToken == nil || !s.verifyToken(token) {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func parseBearerToken(header string) (string, bool) {
	scheme, rest, found := strings.Cut(strings.TrimSpace(header), " ")
	if !found || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token := strings.TrimSpace(rest)
	if token == "" {
		return "", false
	}
	return token, true
}

func isLoopbackOrigin(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil {
		return false
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https":
	default:
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	return host == "127.0.0.1" || host == "localhost" || host == "::1"
}

func cmpPort(actual string, requested string) string {
	if actual != "" {
		return actual
	}
	return requested
}

func clampLimit(requested int) int {
	if requested <= 0 {
		return defaultListLimit
	}
	return min(requested, maxListLimit)
}

func marshalResourceJSON(v any) (string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func serverInstructions() string {
	return "Hop is a local native mihomo proxy desktop client. Inspect status, diagnose routes (diagnose_route includes live connection matches), preview rule edits with preview_custom_rules before changing rules, use pick_fastest_node to test/switch optimal nodes in one call, and adjust rules/nodes/settings safely. System proxy, TUN, LAN sharing, subscription credentials, and public exit IP are intentionally not exposed."
}
