package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"hop/config"
	"hop/internal/handler"
	"hop/internal/mcp"
	"hop/internal/repository/appupdate"
	"hop/internal/repository/corerelease"
	"hop/internal/repository/corestore"
	"hop/internal/repository/exitip"
	"hop/internal/repository/geodata"
	"hop/internal/repository/helper"
	"hop/internal/repository/lan"
	"hop/internal/repository/logfile"
	"hop/internal/repository/mcpauth"
	"hop/internal/repository/mcpclient"
	"hop/internal/repository/mihomo"
	"hop/internal/repository/procmem"
	"hop/internal/repository/profile"
	"hop/internal/repository/routetable"
	"hop/internal/repository/subscription"
	"hop/internal/repository/sysproxy"
	"hop/internal/repository/unlock"
	"hop/internal/repository/zoneinfo"
	"hop/internal/service"
	"hop/locales"
)

const (
	controllerTimeout = 5 * time.Second
	downloadTimeout   = 30 * time.Second
	// validationTimeout bounds one config check: the first may have to download
	// geodata.
	validationTimeout = 30 * time.Second
	// geodataDownloadTimeout bounds the two rule databases, which are a few
	// megabytes through Hop's own proxy.
	geodataDownloadTimeout = 2 * time.Minute
	// quitReleaseTimeout bounds clearing the system proxy and stopping the
	// helper's core at quit.
	quitReleaseTimeout = 10 * time.Second
	// helperCallTimeout bounds one request to the privileged helper; a
	// start waits for the core's controller, which can take seconds, and an
	// install asks GitHub for the release's digest, with retries.
	helperCallTimeout = 60 * time.Second
	// geodataHelperTimeout bounds giving the helper new geodata, which
	// restarts its core once the ports are free again.
	geodataHelperTimeout = 90 * time.Second
	// logFileName, logFileBytes and logFileCount keep the log to a few
	// megabytes: the newest file and two older ones.
	logFileName          = "hop.log"
	logFileBytes   int64 = 2 << 20
	logFileCount         = 3
	bindAddress          = "127.0.0.1"
	coreLogLevel         = "info"
	bootstrapGroup       = "Hop"

	// windowMaterial is the native material behind the main window on
	// macOS. Change it here to try another.
	windowMaterial = mygo.VibrancyUnderWindow
	// windowsMaterial is the system backdrop behind the main window on
	// Windows 11. Mica only tints with the wallpaper and costs the GPU
	// nothing; the wallpaper bitmap and veil sit above it.
	windowsMaterial = mygo.VibrancyMica

	// trafficLightX and trafficLightY place the close button's top-left
	// corner so the traffic lights centre on the header's 60 DIP row.
	trafficLightX = 20
	trafficLightY = 23
)

// startupError is a failure before the window could open. Nothing else
// would tell the user why Hop vanished, so main shows it in a dialog.
type startupError struct{ err error }

func (e startupError) Error() string { return e.err.Error() }
func (e startupError) Unwrap() error { return e.err }

