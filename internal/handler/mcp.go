package handler

import (
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"hop/internal/model"
	"hop/internal/service"
	"hop/locales"
)

const (
	mcpModeSwitchWidth float32 = 84
	mcpTokenTailChars          = 4
)

type mcpUIState struct {
	status    model.MCPStatus
	loaded    bool
	busy      bool
	modeIndex int
}

func mcpModeLabels() []string {
	return []string{locales.McpModeReadOnly(), locales.McpModeConfigure()}
}

func newMCPUIState(status model.MCPStatus) mcpUIState {
	idx := slices.Index(service.MCPModes, status.Mode)
	if idx < 0 {
		idx = 1
	}
	return mcpUIState{
		status:    status,
		loaded:    true,
		modeIndex: idx,
	}
}

func (d *Dashboard) applyMCPStatus(status model.MCPStatus) {
	d.mcp.status = status
	d.mcp.loaded = true
	if idx := slices.Index(service.MCPModes, status.Mode); idx >= 0 {
		d.mcp.modeIndex = idx
	}
}

func mcpModeLabel(mode string) string {
	switch mode {
	case model.ModeGlobal:
		return locales.ModeGlobal()
	case model.ModeRule:
		return locales.ModeRule()
	case model.ModeDirect:
		return locales.RouteDirect()
	default:
		return mode
	}
}

func mcpProviderKindLabel(kind string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case model.ProviderKindProxy:
		return locales.McpProviderProxy(), true
	case model.ProviderKindRule:
		return locales.McpProviderRule(), true
	default:
		return "", false
	}
}

func mcpChangeSummary(change model.MCPChangeEvent) string {
	fields := change.Fields
	switch change.Action {
	case model.MCPChangeSelectProxy:
		return locales.McpChangeSelectProxy(fields.Group, fields.Proxy)
	case model.MCPChangeResetProxyGroup:
		return locales.McpChangeResetProxyGroup(fields.Group)
	case model.MCPChangeSetMode:
		return locales.McpChangeSetMode(mcpModeLabel(fields.Mode))
	case model.MCPChangeUpsertCustomRules:
		return locales.McpChangeUpsertCustomRules(fields.Added, fields.Updated)
	case model.MCPChangeDeleteCustomRules:
		return locales.McpChangeDeleteCustomRules(fields.Count)
	case model.MCPChangeSetCustomRuleEnabled:
		return locales.McpChangeSetCustomRuleEnabled()
	case model.MCPChangeReorderCustomRules:
		return locales.McpChangeReorderCustomRules()
	case model.MCPChangeUpdateFakeIP:
		return locales.McpChangeUpdateFakeIP()
	case model.MCPChangeUpdateProxyBypass:
		return locales.McpChangeUpdateProxyBypass()
	case model.MCPChangeSetProxyPort:
		return locales.McpChangeSetProxyPort(fields.Port)
	case model.MCPChangeUseSubscription:
		return locales.McpChangeUseSubscription()
	case model.MCPChangeUpdateSubscription:
		return locales.McpChangeUpdateSubscription(fields.Name)
	case model.MCPChangeRefreshSubscriptions:
		if fields.All {
			return locales.McpChangeRefreshAllSubscriptions()
		}
		return locales.McpChangeRefreshSubscription()
	case model.MCPChangeUpdateProviders:
		if fields.Name != "" {
			if label, ok := mcpProviderKindLabel(fields.Kind); ok {
				return locales.McpChangeUpdateProvider(label, fields.Name)
			}
			return locales.McpChangeUpdateProviderUnnamed(fields.Name)
		}
		return locales.McpChangeUpdateProviders(fields.Count)
	case model.MCPChangeUpdateSettings:
		return locales.McpChangeUpdateSettings()
	default:
		return ""
	}
}

