package handler

import (
	"errors"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"hop/internal/model"
	"hop/internal/service"
	"hop/locales"
)

// appUpdateState is the version row's and the flyout's share of the app
// update check: whether this build can update itself, what was found, and
// how far a check or download has come.
type appUpdateState struct {
	enabled        bool
	disabledReason string
	checking       bool
	checked        bool
	updating       bool
	update         model.AppUpdate
	progressDone   int64
	progressTotal  int64
}

// beginAppCheck asks GitHub for a newer release in the background through
// mygo's updater. A check changes nothing on disk; its failure is shown
// like any other settings action. ErrUpdatesDisabled hides the check
// instead of raising a notice.
func (d *Dashboard) beginAppCheck() {
	s := &d.appUpdate
	if !s.enabled || s.checking || s.updating || d.controlsLocked() {
		return
	}
	s.checked = false
	s.checking = true
	ctx, win := d.opCtx, d.opWin
	go func() {
		update, err := d.services.AppUpdate.Check(ctx)
		win.Update(func() {
			s.checking = false
			if errors.Is(err, mygo.ErrUpdatesDisabled) {
				s.enabled = false
				s.disabledReason = d.services.AppUpdate.DisabledReason()
				return
			}
			if err != nil {
				d.fail(actionCheckAppUpdate, err)
				return
			}
			s.update = update
			s.checked = true
		})
	}()
}

// beginAppInstall downloads and installs the newest release through mygo's
// updater, which checks again first so an offer left from days ago never
// installs an older version. It reports the bytes downloaded, then relaunches
// with mygo's normal quit. Installation before the swap changes nothing; a
// failure leaves the app as it is and the offer in place, unless the feed no
// longer offers anything.
func (d *Dashboard) beginAppInstall() {
	s := &d.appUpdate
	if !s.enabled || s.updating || s.checking || !s.update.Available || d.controlsLocked() {
		return
	}
	s.updating = true
	s.progressDone, s.progressTotal = 0, 0
	ctx, win := d.opCtx, d.opWin
	go func() {
		err := d.services.AppUpdate.Install(ctx, func(downloaded int64, total int64) {
			win.Update(func() { s.progressDone, s.progressTotal = downloaded, total })
		})
		win.Update(func() {
			s.updating = false
			if errors.Is(err, service.ErrNoAppUpdate) {
				s.update = model.AppUpdate{}
			}
			if err != nil {
				d.fail(actionInstallAppUpdate, err)
				return
			}
			s.update = model.AppUpdate{}
			mygo.App.Relaunch()
		})
	}()
}

// appVersionRow is Hop's own row, laid out as the core's: the mark, the
// running version, and the update controls: 检查更新 when nothing newer is
// known, the new version and 更新并重启 when one is, and a progress bar while
// the download runs. A build that cannot update itself says why and offers
// neither button.
func (d *Dashboard) appVersionRow(c *ui.Context, t *ui.Theme) func() {
	s := &d.appUpdate
	return func() {
		version := d.appVersion
		if version == "" {
			version = locales.AppDevBuild()
		}
		ui.Column(c.Key("app-version")).Gap(gapSmall).Children(func() {
			ui.Row(c).Gap(gapMedium).AlignItems(ui.Center).Children(func() {
				accentTile(c, t, func() { hopMark(c, cardIconGlyph, solidInk(t.Accent), markRun{}) })
				ui.Column(c).Grow(1).Basis(0).Gap(gapLine).Children(func() {
					ui.Row(c).Gap(gapSmall).AlignItems(ui.Center).Children(func() {
						ui.Text(c, "Hop").FontSize(fontBody).FontWeight(weightSemibold)
						ui.Text(c, version).FontSize(fontBody).FontWeight(weightMedium).FontFeatures("tnum").TextColor(t.TextMuted)
					})
					switch {
					case !s.enabled && s.disabledReason != "":
						mutedText(c, t, s.disabledReason)
					case !s.enabled:
						mutedText(c, t, locales.AppUpdateBlocked())
					case s.update.Available:
						ui.Text(c, locales.AppUpdateNewVersion(s.update.Version)).FontSize(fontSecondary).FontWeight(weightMedium).
							TextColor(accentInk(t))
					case s.checked:
						mutedText(c, t, locales.CoreUpToDate())
					}
				})
				switch {
				case !s.enabled:
				case s.update.Available:
					label := locales.UpdateAndRestart()
					if s.updating {
						label = locales.Updating()
					}
					button(c, buttonSpec{label: label, style: primaryButton(t), busy: s.updating,
						disabled: d.controlsLocked()}, d.beginAppInstall)
				default:
					label := locales.CheckForUpdates()
					if s.checking {
						label = locales.Checking()
					}
					button(c, buttonSpec{label: label, icon: iconRefresh, style: mainSoftButton(t), busy: s.checking,
						disabled: d.controlsLocked()}, d.beginAppCheck)
				}
			})
			if s.updating && s.progressTotal > 0 {
				ratio := float32(s.progressDone) / float32(s.progressTotal)
				progressBar(c, t, max(0, min(1, ratio)), t.Accent)
			}
		})
	}
}