func run() (err error) {
	// uiStarted is set once the app's run loop takes over; an error before
	// that is a startupError.
	uiStarted := false
	defer func() {
		if err != nil && !uiStarted {
			err = startupError{err: err}
		}
	}()
	instance, err := config.ResolveInstance(mygo.IsDev())
	if err != nil {
		return err
	}
	// On Windows and Linux a deep link launches a second process; forward its
	// arguments to the running release instance and exit cleanly before opening
	// logs or ports. Dev instances stay independent so they run beside release.
	if !instance.IsDev && !mygo.App.RequestSingleInstanceLock() {
		return nil
	}
	userConfigDir, err := os.UserConfigDir()
	if err != nil {
		return fmt.Errorf("locate user config dir: %w", err)
	}
	resourcesDir, err := mygo.App.Path(mygo.PathResources)
	if err != nil {
		return fmt.Errorf("locate app resources: %w", err)
	}
	cfg, err := config.Load(instance, userConfigDir, resourcesDir)
	if err != nil {
		return err
	}
	logs, err := logfile.Open(cfg.LogDir, logFileName, logFileBytes, logFileCount)
	if err != nil {
		return err
	}
	defer logs.Close()
	// Hop's own log goes to the file as well as the console. The core's goes
	// there too, warnings and errors only: the Logs page shows the rest live.
	slog.SetDefault(slog.New(slog.NewTextHandler(io.MultiWriter(os.Stderr, logs), nil)))
	cfg.CoreOutput = io.MultiWriter(os.Stderr, logfile.NewWarningsOnly(logs))
	// appGeodataDir is Hop's own copy of the geo databases: updates write
	// there, never into the app bundle, and the helper is seeded from it.
	appGeodataDir := filepath.Join(cfg.AppDir, "geodata")
	validateDir := filepath.Join(cfg.AppDir, "validate")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	store, err := profile.NewStore(cfg.AppDir)
	if err != nil {
		return err
	}
	// The proxy port is the one the user chose, if any; everything below
	// reads it from portState, which the port service moves while Hop runs.
	ownPorts, err := cfg.OwnPorts()
	if err != nil {
		return err
	}
	mixedPort, err := service.StartupMixedPort(store, cfg.MixedPort, ownPorts)
	if err != nil {
		return err
	}
	cfg.MixedPort = mixedPort
	if instance.IsDev {
		slog.Info("starting isolated development instance", "appDir", cfg.AppDir, "mixedPort", cfg.MixedPort, "controller", cfg.ControllerAddr)
	}
	portState := service.NewMixedPortState(mixedPort)
	traffic, err := service.NewTrafficService(store)
	if err != nil {
		return err
	}
	traffic.Start(ctx)
	// The version in mygo.json, which mygo's updater compares with the
	// release and the settings row shows.
	appVersion := mygo.App.Version()
	mode, err := service.StartupMode(store)
	if err != nil {
		return err
	}
	settings := service.RuntimeSettings{
		MixedPort:          cfg.MixedPort,
		ControllerAddr:     cfg.ControllerAddr,
		ControllerSecret:   cfg.Secret,
		BindAddress:        bindAddress,
		LogLevel:           coreLogLevel,
		BootstrapGroupName: bootstrapGroup,
		Mode:               mode,
		NodeDNSListen:      cfg.NodeDNSAddr,
	}
	client := mihomo.NewClient(cfg.ControllerAddr, cfg.Secret, mihomo.ConfigPath(cfg.HomeDir), &http.Client{}, controllerTimeout)
	helperClient, geodataHelper, helperInstaller := helperAccess(instance)
	tunFlag := service.NewTunFlag()
	// Once the helper is installed the core runs under it, TUN on or off.
	helperCore := service.NewHelperCoreFlag()
	lanState := service.NewLANState()
	fakeIPState := service.NewFakeIPExceptionsState()
	if err := service.StartupFakeIPExceptions(store, fakeIPState); err != nil {
		return err
	}
	profiles := service.NewSubscriptionService(
		subscription.NewFetcher(subscription.NewDirectClient(downloadTimeout)),
		store,
		// The custom rules go ahead of every config the service builds.
		store,
		// Configs go to whichever core serves the controller: the helper's
		// once the core runs there, Hop's own otherwise.
		service.NewCoreApplier(client, helperClient, helperCore),
		// Config checks borrow the core's own -t, in an isolated directory.
		mihomo.NewConfigValidator(cfg.MihomoBinary, validateDir, validationTimeout),
		client,
		settings,
		tunFlag,
		lanState,
		portState,
		fakeIPState,
	)

	settingsService := service.NewSettingsService(store)
	userSettings, err := settingsService.Load()
	if err != nil {
		return err
	}
	mygo.Theme.SetSource(handler.AppearanceSource(userSettings))
	// The core would download geodata through the network on first use,
	// which is slow and can fail where GitHub cannot be reached; what ships
	// with the app is seeded in first, and only when missing. Hop keeps its
	// own copy under the app dir: updates write there, never into the app
	// bundle, and the helper is seeded from it too.
	// The config checks run the core in a directory of their own, and a
	// config with GEOSITE or GEOIP rules (Hop's rule template has both) makes
	// even -t load the databases: seed that directory too.
	if err := mihomo.SeedGeodata(filepath.Join(resourcesDir, "geodata"), appGeodataDir); err != nil {
		return err
	}
	for _, dir := range []string{cfg.HomeDir, validateDir} {
		if err := mihomo.SeedGeodata(appGeodataDir, dir); err != nil {
			return err
		}
	}
	runner := mihomo.NewRunner(ctx, cfg, client)

	coreService := service.NewCoreService(
		client,
		corerelease.NewSource(hopProxyClient(portState), corerelease.ReleasesAPI),
		corestore.New(cfg.AppDir),
		runner,
		mihomo.NewCoreChecker(validateDir, validationTimeout),
		profiles,
		helperClient,
		cfg.MihomoBinary,
		cfg.BundledBinary,
		cfg.CoreOrigin,
		helperCore,
		portState,
	)

	// The LAN access the user left on is part of the first config the core
	// starts with.
	activeCoreBinary := func() string {
		if helperCore.On() {
			return helper.CorePath
		}
		return coreService.Binary()
	}
	lanService := service.NewLANService(lanState, lan.NewCredentials(cfg.AppDir), lan.Source{}, lan.FirewallInspector{}, activeCoreBinary, profiles, portState)
	if err := lanService.Prepare(userSettings.AllowLAN, !userSettings.LANNoPassword); err != nil {
		return err
	}

	appUpdateService := service.NewAppUpdateService(appUpdateSource(portState))
	customRulesService := service.NewCustomRulesService(store, profiles, client)
	fakeIPService := service.NewFakeIPExceptionsService(fakeIPState, store, profiles, tunFlag)
	geodataService := service.NewGeodataService(
		geodata.NewSource(geodataDownloadClient(portState), geodata.DefaultBaseURL),
		mihomo.NewConfigValidator(cfg.MihomoBinary, validateDir, validationTimeout),
		profiles,
		store,
		geodataHelper,
		runner,
		helperCore,
		profiles,
		appGeodataDir,
		cfg.HomeDir,
		validateDir,
	)
	systemProxy := service.NewSystemProxyService(sysproxy.New(), store, bindAddress, portState)
	if err := systemProxy.LoadBypass(); err != nil {
		return err
	}
	helperTool, toolErr := helper.BundledToolPath(resourcesDir)
	if toolErr != nil {
		// The app runs without TUN; turning it on then fails, naming what
		// is missing.
		slog.Warn("this build ships no helper binary; TUN stays unavailable", "error", toolErr)
	}
	tun := service.NewTunService(
		helperClient,
		helperInstaller,
		routetable.Reader{},
		runner,
		profiles,
		mihomo.NewConfigValidator(cfg.MihomoBinary, validateDir, validationTimeout),
		coreService,
		portState,
		cfg.BundledBinary,
		appGeodataDir,
		helperTool,
		tunFlag,
		helperCore,
		client,
	)
	// Apps must not be left sending traffic to a core that is gone. This runs
	// in OnQuit, which mygo fires before it starts a Relaunch: App.Run returns
	// only after finish, so the old core and proxy must be released here for
	// the new instance to find their ports free. The defer covers a Run that
	// returns without finish (and an early error after a helper core started).
	var (
		releaseOnce sync.Once
		mcpService  *service.MCPService
		coreDone    = make(chan struct{})
	)
	close(coreDone)
	release := func() {
		releaseOnce.Do(func() {
			releaseCtx, releaseDone := context.WithTimeout(context.Background(), quitReleaseTimeout)
			if mcpService != nil {
				if err := mcpService.Shutdown(releaseCtx); err != nil {
					slog.Warn("could not stop local MCP server at quit", "error", err)
				}
			}
			if err := systemProxy.Disable(releaseCtx); err != nil {
				slog.Error("could not clear the system proxy at quit", "error", err)
			}
			// Cancel background watchers and wait for any in-flight core
			// startup goroutine before stopping the helper's core or runner so
			// quitting mid-launch never races Start against Stop.
			cancel()
			select {
			case <-coreDone:
			case <-releaseCtx.Done():
				slog.Warn("timed out waiting for core startup to finish at quit")
			}
			if err := tun.Release(releaseCtx); err != nil {
				slog.Error("could not stop the helper's core at quit", "error", err)
			}
			releaseDone()
			if err := runner.Stop(); err != nil {
				slog.Warn("mihomo did not exit cleanly", "error", err)
			}
			if err := traffic.Flush(); err != nil {
				slog.Error("could not save traffic history at quit", "error", err)
			}
		})
	}
	mygo.App.OnQuit(release)
	defer release()

	portService := service.NewMixedPortService(portState, store, mihomo.PortProbe{}, profiles, systemProxy, runner, ownPorts)
	proxyService := service.NewProxyService(client)
	modeService := service.NewModeService(client, store)
	modeService.SetRuntimeLocker(profiles)
	monitorService := service.NewMonitorService(client, procmem.Reader{})
	ruleInspectService := service.NewRuleInspectService(client)
	unlockService := service.NewUnlockService(unlockRouted(portState, client))

	mcpTokenState := service.NewMCPTokenState()
	mcpServer := mcp.NewServer(mcp.Deps{
		Proxies:       proxyService,
		Modes:         modeService,
		Subscriptions: profiles,
		Rules:         customRulesService,
		RuleInspect:   ruleInspectService,
		Monitor:       monitorService,
		Traffic:       traffic,
		Core:          coreService,
		Settings:      settingsService,
		Geodata:       geodataService,
		FakeIP:        fakeIPService,
		SystemProxy:   systemProxy,
		Tun:           tun,
		Unlock:        unlockService,
		LAN:           lanService,
		Port:          portService,
		AppVersion:    appVersion,
		IsDev:         instance.IsDev,
		ProxyHost:     bindAddress,
		GOOS:          runtime.GOOS,
	}, mcpTokenState.Verify, nil)
	mcpService = service.NewMCPService(mcpauth.NewStore(cfg.AppDir), mcpTokenState, mcpServer, cfg.MCPAddr)
	if homeDir, homeErr := os.UserHomeDir(); homeErr == nil {
		mcpService.SetClientStore(mcpclient.NewStore(homeDir, userConfigDir, runtime.GOOS))
	} else {
		slog.Warn("could not locate user home dir for MCP client auto-setup", "error", homeErr)
	}
	if err := mcpService.Startup(ctx, userSettings.MCPEnabled, userSettings.MCPMode); err != nil {
		slog.Error("could not prepare local MCP server", "error", err)
	}

	dashboard := handler.NewDashboard(handler.Services{
		Proxies:       proxyService,
		Subscriptions: profiles,
		Modes:         modeService,
		Monitor:       monitorService,
		Traffic:       traffic,
		Core:          coreService,
		Settings:      settingsService,
		Geodata:       geodataService,
		Rules:         customRulesService,
		RuleInspect:   ruleInspectService,
		FakeIP:        fakeIPService,
		AppUpdate:     appUpdateService,
		SystemProxy:   systemProxy,
		Tun:           tun,
		LoginItem:     loginItemFor(instance),
		Folders:       mygo.Shell,
		LogDir:        cfg.LogDir,
		ExitIP:        service.NewExitIPService(exitip.NewClient(exitip.TraceURL, hopProxyClient(portState))),
		Place:         service.NewPlaceService(zoneinfo.New()),
		Unlock:        unlockService,
		LAN:           lanService,
		Port:          portService,
		MCP:           mcpService,
	}, bindAddress, userSettings, appVersion)
	mcpServer.SetOnChange(dashboard.HandleMCPChange)
	dashboard.SetDevInstance(instance.IsDev)
	// The dashboard hears what supervision does after a crash before the
	// core starts, so the first crash cannot go unreported.
	runner.OnRestart(dashboard.ReportCoreRestart)

	// Start the core (under the helper or directly) in the background so the
	// native window opens immediately in the connecting state.
	coreReady := make(chan error, 1)
	coreReadyDone := make(chan struct{})
	var coreStartErr atomic.Pointer[error]
	coreDone = make(chan struct{})
	dashboard.SetCoreReady(coreReady)
	mcpServer.SetCoreReady(func(waitCtx context.Context) error {
		select {
		case <-coreReadyDone:
			if p := coreStartErr.Load(); p != nil && *p != nil {
				return *p
			}
			return nil
		case <-waitCtx.Done():
			return waitCtx.Err()
		}
	})
	go func() {
		defer close(coreDone)
		finish := func(startErr error) {
			if startErr != nil {
				coreStartErr.Store(&startErr)
			}
			close(coreReadyDone)
			coreReady <- startErr
		}
		underHelper, helperErr := tun.Startup(ctx, userSettings.Tun)
		if helperErr != nil {
			slog.Error("could not start the core under the helper; running Hop's own core", "error", helperErr)
		}
		if ctx.Err() != nil {
			finish(ctx.Err())
			return
		}
		if !underHelper {
			startupConfig, cfgErr := profiles.StartupConfig()
			if cfgErr != nil {
				finish(cfgErr)
				return
			}
			if startErr := startCore(ctx, runner, profiles, portService, mihomo.PortProbe{}, instance.MixedPort, startupConfig); startErr != nil {
				finish(startErr)
				return
			}
		}
		finish(nil)
	}()

	// Register OnOpenURL before App.Run so cold-launch clash:// deep links are
	// captured and delivered once the window and menu bar are ready.
	var (
		urlMu       sync.Mutex
		readyMenu   *handler.MenuBar
		pendingURLs []string
	)
	mygo.App.OnOpenURL(func(raw string) {
		urlMu.Lock()
		mb := readyMenu
		if mb == nil {
			pendingURLs = append(pendingURLs, raw)
			urlMu.Unlock()
			return
		}
		urlMu.Unlock()
		mb.HandleOpenURL(raw)
	})

	// readyErr is set on the main thread when the UI cannot be built; Run
	// returns after the Quit that follows it.
	var readyErr error
	mygo.App.WhenReady(func() {
		// The language is the user's choice, or the system's while none was
		// made; mygo keeps it too, and this makes the settings the one truth.
		mygo.App.SetLocale(string(userSettings.Language))
		if err := handler.RegisterFonts(); err != nil {
			readyErr = err
			mygo.App.Quit()
			return
		}
		// Started at login, Hop runs in the menu bar only: no window and no
		// Dock icon until the user opens it.
		atLogin := !instance.IsDev && mygo.App.WasOpenedAtLogin()
		if atLogin {
			mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
		}
		winTitle, stateKey := "Hop", "main"
		if instance.IsDev {
			winTitle, stateKey = "Hop (Dev)", "main-dev"
		}
		win := mygo.NewWindow(mygo.WindowOptions{
			Hidden:    atLogin,
			Title:     winTitle,
			Width:     860,
			Height:    720,
			MinWidth:  640,
			MinHeight: 440,
			StateKey:  stateKey,
			Content:   ui.View(dashboard.View),
			// The header is the title bar: the traffic lights sit on its
			// centre line, level with the switches beside them.
			TitleBarStyle:        mygo.TitleBarHidden,
			TrafficLightPosition: &mygo.Point{X: trafficLightX, Y: trafficLightY},
			Vibrancy:             windowVibrancy(),
		})
		dashboard.SetWindowVisible(!atLogin)
		menuBar, err := handler.NewMenuBar(win, dashboard)
		if err != nil {
			readyErr = err
			mygo.App.Quit()
			return
		}
		dashboard.Start(ctx, menuBar)
		urlMu.Lock()
		readyMenu = menuBar
		queued := pendingURLs
		pendingURLs = nil
		urlMu.Unlock()
		for _, raw := range queued {
			menuBar.HandleOpenURL(raw)
		}
	})
	uiStarted = true
	runErr := mygo.App.Run()
	if readyErr != nil {
		runErr = readyErr
	}
	// The defer and OnQuit listener above have released the proxy and core.
	return runErr
}

