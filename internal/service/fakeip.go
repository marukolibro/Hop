package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
)

// Prefixes a fake-IP exception may start with, besides a plain name: "*."
// matches the subdomains, "+." the name and its subdomains.
const (
	fakeIPSubdomains = "*."
	fakeIPSuffix     = "+."
)

// FakeIPExceptionStore keeps the names the user keeps out of fake-ip between
// starts.
type FakeIPExceptionStore interface {
	LoadFakeIPExceptions() ([]string, error)
	SaveFakeIPExceptions(names []string) error
}

// FakeIPExceptionsState is the list of exceptions every config built from now
// on carries under TUN, shared like LANState: the exceptions service sets it,
// and the services that build configs read it, so no reload drops it.
type FakeIPExceptionsState struct {
	mu    sync.Mutex
	names []string
}

// NewFakeIPExceptionsState returns a state with no exceptions.
func NewFakeIPExceptionsState() *FakeIPExceptionsState { return &FakeIPExceptionsState{} }

// Get returns a copy of the exceptions now.
func (s *FakeIPExceptionsState) Get() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.names)
}

// Set makes names the exceptions of the configs built from now on.
func (s *FakeIPExceptionsState) Set(names []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.names = slices.Clone(names)
}

// StartupFakeIPExceptions loads the saved exceptions into state before any
// config is built. A saved list that is not valid is an error, not replaced.
func StartupFakeIPExceptions(store FakeIPExceptionStore, state *FakeIPExceptionsState) error {
	saved, err := store.LoadFakeIPExceptions()
	if err != nil {
		return err
	}
	names, err := NormalizeFakeIPExceptions(saved)
	if err != nil {
		return fmt.Errorf("saved fake-ip exceptions: %w", err)
	}
	state.Set(names)
	return nil
}

// NormalizeFakeIPExceptions checks every name and returns them in the form the
// config writes: trimmed, lower case, and each once. A name is a domain, with
// "*." or "+." before it when its subdomains are meant too.
func NormalizeFakeIPExceptions(names []string) ([]string, error) {
	normalized := make([]string, 0, len(names))
	for i, name := range names {
		next := strings.ToLower(strings.TrimSpace(name))
		if err := validateFakeIPException(next); err != nil {
			return nil, fmt.Errorf("fake-ip exception %d (%q): %w", i+1, name, err)
		}
		if !slices.Contains(normalized, next) {
			normalized = append(normalized, next)
		}
	}
	return normalized, nil
}

// validateFakeIPException checks one trimmed, lower-case name.
func validateFakeIPException(name string) error {
	if name == "" {
		return errors.New("the name is empty")
	}
	domain := name
	if rest, found := strings.CutPrefix(name, fakeIPSubdomains); found {
		domain = rest
	} else if rest, found := strings.CutPrefix(name, fakeIPSuffix); found {
		domain = rest
	}
	if !strings.Contains(domain, ".") {
		return errors.New("a name needs at least two labels, such as example.com")
	}
	return validateDomain(domain)
}

// FakeIPRuntime has the core run the config Hop would start it with now, a
// subscription's or the bootstrap profile.
type FakeIPRuntime interface {
	ApplyCurrent(ctx context.Context) error
}

// FakeIPExceptionsService keeps the names the user asks the TUN resolver to
// answer with their real addresses, and makes the running core use a changed
// list.
type FakeIPExceptionsService struct {
	state   *FakeIPExceptionsState
	store   FakeIPExceptionStore
	runtime FakeIPRuntime
	tun     *TunFlag
	// mu serializes changes, so two never reload at once.
	mu sync.Mutex
}

// NewFakeIPExceptionsService returns a service keeping the list in store and
// state. A change reaches a running core through runtime, but only while tun
// is on: the exceptions mean nothing to the plain resolver.
func NewFakeIPExceptionsService(state *FakeIPExceptionsState, store FakeIPExceptionStore, runtime FakeIPRuntime, tun *TunFlag) *FakeIPExceptionsService {
	return &FakeIPExceptionsService{state: state, store: store, runtime: runtime, tun: tun}
}

// List returns the exceptions now.
func (s *FakeIPExceptionsService) List() []string { return s.state.Get() }

// Save checks names, keeps them and applies a rebuilt config to the running
// core. The list is checked before anything is written; a config the core
// rejects puts the previous list back, so a failed change leaves the list the
// user had.
func (s *FakeIPExceptionsService) Save(ctx context.Context, names []string) error {
	normalized, err := NormalizeFakeIPExceptions(names)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveLocked(ctx, normalized)
}

// Update atomically adds/removes entries or replaces the whole list.
func (s *FakeIPExceptionsService) Update(ctx context.Context, add []string, remove []string, replace *[]string) ([]string, error) {
	if replace != nil && (len(add) > 0 || len(remove) > 0) {
		return nil, errors.New("replace cannot be combined with add or remove")
	}
	if replace == nil && len(add) == 0 && len(remove) == 0 {
		return nil, errors.New("specify add, remove, or replace")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var candidate []string
	if replace != nil {
		candidate = slices.Clone(*replace)
	} else {
		candidate = s.state.Get()
		for _, r := range remove {
			drop := strings.ToLower(strings.TrimSpace(r))
			candidate = slices.DeleteFunc(candidate, func(existing string) bool {
				return strings.EqualFold(existing, drop)
			})
		}
		candidate = append(candidate, add...)
	}
	normalized, err := NormalizeFakeIPExceptions(candidate)
	if err != nil {
		return nil, err
	}
	if err := s.saveLocked(ctx, normalized); err != nil {
		return nil, err
	}
	return normalized, nil
}

func (s *FakeIPExceptionsService) saveLocked(ctx context.Context, normalized []string) error {
	previous := s.state.Get()
	if err := s.store.SaveFakeIPExceptions(normalized); err != nil {
		return err
	}
	s.state.Set(normalized)
	if !s.tun.On() {
		return nil
	}
	if err := s.runtime.ApplyCurrent(ctx); err != nil {
		s.state.Set(previous)
		if undoErr := s.store.SaveFakeIPExceptions(previous); undoErr != nil {
			return errors.Join(err, fmt.Errorf("put the previous fake-ip exceptions back in the store: %w", undoErr))
		}
		return fmt.Errorf("the core did not accept the fake-ip exceptions: %w", err)
	}
	return nil
}
