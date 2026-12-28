package service

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"hop/internal/model"
)

// SettingsStore keeps the user's settings between starts.
type SettingsStore interface {
	LoadSettings() (model.Settings, bool, error)
	SaveSettings(settings model.Settings) error
}

// Appearances are the looks the settings offer, in the order they show.
var Appearances = []model.Appearance{model.AppearanceSystem, model.AppearanceLight, model.AppearanceDark}

// Languages are the languages the settings offer, in the order they show.
var Languages = []model.Language{model.LanguageSystem, model.LanguageChinese, model.LanguageEnglish}

// ColorThemes are the material palettes in the order offered in settings.
var ColorThemes = []model.ColorTheme{
	model.ThemeOcean,
	model.ThemeDusk,
	model.ThemeForest,
	model.ThemeAmber,
	model.ThemeRose,
	model.ThemeSlate,
	model.ThemePaper,
	model.ThemeHack,
}

// MCPModes are the MCP access levels offered in settings, in display order.
var MCPModes = []model.MCPMode{
	model.MCPModeReadOnly,
	model.MCPModeConfigure,
}

// DelayTimeouts are the delay test timeouts the settings offer, in seconds.
var DelayTimeouts = []int{2, 3, 5}

// DefaultDelayTestURL is the lightweight 204 endpoint used for delay probes
// when the user has not picked another endpoint.
const DefaultDelayTestURL = "https://www.gstatic.com/generate_204"

// DelayTestURLs are the probe endpoints offered in settings, in display order.
var DelayTestURLs = []string{
	DefaultDelayTestURL,
	"https://cp.cloudflare.com/generate_204",
	"http://captive.apple.com/hotspot-detect.html",
}

// SubscriptionUpdateIntervals are the automatic refresh intervals the
// settings offer, in hours; 0 turns the automatic refresh off.
var SubscriptionUpdateIntervals = []int{0, 6, 12, 24}

// DefaultSettings are the settings before the user changed any: the system's
// look, a timeout most nodes answer well within, a subscription refresh
// twice a day, and the speed in the menu bar.
func DefaultSettings() model.Settings {
	return model.Settings{
		Appearance:              model.AppearanceSystem,
		Theme:                   model.ThemeOcean,
		DelayTimeoutSeconds:     3,
		SubscriptionUpdateHours: model.DefaultSubscriptionUpdateHours,
		MenuBarSpeed:            model.DefaultMenuBarSpeed,
		WindowClarity:           model.DefaultWindowClarity,
		MCPMode:                 model.MCPModeConfigure,
	}
}

// SettingsService loads and keeps the user's settings.
type SettingsService struct {
	mu    sync.Mutex
	store SettingsStore
}

// NewSettingsService returns a service keeping settings in store.
func NewSettingsService(store SettingsStore) *SettingsService {
	return &SettingsService{store: store}
}

// Load returns the saved settings, or DefaultSettings before any were saved.
// Saved settings Hop does not offer are an error, not replaced.
func (s *SettingsService) Load() (model.Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadLocked()
}

func (s *SettingsService) loadLocked() (model.Settings, error) {
	settings, ok, err := s.store.LoadSettings()
	if err != nil {
		return model.Settings{}, err
	}
	if !ok {
		return DefaultSettings(), nil
	}
	if settings.MCPMode == "" {
		settings.MCPMode = model.MCPModeConfigure
	}
	if err := validateSettings(settings); err != nil {
		return model.Settings{}, fmt.Errorf("saved settings: %w", err)
	}
	return settings, nil
}

// Save keeps settings for the next start.
func (s *SettingsService) Save(settings model.Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if settings.MCPMode == "" {
		settings.MCPMode = model.MCPModeConfigure
	}
	if err := validateSettings(settings); err != nil {
		return err
	}
	return s.store.SaveSettings(settings)
}

// Update atomically loads the current settings, applies fn, validates, and
// saves the updated settings.
func (s *SettingsService) Update(fn func(*model.Settings) error) (model.Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next, err := s.loadLocked()
	if err != nil {
		return model.Settings{}, err
	}
	if err := fn(&next); err != nil {
		return model.Settings{}, err
	}
	if next.MCPMode == "" {
		next.MCPMode = model.MCPModeConfigure
	}
	if err := validateSettings(next); err != nil {
		return model.Settings{}, err
	}
	if err := s.store.SaveSettings(next); err != nil {
		return model.Settings{}, err
	}
	return next, nil
}

func validateSettings(settings model.Settings) error {
	if !slices.Contains(Appearances, settings.Appearance) {
		return fmt.Errorf("unknown appearance %q", settings.Appearance)
	}
	if !slices.Contains(Languages, settings.Language) {
		return fmt.Errorf("unsupported language %q", settings.Language)
	}
	if !slices.Contains(ColorThemes, settings.Theme) {
		return fmt.Errorf("unsupported color theme %q", settings.Theme)
	}
	if !slices.Contains(DelayTimeouts, settings.DelayTimeoutSeconds) {
		return fmt.Errorf("unsupported delay test timeout %ds (want one of %v)", settings.DelayTimeoutSeconds, DelayTimeouts)
	}
	if !slices.Contains(SubscriptionUpdateIntervals, settings.SubscriptionUpdateHours) {
		return fmt.Errorf("unsupported subscription update interval %dh (want one of %v)", settings.SubscriptionUpdateHours, SubscriptionUpdateIntervals)
	}
	if settings.WindowClarity < model.WindowClarityMin || settings.WindowClarity > model.WindowClarityMax {
		return fmt.Errorf("unsupported window clarity %d%% (want %d-%d)", settings.WindowClarity, model.WindowClarityMin, model.WindowClarityMax)
	}
	if !slices.Contains(MCPModes, settings.MCPMode) {
		return fmt.Errorf("unsupported MCP mode %q", settings.MCPMode)
	}
	if raw := strings.TrimSpace(settings.DelayTestURL); raw != "" {
		parsed, err := url.Parse(raw)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return fmt.Errorf("invalid delay test URL %q", settings.DelayTestURL)
		}
	}
	return nil
}

// DelayTimeout is how long a delay test waits for one node under settings.
func DelayTimeout(settings model.Settings) time.Duration {
	return time.Duration(settings.DelayTimeoutSeconds) * time.Second
}

// DelayTestURL returns the configured probe URL or DefaultDelayTestURL.
func DelayTestURL(settings model.Settings) string {
	if raw := strings.TrimSpace(settings.DelayTestURL); raw != "" {
		return raw
	}
	return DefaultDelayTestURL
}