// startCore starts Hop's own core on startupConfig. When the proxy port the
// user chose is held by another program, Hop runs this time on the instance's
// own port, which the settings row says; the choice stays saved for the next
// start. A listener on the port, once a leftover core of an earlier Hop is
// stopped, is another program, and is seen at once; a core that fails to start
// with the port taken is the same case seen late, after the wait for a port to
// free up. Any other failure is returned as it is.
func startCore(ctx context.Context, runner *mihomo.Runner, profiles *service.SubscriptionService, ports *service.MixedPortService, probe mihomo.PortProbe, instancePort int, startupConfig []byte) error {
	chosen := ports.Current()
	fallBack := func(cause error) error {
		slog.Warn("the proxy port the user chose is held by another program; using the default", "chosen", chosen, "default", instancePort, "error", cause)
		ports.FallBack(instancePort)
		fallbackConfig, err := profiles.StartupConfig()
		if err != nil {
			return fmt.Errorf("build the config for the default proxy port: %w", err)
		}
		return runner.Start(fallbackConfig)
	}
	if chosen == instancePort {
		return runner.Start(startupConfig)
	}
	if err := runner.ReapLeftover(); err != nil {
		return err
	}
	if listenErr := probe.Listening(ctx, chosen); listenErr == nil {
		return fallBack(fmt.Errorf("something listens on port %d", chosen))
	}
	startErr := runner.Start(startupConfig)
	if startErr == nil || probe.Free(chosen) == nil {
		return startErr
	}
	return fallBack(startErr)
}

