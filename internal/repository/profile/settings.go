package profile

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"hop/internal/model"
)

const settingsFileName = "settings.json"

// settingsFile is the settings as kept on disk. SubscriptionUpdateHours,
// MenuBarSpeed and WindowClarity are pointers so a file written before the
// setting existed reads as the default, while a saved 0, false or 20 stays so.
// Theme follows the same rule: a missing key means ocean; invalid values
// remain errors at the service boundary.
type settingsFile struct {
	Appearance              string            `json:"appearance"`
	Language                string            `json:"language,omitempty"`
	Theme                   *model.ColorTheme `json:"theme,omitempty"`
	DelayTimeoutSeconds     int               `json:"delayTimeoutSeconds"`
	DelayTestURL            string            `json:"delayTestUrl,omitempty"`
	SubscriptionUpdateHours *int              `json:"subscriptionUpdateHours,omitempty"`
	SystemProxy             bool              `json:"systemProxy"`
	Tun                     bool              `json:"tun"`
	MenuBarSpeed            *bool             `json:"menuBarSpeed,omitempty"`
	WindowClarity           *int              `json:"windowClarity,omitempty"`
	GlobalShortcuts         bool              `json:"globalShortcuts,omitempty"`
	MCPEnabled              bool              `json:"mcpEnabled,omitzero"`
	MCPMode                 *model.MCPMode    `json:"mcpMode,omitempty"`
}

// LoadSettings returns the saved settings, and false when none were saved.
func (s *Store) LoadSettings() (model.Settings, bool, error) {
	path := filepath.Join(s.dir, settingsFileName)
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return model.Settings{}, false, nil
	}
	if err != nil {
		return model.Settings{}, false, fmt.Errorf("read settings (path=%q): %w", path, err)
	}
	var file settingsFile
	if err := json.Unmarshal(raw, &file); err != nil {
		return model.Settings{}, false, fmt.Errorf("parse settings (path=%q): %w", path, err)
	}
	updateHours := model.DefaultSubscriptionUpdateHours
	if file.SubscriptionUpdateHours != nil {
		updateHours = *file.SubscriptionUpdateHours
	}
	menuBarSpeed := model.DefaultMenuBarSpeed
	if file.MenuBarSpeed != nil {
		menuBarSpeed = *file.MenuBarSpeed
	}
	theme := model.ThemeOcean
	if file.Theme != nil {
		theme = *file.Theme
	}
	windowClarity := model.DefaultWindowClarity
	if file.WindowClarity != nil {
		windowClarity = *file.WindowClarity
	}
	mcpMode := model.MCPModeConfigure
	if file.MCPMode != nil {
		mcpMode = *file.MCPMode
	}
	return model.Settings{
		Appearance:              model.Appearance(file.Appearance),
		Language:                model.Language(file.Language),
		Theme:                   theme,
		DelayTimeoutSeconds:     file.DelayTimeoutSeconds,
		DelayTestURL:            file.DelayTestURL,
		SubscriptionUpdateHours: updateHours,
		SystemProxy:             file.SystemProxy,
		Tun:                     file.Tun,
		MenuBarSpeed:            menuBarSpeed,
		WindowClarity:           windowClarity,
		GlobalShortcuts:         file.GlobalShortcuts,
		MCPEnabled:              file.MCPEnabled,
		MCPMode:                 mcpMode,
	}, true, nil
}

// SaveSettings keeps settings for the next start.
func (s *Store) SaveSettings(settings model.Settings) error {
	updateHours, menuBarSpeed := settings.SubscriptionUpdateHours, settings.MenuBarSpeed
	windowClarity, theme := settings.WindowClarity, settings.Theme
	raw, err := json.Marshal(settingsFile{
		Appearance:              string(settings.Appearance),
		Language:                string(settings.Language),
		Theme:                   &theme,
		DelayTimeoutSeconds:     settings.DelayTimeoutSeconds,
		DelayTestURL:            settings.DelayTestURL,
		SubscriptionUpdateHours: &updateHours,
		SystemProxy:             settings.SystemProxy,
		Tun:                     settings.Tun,
		MenuBarSpeed:            &menuBarSpeed,
		WindowClarity:           &windowClarity,
		GlobalShortcuts:         settings.GlobalShortcuts,
		MCPEnabled:              settings.MCPEnabled,
		MCPMode:                 new(settings.MCPMode),
	})
	if err != nil {
		return fmt.Errorf("encode settings: %w", err)
	}
	return writeAtomic(filepath.Join(s.dir, settingsFileName), raw)
}
