package service

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"sync"
	"time"

	"hop/internal/model"
	"hop/internal/repository/helper"
)

// LANSettings is what a config says about other devices using the proxy port.
// The zero value keeps it on this computer alone.
type LANSettings struct {
	Enabled bool
	// Account is what a device must give; zero asks for none.
	Account model.LANCredential
}

// LANState is the LAN access every config built from now on carries, shared
// like TunFlag: the LAN service sets it, and the services that build configs
// read it, so no reload drops it.
type LANState struct {
	mu    sync.Mutex
	value LANSettings
}

// NewLANState returns a state that keeps the proxy on this computer alone.
func NewLANState() *LANState { return &LANState{} }

// Get returns the LAN access now.
func (s *LANState) Get() LANSettings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.value
}

// Set makes next the LAN access of the configs built from now on.
func (s *LANState) Set(next LANSettings) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.value = next
}

// lanAllowedSources are the only sources the proxy port answers while LAN
// access is on: this computer, and the private networks a router hands out.
// Nothing from the internet is let in, even when this computer has a public
// address or the router forwards the port. The helper refuses a root-run core
// any wider list, so the two share one.
var lanAllowedSources = helper.LANSources

// lanSkipAuthSources are the sources that need no account even when one is
// asked for: this computer, so the system proxy and Hop's own requests keep
// working.
var lanSkipAuthSources = []string{"127.0.0.1/32", "::1/128"}

const (
	// lanBindAll makes the core listen on every interface, as allow-lan does.
	lanBindAll = "*"
	// lanUsername is the account's fixed name: only the password differs.
	lanUsername = "hop"
	// lanPasswordLength and lanPasswordAlphabet make a password easy to type
	// on a phone: no look-alike characters, about 49 bits.
	lanPasswordLength   = 10
	lanPasswordAlphabet = "abcdefghjkmnpqrstuvwxyz23456789"
)

// applyLAN gives cfg the LAN access: listening everywhere, only for the
// allowed sources, and the account when one is asked for.
func applyLAN(cfg *runtimeConfig, lan LANSettings) {
	if !lan.Enabled {
		return
	}
	cfg.AllowLAN = true
	cfg.BindAddress = lanBindAll
	cfg.LanAllowedIPs = lanAllowedSources
	if lan.Account != (model.LANCredential{}) {
		cfg.Authentication = []string{lan.Account.Username + ":" + lan.Account.Password}
		cfg.SkipAuthPrefixes = lanSkipAuthSources
	}
}

// LANCredentialStore keeps the account between starts.
type LANCredentialStore interface {
	Load() (model.LANCredential, bool, error)
	Save(credential model.LANCredential) error
}

// LANAddressSource lists this computer's endpoints on the networks other
// devices can share.
type LANAddressSource interface {
	Endpoints() ([]model.LANEndpoint, error)
}

// LANFirewallInspector checks whether the host firewall blocks shared LAN
// proxy endpoints on the given TCP port and core binary.
type LANFirewallInspector interface {
	Inspect(ctx context.Context, endpoints []model.LANEndpoint, port int, program string) ([]model.LANFirewallConflict, error)
}

const lanFirewallCacheTTL = 15 * time.Second

type lanFirewallCache struct {
	key       string
	checkedAt time.Time
	conflicts []model.LANFirewallConflict
}

// LANService lets other devices on the network use Hop's proxy port: it keeps
// the account, sets the LAN access every config carries, checks for host
// firewall conflicts, and has the core reload it.
type LANService struct {
	state       *LANState
	credentials LANCredentialStore
	addresses   LANAddressSource
	firewall    LANFirewallInspector
	coreBinary  func() string
	reloader    RuntimeReloader
	port        *MixedPortState
	now         func() time.Time
	// mu serializes changes, so two never reload at once.
	mu sync.Mutex
	// fwMu guards fwCache so polling does not block on or race with reloads.
	fwMu    sync.Mutex
	fwCache lanFirewallCache
}

// NewLANService returns a service setting state, keeping the account in
// credentials, reading endpoints from addresses, checking firewall rules with
// firewall for the binary returned by coreBinary, and reloading through
// reloader; port is the proxy port devices connect to, wherever the user has
// put it.
func NewLANService(state *LANState, credentials LANCredentialStore, addresses LANAddressSource, firewall LANFirewallInspector, coreBinary func() string, reloader RuntimeReloader, port *MixedPortState) *LANService {
	return &LANService{
		state:       state,
		credentials: credentials,
		addresses:   addresses,
		firewall:    firewall,
		coreBinary:  coreBinary,
		reloader:    reloader,
		port:        port,
		now:         time.Now,
	}
}

// Prepare sets the LAN access for a start, before the core runs: nothing is
// reloaded.
func (s *LANService) Prepare(enabled bool, requireAccount bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next, err := s.settingsFor(enabled, requireAccount)
	if err != nil {
		return err
	}
	s.state.Set(next)
	return nil
}

// Apply sets the LAN access and has the core reload it. A reload that fails
// leaves the access as it was.
func (s *LANService) Apply(ctx context.Context, enabled bool, requireAccount bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next, err := s.settingsFor(enabled, requireAccount)
	if err != nil {
		return err
	}
	if err := s.switchTo(ctx, next); err != nil {
		return err
	}
	s.clearFirewallCache()
	return nil
}