// helperConnection is what the config applier and the TUN service need of the
// helper's client.
type helperConnection interface {
	service.HelperControl
	service.ConfigApplier
}

// helperAccess is the helper's client, the one geodata updates use, which
// waits longer, and its installer. An instance that does not use the helper
// gets stand-ins that fail and reach nothing: its start and quit must not
// stop the core the installed Hop runs under the helper.
func helperAccess(instance config.Instance) (helperConnection, helperConnection, service.HelperInstall) {
	if !instance.UsesHelper {
		return helper.Absent{}, helper.Absent{}, helper.Absent{}
	}
	return helper.NewClient(helper.SocketPath, helperCallTimeout), helper.NewClient(helper.SocketPath, geodataHelperTimeout), helper.Installer{}
}

// disabledLoginItem prevents development instances from changing the system
// login item.
type disabledLoginItem struct{}

func (disabledLoginItem) OpenAtLogin() bool { return false }

func (disabledLoginItem) SetOpenAtLogin(bool) error {
	return errors.New("open at login is disabled in development instances")
}

// loginItemFor returns mygo.App for release instances and a no-op guard that
// refuses writes for development instances.
func loginItemFor(instance config.Instance) handler.LoginItem {
	if instance.IsDev {
		return disabledLoginItem{}
	}
	return mygo.App
}