// HandleMCPChange syncs dashboard UI state on the UI thread after an MCP write
// tool modifies Hop's runtime or persisted state.
func (d *Dashboard) HandleMCPChange(ev model.MCPChangeEvent) {
	ctx, win := d.opCtx, d.opWin
	if ctx == nil || win == nil {
		return
	}
	win.Update(func() {
		switch ev.Kind {
		case model.MCPChangeProxies, model.MCPChangeMode:
			d.reloadViewAfterCore(ctx, win)
		case model.MCPChangeCustomRules:
			go d.loadRules(ctx, win)
			d.reloadViewAfterCore(ctx, win)
		case model.MCPChangeSubscriptions:
			go d.loadSubscriptions(ctx, win)
			d.reloadViewAfterCore(ctx, win)
		case model.MCPChangeFakeIP:
			if d.services.FakeIP != nil {
				d.fakeIP.names = d.services.FakeIP.List()
			}
			d.reloadViewAfterCore(ctx, win)
		case model.MCPChangeProxyBypass:
			if d.services.SystemProxy != nil {
				d.proxyBypass.entries = d.services.SystemProxy.BypassList()
			}
		case model.MCPChangePort:
			if d.services.Port != nil {
				d.port.input = strconv.Itoa(d.services.Port.Current())
			}
			if d.services.SystemProxy != nil {
				go func() {
					status, statusErr := d.services.SystemProxy.Status(ctx)
					if statusErr == nil {
						win.Update(func() { d.applyProxyStatus(status, nil) })
					}
				}()
			}
			go d.readLAN(ctx, win)
			d.reloadViewAfterCore(ctx, win)
		case model.MCPChangeSettings:
			if d.services.Settings != nil {
				if loaded, err := d.services.Settings.Load(); err == nil {
					prev := d.settings.settings
					d.settings = newSettingsState(loaded)
					mygo.Theme.SetSource(AppearanceSource(loaded))
					if loaded.Language != prev.Language {
						mygo.App.SetLocale(string(loaded.Language))
						d.reloadViewAfterCore(ctx, win)
					}
					if d.onTrayChange != nil && (loaded.MenuBarSpeed != prev.MenuBarSpeed || loaded.Language != prev.Language) {
						d.onTrayChange()
					}
				}
			}
		case model.MCPChangeProviders:
			d.invalidateRuleInspect()
		}
		if summary := mcpChangeSummary(ev); summary != "" {
			d.pendingToast = locales.McpChangedToast(summary)
		}
	})
}

func (d *Dashboard) beginMCPApply(enabled bool, mode model.MCPMode) {
	m := &d.mcp
	if m.busy || d.services.MCP == nil {
		return
	}
	m.busy = true
	ctx, win := d.opCtx, d.opWin
	go func() {
		status, err := d.services.MCP.Apply(ctx, enabled, mode)
		win.Update(func() {
			m.busy = false
			d.applyMCPStatus(status)
			if err != nil {
				d.fail(actionMCP, err)
				return
			}
			next := d.settings.settings
			next.MCPEnabled = status.Enabled
			next.MCPMode = status.Mode
			d.saveSettings(next)
		})
	}()
}

func (d *Dashboard) beginMCPResetToken() {
	m := &d.mcp
	if m.busy || d.services.MCP == nil {
		return
	}
	m.busy = true
	ctx, win := d.opCtx, d.opWin
	go func() {
		status, err := d.services.MCP.ResetToken(ctx)
		win.Update(func() {
			m.busy = false
			d.applyMCPStatus(status)
			if err != nil {
				d.fail(actionMCP, err)
				return
			}
			d.pendingToast = locales.McpTokenResetDone()
		})
	}()
}

func (d *Dashboard) copyMCPSecret(c *ui.Context, value string, toast string) {
	if err := mygo.Clipboard.Write(transfer.TextData(value), mygo.ClipboardOptions{Concealed: true}); err != nil {
		d.fail(actionCopyMCPToken, err)
		return
	}
	c.Toast(toast)
}

func maskedMCPToken(token string) string {
	if len(token) <= mcpTokenTailChars {
		return "••••••••"
	}
	return "••••••••" + token[len(token)-mcpTokenTailChars:]
}

