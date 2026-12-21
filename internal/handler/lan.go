package handler

import (
	"context"
	"log/slog"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"hop/internal/model"
	"hop/locales"
)

const (
	// lanAuthTriggerURL is a plain HTTP page that reliably triggers a proxy
	// authentication prompt in mobile browsers when HTTPS connects hide or
	// repeatedly drop the dialog.
	lanAuthTriggerURL = "http://neverssl.com/"

	lanWarnFillAlpha   float32 = 0.08
	lanWarnBorderAlpha float32 = 0.28
)

// lanUIState is what the LAN rows show: the access as the service reports
// it, read again with the network so the addresses follow it.
type lanUIState struct {
	status model.LANStatus
	loaded bool
	busy   bool
}

// applyLANStatus shows status, or logs why it could not be read: the next
// read tries again.
func (d *Dashboard) applyLANStatus(status model.LANStatus, err error) {
	if err != nil {
		slog.Warn("could not read the LAN access", "error", err)
		return
	}
	d.lan.status, d.lan.loaded = status, true
}

// readLAN reads the LAN access once; the network watch keeps it current.
// Goroutine ownership: started by Start, it ends after one read.
func (d *Dashboard) readLAN(ctx context.Context, win Updater) {
	if d.services.LAN == nil {
		return
	}
	status, err := d.services.LAN.Status(ctx)
	win.Update(func() { d.applyLANStatus(status, err) })
}

// beginLAN makes the access enabled, with an account asked for or not, in the
// background, and keeps the choice for the next start once it took.
func (d *Dashboard) beginLAN(enabled bool, requireAccount bool) {
	l := &d.lan
	if l.busy || d.controlsLocked() || d.services.LAN == nil {
		return
	}
	l.busy = true
	ctx, win := d.opCtx, d.opWin
	go func() {
		err := d.services.LAN.Apply(ctx, enabled, requireAccount)
		var (
			status    model.LANStatus
			statusErr error
		)
		if err == nil && enabled {
			status, statusErr = d.services.LAN.Recheck(ctx)
		} else {
			status, statusErr = d.services.LAN.Status(ctx)
		}
		win.Update(func() {
			l.busy = false
			d.applyLANStatus(status, statusErr)
			if err != nil {
				d.fail(actionLAN, err)
				return
			}
			next := d.settings.settings
			next.AllowLAN, next.LANNoPassword = enabled, !requireAccount
			d.saveSettings(next)
			d.reloadViewAfterCore(ctx, win)
		})
	}()
}

// beginLANRecheck re-runs firewall detection for the shared LAN addresses.
func (d *Dashboard) beginLANRecheck() {
	l := &d.lan
	if l.busy || d.services.LAN == nil {
		return
	}
	l.busy = true
	ctx, win := d.opCtx, d.opWin
	go func() {
		status, statusErr := d.services.LAN.Recheck(ctx)
		win.Update(func() {
			l.busy = false
			d.applyLANStatus(status, statusErr)
		})
	}()
}

// beginLANReset gives the account a new password, in the background.
func (d *Dashboard) beginLANReset() {
	l := &d.lan
	if l.busy || d.controlsLocked() || d.services.LAN == nil {
		return
	}
	l.busy = true
	ctx, win := d.opCtx, d.opWin
	go func() {
		err := d.services.LAN.ResetAccount(ctx)
		status, statusErr := d.services.LAN.Status(ctx)
		win.Update(func() {
			l.busy = false
			d.applyLANStatus(status, statusErr)
			if err != nil {
				d.fail(actionLAN, err)
				return
			}
			d.reloadViewAfterCore(ctx, win)
		})
	}()
}

// reloadViewAfterCore reads the node view again after the core reloaded its
// config. It runs on the UI thread.
func (d *Dashboard) reloadViewAfterCore(ctx context.Context, win Updater) {
	d.invalidateRuleInspect()
	gen := d.nextViewGen()
	go d.loadView(ctx, win, gen)
}