// windowVibrancy is the material behind the main window: the macOS material,
// or Windows 11's Mica. MyGo shows the material only where the system has it
// (Windows 11 22H2 and later); elsewhere the window keeps the solid palette.
// Linux has no material.
func windowVibrancy() mygo.Vibrancy {
	switch runtime.GOOS {
	case "darwin":
		return windowMaterial
	case "windows":
		return windowsMaterial
	}
	return mygo.VibrancyNone
}

// hopProxyClient reaches the internet through Hop's own core, so a download
// or lookup works wherever the subscription's lines reach. It does not touch
// the system proxy or any other client's.
func hopProxyClient(port *service.MixedPortState) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = func(*http.Request) (*url.URL, error) {
		// The port is read for each request: the user can move it while Hop runs.
		return hopProxyURL(port.Get()), nil
	}
	return &http.Client{Transport: transport}
}

// unlockRouted is the checker through Hop's own mixed port, where the rules
// pick each service's route. The port is read for each request: the user can
// move it while Hop runs.
func unlockRouted(port *service.MixedPortState, connections unlock.ConnectionLister) service.UnlockChecker {
	return unlock.NewClient(func(*http.Request) (*url.URL, error) {
		return hopProxyURL(port.Get()), nil
	}, connections)
}

// hopProxyURL is Hop's own mixed port, where its core accepts HTTP proxies.
func hopProxyURL(mixedPort int) *url.URL {
	return &url.URL{Scheme: "http", Host: net.JoinHostPort(bindAddress, strconv.Itoa(mixedPort))}
}