func (d *Dashboard) mcpRows(c *ui.Context, t *ui.Theme) []func() {
	m := &d.mcp
	locked := !m.loaded || m.busy
	st := m.status

	rows := []func(){func() {
		settingRow(c, t, locales.McpEnable(), locales.McpEnableNote(), func() {
			on := st.Enabled
			ui.Box(c).Disabled(locked).Children(func() {
				ui.Switch(c.Key("mcp-enable"), &on).Label(locales.McpEnable()).OnChange(func() {
					d.beginMCPApply(!st.Enabled, st.Mode)
				})
			})
		})
	}}
	if st.Error != "" {
		rows = append(rows, func() {
			warnInk := textOn(t, t.Warning)
			ui.Row(c.Key("mcp-error")).Gap(gapSmall).Padding(gapMedium).Radius(radiusControl).
				Background(t.Warning.Alpha(lanWarnFillAlpha)).Border(hairlineWidth, t.Warning.Alpha(lanWarnBorderAlpha)).
				AlignItems(ui.Start).Children(func() {
				ui.Icon(c, iconWarn).Width(iconLead).Height(iconLead).Shrink(0).TextColor(warnInk)
				ui.Text(c, st.Error).FontSize(fontSecondary).TextColor(warnInk).Grow(1).Basis(0).MinWidth(0)
			})
		})
	}
	if !st.Enabled {
		return rows
	}

	modeNote := locales.McpModeConfigureNote()
	if st.Mode == model.MCPModeReadOnly {
		modeNote = locales.McpModeReadOnlyNote()
	}
	rows = append(rows,
		func() {
			settingRow(c, t, locales.McpAccess(), modeNote, func() {
				ui.Box(c).Disabled(locked).Children(func() {
					slidingSwitch(c, "mcp-mode", &m.modeIndex, mcpModeLabels(), pageSwitchStyle(t, mcpModeSwitchWidth), func(i int) {
						d.beginMCPApply(true, service.MCPModes[i])
					})
				})
			})
		},
		func() {
			settingRow(c, t, locales.McpEndpoint(), locales.McpEndpointNote(), func() {
				lanValueRow(c, t, locales.McpEndpoint(), st.Endpoint, func() {
					c.WriteClipboard(st.Endpoint)
					c.Toast(locales.McpEndpointCopied())
				})
			})
		},
		func() {
			settingRow(c, t, locales.McpToken(), locales.McpTokenNote(), func() {
				ui.Row(c).Gap(gapSmall).AlignItems(ui.Center).Children(func() {
					ui.Text(c, maskedMCPToken(st.Token)).Font("monospace").FontSize(fontSecondary).FontWeight(weightMedium).NoWrap()
					button(c, buttonSpec{label: locales.Copy(), style: mainSoftButton(t)}, func() {
						d.copyMCPSecret(c, st.Token, locales.McpTokenCopied())
					})
					ui.Box(c).Disabled(locked).Children(func() {
						button(c, buttonSpec{label: locales.McpResetToken(), icon: iconRefresh, style: mainSoftButton(t), busy: m.busy}, d.beginMCPResetToken)
					})
				})
			})
		},
		func() {
			settingRow(c, t, locales.McpConnect(), locales.McpConnectNote(), func() {
				ui.Row(c).Gap(gapSmall).AlignItems(ui.Center).Children(func() {
					button(c, buttonSpec{label: locales.McpCopyJson(), icon: iconCopy, style: mainSoftButton(t)}, func() {
						d.copyMCPSecret(c, service.MCPClientConfigJSON(st.Endpoint, st.Token), locales.McpJsonCopied())
					})
					button(c, buttonSpec{label: locales.McpCopyClaude(), icon: iconTerminal, style: mainSoftButton(t)}, func() {
						d.copyMCPSecret(c, service.MCPClaudeCodeCommand(st.Endpoint, st.Token), locales.McpClaudeCopied())
					})
				})
			})
		},
		func() { mutedText(c, t, locales.McpBoundaryNote()) },
	)
	return rows
}