// ResetAccount gives the account a new password and has the core reload it.
func (s *LANService) ResetAccount(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.state.Get()
	if !current.Enabled || current.Account == (model.LANCredential{}) {
		return errors.New("no account is asked for while LAN access is off or open")
	}
	account, err := newLANAccount()
	if err != nil {
		return err
	}
	if err := s.credentials.Save(account); err != nil {
		return err
	}
	next := LANSettings{Enabled: true, Account: account}
	if err := s.switchTo(ctx, next); err != nil {
		if restoreErr := s.credentials.Save(current.Account); restoreErr != nil {
			return errors.Join(err, fmt.Errorf("put the previous LAN account back: %w", restoreErr))
		}
		return err
	}
	return nil
}

// Status is the LAN access now, the addresses devices would reach it at
// (listed while the access is off too), and any firewall conflicts detected
// while the access is on.
func (s *LANService) Status(ctx context.Context) (model.LANStatus, error) {
	current := s.state.Get()
	status := model.LANStatus{Enabled: current.Enabled, Account: current.Account}
	endpoints, err := s.addresses.Endpoints()
	if err != nil {
		return model.LANStatus{}, err
	}
	portNum := s.port.Get()
	port := strconv.Itoa(portNum)
	for _, ep := range endpoints {
		status.Addresses = append(status.Addresses, net.JoinHostPort(ep.Addr.String(), port))
	}
	if current.Enabled && len(endpoints) > 0 && s.firewall != nil {
		status.FirewallConflicts = s.inspectFirewall(ctx, endpoints, portNum)
	}
	return status, nil
}

// Recheck clears the cached firewall result and returns a fresh LAN status.
func (s *LANService) Recheck(ctx context.Context) (model.LANStatus, error) {
	s.clearFirewallCache()
	return s.Status(ctx)
}

func (s *LANService) clearFirewallCache() {
	s.fwMu.Lock()
	s.fwCache = lanFirewallCache{}
	s.fwMu.Unlock()
}

func (s *LANService) inspectFirewall(ctx context.Context, endpoints []model.LANEndpoint, port int) []model.LANFirewallConflict {
	program := ""
	if s.coreBinary != nil {
		program = s.coreBinary()
	}
	key := lanFirewallCacheKey(endpoints, port, program)
	now := s.now()

	s.fwMu.Lock()
	if s.fwCache.key == key && !s.fwCache.checkedAt.IsZero() && now.Sub(s.fwCache.checkedAt) < lanFirewallCacheTTL {
		cached := s.fwCache.conflicts
		s.fwMu.Unlock()
		return cloneFirewallConflicts(cached)
	}
	s.fwMu.Unlock()

	conflicts, err := s.firewall.Inspect(ctx, endpoints, port, program)
	if err != nil {
		slog.Warn("could not inspect the LAN firewall", "error", err)
		s.fwMu.Lock()
		s.fwCache = lanFirewallCache{key: key, checkedAt: now}
		s.fwMu.Unlock()
		return nil
	}

	s.fwMu.Lock()
	s.fwCache = lanFirewallCache{key: key, checkedAt: now, conflicts: cloneFirewallConflicts(conflicts)}
	s.fwMu.Unlock()
	return conflicts
}

func lanFirewallCacheKey(endpoints []model.LANEndpoint, port int, program string) string {
	key := strconv.Itoa(port) + "|" + program
	for _, ep := range endpoints {
		key += "|" + strconv.Itoa(ep.InterfaceIndex) + ":" + ep.InterfaceName + ":" + ep.Addr.String() + ":" + ep.Subnet.String()
	}
	return key
}

func cloneFirewallConflicts(src []model.LANFirewallConflict) []model.LANFirewallConflict {
	if len(src) == 0 {
		return nil
	}
	out := make([]model.LANFirewallConflict, len(src))
	for i, c := range src {
		if len(c.BlockingRules) > 0 {
			c.BlockingRules = append([]string(nil), c.BlockingRules...)
		}
		out[i] = c
	}
	return out
}

// switchTo makes next the LAN access and reloads; if the reload fails, the
// previous access is back.
func (s *LANService) switchTo(ctx context.Context, next LANSettings) error {
	previous := s.state.Get()
	s.state.Set(next)
	if err := s.reloader.ReloadRuntime(ctx); err != nil {
		s.state.Set(previous)
		return fmt.Errorf("the core did not accept the LAN access: %w", err)
	}
	return nil
}

// settingsFor is the LAN access for what the user chose, with the kept
// account, or a new one when none was kept.
func (s *LANService) settingsFor(enabled bool, requireAccount bool) (LANSettings, error) {
	if !enabled || !requireAccount {
		return LANSettings{Enabled: enabled}, nil
	}
	account, found, err := s.credentials.Load()
	if err != nil {
		return LANSettings{}, err
	}
	if !found {
		if account, err = newLANAccount(); err != nil {
			return LANSettings{}, err
		}
		if err := s.credentials.Save(account); err != nil {
			return LANSettings{}, err
		}
	}
	return LANSettings{Enabled: true, Account: account}, nil
}

// newLANAccount makes an account with a random password.
func newLANAccount() (model.LANCredential, error) {
	raw := make([]byte, lanPasswordLength)
	if _, err := rand.Read(raw); err != nil {
		return model.LANCredential{}, fmt.Errorf("generate the LAN password: %w", err)
	}
	password := make([]byte, lanPasswordLength)
	for i, b := range raw {
		// 256 is not a multiple of the alphabet's length; the small bias is
		// no weakness for a password of this kind.
		password[i] = lanPasswordAlphabet[int(b)%len(lanPasswordAlphabet)]
	}
	return model.LANCredential{Username: lanUsername, Password: string(password)}, nil
}