// appUpdateSource serves Hop's releases to the updater through Hop's own
// proxy, or nil on a platform no release is published for.
func appUpdateSource(port *service.MixedPortState) mygo.UpdateSource {
	manifest, err := appupdate.ManifestURL(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		slog.Info("the app does not update itself", "error", err)
		return nil
	}
	return appupdate.NewSource(hopProxyClient(port), manifest)
}

// geodataDownloadClient reaches the databases through the same proxy, with
// an overall timeout: a stuck connection must not hold the update lock
// forever.
func geodataDownloadClient(port *service.MixedPortState) *http.Client {
	client := hopProxyClient(port)
	client.Timeout = geodataDownloadTimeout
	return client
}

// showStartupError runs the app only to say why Hop cannot start, then
// quits: started from Finder, Hop would otherwise just disappear.
func showStartupError(err error) {
	mygo.App.WhenReady(func() {
		go func() {
			if _, dialogErr := mygo.Dialog.Message(mygo.MessageOptions{
				Type:    mygo.MessageError,
				Title:   locales.StartupFailedTitle(),
				Message: locales.StartupFailedMessage(),
				Detail:  err.Error(),
			}); dialogErr != nil {
				slog.Error("could not show why Hop cannot start", "error", dialogErr)
			}
			mygo.App.Quit()
		}()
	})
	if runErr := mygo.App.Run(); runErr != nil {
		slog.Error("could not run the app to show why Hop cannot start", "error", runErr)
	}
}

func main() {
	if err := run(); err != nil {
		slog.Error("hop failed", "error", err)
		if errors.As(err, new(startupError)) {
			showStartupError(err)
		}
		os.Exit(1)
	}
}
