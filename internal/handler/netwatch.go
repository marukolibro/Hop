package handler

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"hop/internal/model"
)

const (
	// netStateActiveEvery is how often the system proxy and TUN routes are
	// polled while the window or menu bar flyout is visible, or while
	// attempting to reconnect to an unreachable core.
	netStateActiveEvery = 3 * time.Second
	// netStateHiddenEvery relaxes polling while Hop sits hidden in the menu
	// bar with a healthy core, reducing background scutil/netstat spawns.
	// OS network-change notifications still trigger immediate recovery.
	netStateHiddenEvery = 12 * time.Second
)

// watchNetState keeps the system proxy and TUN pills on what the system holds
// now, and on the same beat asks again for a core Hop could not reach. A read
// that fails is logged, not shown: the next one tries again, and the actions
// themselves report their own failures. A pill whose change is running keeps
// its state until the change reports. UI updates are dispatched only when a
// value actually changed or a reconnect check is due. Goroutine ownership:
// started by Start, it ends when ctx is cancelled.
func (d *Dashboard) watchNetState(ctx context.Context, win Updater) {
	var (
		hasProxy, hasTun, hasLAN bool
		lastProxy                model.SystemProxyStatus
		lastTun                  model.TunStatus
		lastLAN                  model.LANStatus
	)
	timer := time.NewTimer(d.netStateInterval())
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		proxy, proxyErr := d.services.SystemProxy.Status(ctx)
		tun, tunErr := d.services.Tun.Status(ctx)
		if proxyErr != nil {
			slog.Warn("could not read the system proxy", "error", proxyErr)
		}
		if tunErr != nil {
			slog.Warn("could not read the TUN state", "error", tunErr)
		}
		var (
			readLAN   bool
			lanStatus model.LANStatus
			lanErr    error
		)
		if d.services.LAN != nil && d.winVisible.Load() && d.uiPage.Load() == pageSettings {
			readLAN = true
			lanStatus, lanErr = d.services.LAN.Status(ctx)
		}

		proxyChanged := proxyErr == nil && (!hasProxy || proxy != lastProxy)
		tunChanged := tunErr == nil && (!hasTun || tun != lastTun)
		lanChanged := readLAN && lanErr == nil && (!hasLAN || !lanStatusEqual(lanStatus, lastLAN))
		if proxyErr == nil {
			lastProxy, hasProxy = proxy, true
		}
		if tunErr == nil {
			lastTun, hasTun = tun, true
		}
		if readLAN && lanErr == nil {
			lastLAN, hasLAN = lanStatus, true
		}

		needReconnect := d.coreFailed.Load()
		if proxyChanged || tunChanged || lanChanged || needReconnect || (readLAN && lanErr != nil) {
			win.Update(func() {
				d.applyNetState(proxy, proxyErr, tun, tunErr)
				if readLAN && !d.lan.busy {
					d.applyLANStatus(lanStatus, lanErr)
				}
				d.considerReconnect(ctx, win)
			})
		}
		timer.Reset(d.netStateInterval())
	}
}

func (d *Dashboard) netStateInterval() time.Duration {
	if d.winVisible.Load() || d.panelOpen.Load() || d.coreFailed.Load() {
		return netStateActiveEvery
	}
	return netStateHiddenEvery
}

func lanStatusEqual(a, b model.LANStatus) bool {
	return a.Enabled == b.Enabled &&
		a.Account == b.Account &&
		slices.Equal(a.Addresses, b.Addresses) &&
		slices.EqualFunc(a.FirewallConflicts, b.FirewallConflicts, lanFirewallConflictEqual)
}

func lanFirewallConflictEqual(a, b model.LANFirewallConflict) bool {
	return a.Address == b.Address &&
		a.Interface == b.Interface &&
		a.Subnet == b.Subnet &&
		a.Profile == b.Profile &&
		a.Port == b.Port &&
		a.Program == b.Program &&
		a.Reason == b.Reason &&
		a.AllowCommand == b.AllowCommand &&
		slices.Equal(a.BlockingRules, b.BlockingRules)
}

// applyNetState shows what one read found, leaving any pill whose change is
// running as it is.
func (d *Dashboard) applyNetState(proxy model.SystemProxyStatus, proxyErr error, tun model.TunStatus, tunErr error) {
	if proxyErr == nil && !d.sysProxy.busy {
		d.applyProxyStatus(proxy, nil)
	}
	if tunErr == nil && !d.tun.busy {
		d.applyTunStatus(tun)
	}
}