// lanRows are the settings rows of the LAN access: the switch, and while it is
// on, whether an account is asked for, the address devices use (with firewall
// conflict guidance when blocked), and the account.
func (d *Dashboard) lanRows(c *ui.Context, t *ui.Theme) []func() {
	l := &d.lan
	locked := !l.loaded || l.busy || d.controlsLocked()
	asksAccount := l.status.Account != (model.LANCredential{})
	rows := []func(){func() {
		settingRow(c, t, locales.LanAllow(), locales.LanIntro(), func() {
			on := l.status.Enabled
			ui.Box(c).Disabled(locked).Children(func() {
				ui.Switch(c.Key("lan"), &on).Label(locales.LanAllow()).OnChange(func() {
					d.beginLAN(!l.status.Enabled, !d.settings.settings.LANNoPassword)
				})
			})
		})
	}}
	if !l.status.Enabled {
		return rows
	}
	rows = append(rows,
		func() {
			note := locales.LanAccountOn()
			if !asksAccount {
				note = locales.LanAccountOff()
			}
			settingRow(c, t, locales.LanRequireAccount(), note, func() {
				on := asksAccount
				ui.Box(c).Disabled(locked).Children(func() {
					ui.Switch(c.Key("lan-account"), &on).Label(locales.LanRequireAccount()).OnChange(func() {
						d.beginLAN(true, !asksAccount)
					})
				})
			})
		},
	)
	if !asksAccount {
		rows = append(rows, func() {
			ui.Text(c, locales.LanOpenWarning()).FontSize(fontSecondary).FontWeight(weightMedium).TextColor(textOn(t, t.Warning))
		})
	} else {
		rows = append(rows, func() {
			settingRow(c, t, locales.LanAuthTrigger(), locales.LanAuthTriggerNote(), func() {
				d.lanCopyValue(c, t, locales.LanAuthTrigger(), lanAuthTriggerURL)
			})
		})
	}
	rows = append(rows, func() {
		ui.Column(c.Key("lan-address-block")).Gap(gapMedium).Children(func() {
			settingRow(c, t, locales.LanAddress(), locales.LanProtocols(), func() { d.lanAddressList(c, t) })
			for _, conflict := range l.status.FirewallConflicts {
				d.lanFirewallConflictBox(c, t, conflict, locked)
			}
		})
	})
	if asksAccount {
		account := l.status.Account
		rows = append(rows, func() {
			settingRow(c, t, locales.LanAccount(), "", func() { d.lanCopyValue(c, t, locales.LanUsername(), account.Username) })
		}, func() {
			settingRow(c, t, locales.LanPassword(), "", func() {
				ui.Row(c).Gap(gapSmall).AlignItems(ui.Center).Children(func() {
					d.lanCopySecret(c, t, locales.LanPassword(), account.Password)
					ui.Box(c).Disabled(locked).Children(func() {
						button(c, buttonSpec{label: locales.LanResetPassword(), icon: iconRefresh, style: mainSoftButton(t)}, d.beginLANReset)
					})
				})
			})
		})
	}
	rows = append(rows, func() { mutedText(c, t, locales.LanFirewallNote()) })
	return rows
}

// lanAddressList shows each address a device can use, with a warning badge if
// the host firewall blocks it and its copy button, or that this computer is on
// no network.
func (d *Dashboard) lanAddressList(c *ui.Context, t *ui.Theme) {
	addresses := d.lan.status.Addresses
	if len(addresses) == 0 {
		mutedText(c, t, locales.LanNoNetwork())
		return
	}
	blocked := make(map[string]bool, len(d.lan.status.FirewallConflicts))
	for _, conflict := range d.lan.status.FirewallConflicts {
		blocked[conflict.Address] = true
	}
	ui.Column(c).Gap(gapSmall).AlignItems(ui.End).Children(func() {
		for _, address := range addresses {
			ui.Row(c.Key(address)).Gap(gapSmall).AlignItems(ui.Center).Children(func() {
				if blocked[address] {
					lanFirewallBadge(c, t)
				}
				d.lanCopyValue(c, t, locales.LanAddress(), address)
			})
		}
	})
}

func lanFirewallBadge(c *ui.Context, t *ui.Theme) {
	ink := textOn(t, t.Warning)
	ui.Row(c.Key("fw-badge")).Gap(gapLine).Height(heroDelayHeight).Padding(0, gapSmall).Radius(heroDelayHeight / 2).
		AlignItems(ui.Center).Background(t.Warning.Alpha(heroDelayFill)).Children(func() {
		ui.Icon(c, iconWarn).Width(iconInline).Height(iconInline).Shrink(0).TextColor(ink)
		ui.Text(c, locales.LanFirewallBlockedBadge()).FontSize(fontCaption).FontWeight(weightSemibold).TextColor(ink).NoWrap().
			Translate(0, -opticalLift)
	})
}

func lanFirewallProfileLabel(profile string) string {
	switch strings.ToLower(strings.TrimSpace(profile)) {
	case "public":
		return locales.LanFirewallProfilePublic()
	case "private":
		return locales.LanFirewallProfilePrivate()
	case "domain":
		return locales.LanFirewallProfileDomain()
	default:
		return profile
	}
}

func (d *Dashboard) lanFirewallConflictBox(c *ui.Context, t *ui.Theme, conflict model.LANFirewallConflict, locked bool) {
	profile := lanFirewallProfileLabel(conflict.Profile)
	iface := conflict.Interface
	if iface == "" {
		iface = conflict.Address
	}
	port := strconv.Itoa(conflict.Port)
	var title, guide string
	switch conflict.Reason {
	case model.LANFirewallBlockAllInbound:
		title = locales.LanFirewallBlockAllInbound(conflict.Address, iface, profile)
		guide = locales.LanFirewallBlockAllGuide(profile, iface, conflict.Subnet, port)
	case model.LANFirewallDefaultBlock:
		title = locales.LanFirewallDefaultBlock(port, conflict.Address, iface, profile)
		guide = locales.LanFirewallScopedGuide(iface, conflict.Subnet, port, profile)
	default:
		title = locales.LanFirewallBlockedByRule(port, conflict.Address, iface, profile)
		guide = locales.LanFirewallScopedGuide(iface, conflict.Subnet, port, profile)
	}
	warnInk := textOn(t, t.Warning)
	ui.Column(c.Key("fw-conflict-"+conflict.Address)).Gap(gapSmall).Padding(gapMedium).Radius(radiusControl).
		Background(t.Warning.Alpha(lanWarnFillAlpha)).Border(hairlineWidth, t.Warning.Alpha(lanWarnBorderAlpha)).Children(func() {
		ui.Row(c).Gap(gapSmall).AlignItems(ui.Start).Children(func() {
			ui.Icon(c, iconWarn).Width(iconLead).Height(iconLead).Shrink(0).TextColor(warnInk)
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(gapLine).Children(func() {
				ui.Text(c, title).FontSize(fontSecondary).FontWeight(weightSemibold).TextColor(warnInk)
				if len(conflict.BlockingRules) > 0 {
					mutedText(c, t, locales.LanFirewallBlockingRules(strings.Join(conflict.BlockingRules, ", ")))
				}
				mutedText(c, t, guide)
			})
		})
		if conflict.AllowCommand != "" {
			ui.Column(c.Key("cmd")).Padding(gapSmall, 10).Radius(radiusControl).Background(t.Text.Alpha(softFillAlpha)).Children(func() {
				ui.Text(c, conflict.AllowCommand).Font("monospace").FontSize(fontCaption).TextColor(t.Text).Selectable()
			})
			ui.Row(c.Key("actions")).Gap(gapSmall).AlignItems(ui.Center).Children(func() {
				button(c, buttonSpec{label: locales.LanFirewallCopyCommand(), icon: iconCopy, style: mainSoftButton(t)}, func() {
					c.WriteClipboard(conflict.AllowCommand)
					c.Toast(locales.LanFirewallCommandCopied())
				})
				ui.Box(c).Disabled(locked).Children(func() {
					button(c, buttonSpec{label: locales.LanFirewallRecheck(), icon: iconRefresh, style: mainSoftButton(t), busy: d.lan.busy}, d.beginLANRecheck)
				})
			})
		} else {
			ui.Row(c.Key("actions")).Gap(gapSmall).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Disabled(locked).Children(func() {
					button(c, buttonSpec{label: locales.LanFirewallRecheck(), icon: iconRefresh, style: mainSoftButton(t), busy: d.lan.busy}, d.beginLANRecheck)
				})
			})
		}
	})
}

// lanCopyValue shows value in the monospace face, with a button that copies it.
func (d *Dashboard) lanCopyValue(c *ui.Context, t *ui.Theme, what string, value string) {
	lanValueRow(c, t, what, value, func() {
		c.WriteClipboard(value)
		c.Toast(locales.Copied() + what)
	})
}

// lanCopySecret is lanCopyValue for the password: the copy is marked
// confidential, so clipboard managers and the system's clipboard history
// leave it out and it stays off the user's other devices.
func (d *Dashboard) lanCopySecret(c *ui.Context, t *ui.Theme, what string, value string) {
	lanValueRow(c, t, what, value, func() {
		if err := mygo.Clipboard.Write(transfer.TextData(value), mygo.ClipboardOptions{Concealed: true}); err != nil {
			d.fail(actionCopyLANPassword, err)
			return
		}
		c.Toast(locales.Copied() + what)
	})
}

// lanValueRow shows value in the monospace face, with a button that runs onCopy.
func lanValueRow(c *ui.Context, t *ui.Theme, what string, value string, onCopy func()) {
	ui.Row(c.Key(what + value)).Gap(gapSmall).AlignItems(ui.Center).Children(func() {
		ui.Text(c, value).Font("monospace").FontSize(fontSecondary).FontWeight(weightMedium).NoWrap()
		button(c, buttonSpec{label: locales.Copy(), style: mainSoftButton(t)}, onCopy)
	})
}
