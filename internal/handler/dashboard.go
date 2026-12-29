// Package handler is Hop's presentation layer: it turns user input into
// service calls and service results into the native user interface.
package handler

import (
	"context"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"

	"hop/internal/model"
	"hop/internal/service"
	"hop/locales"
)

const (
	logLimit         = 1000
	logFlushInterval = 200 * time.Millisecond
	closeConnWorkers = 16

	// headerHeight is the header's row, which is also the window's title
	// bar; main centres the traffic lights on it.
	headerHeight = 68

	statusConnecting = "connecting"
	statusConnected  = "connected"
	statusFailed     = "failed"

	testingAll = "*"

	// testRefreshEvery is how often the node view reloads during a delay test.
	testRefreshEvery = 300 * time.Millisecond
)

// Pages of the main window, in the order the switch shows them.
const (
	pageNodes = iota
	pageActivity
	pageStats
	pageSettings
)

func pageLabels() []string {
	return []string{locales.PageNodes(), locales.PageActivity(), locales.PageStats(), locales.PageSettings()}
}

// modeLabels name service.Modes, index for index.
func modeLabels() []string {
	return []string{locales.ModeRule(), locales.ModeGlobal(), locales.RouteDirect()}
}

// ProxyService is what the dashboard needs to show and switch nodes.
type ProxyService interface {
	View(ctx context.Context, epoch int) (model.ProxyView, error)
	Select(ctx context.Context, group string, proxy string) error
	Reset(ctx context.Context, group string) error
	FlushDNSCache(ctx context.Context) error
	TestDelay(ctx context.Context, group string, testURL string, timeout time.Duration) error
	TestNode(ctx context.Context, node string, testURL string, timeout time.Duration) (int, error)
	TestAutoGroups(ctx context.Context, testURL string, timeout time.Duration) error
	WatchTraffic(ctx context.Context, handle func(model.Traffic)) error
}

// RuleInspectService reads the core's active routing rules and external
// proxy/rule providers, and triggers on-demand provider refreshes.
type RuleInspectService interface {
	ListRules(ctx context.Context) ([]model.ActiveRule, error)
	ListProviders(ctx context.Context) ([]model.ProviderSummary, error)
	UpdateProvider(ctx context.Context, kind string, name string) error
	UpdateAllProviders(ctx context.Context, providers []model.ProviderSummary) error
}

// PlaceService says where the user is, for the home's map.
type PlaceService interface {
	Home() (model.GeoPoint, bool, error)
}

// ExitIPService reads the public address the default route leaves by.
type ExitIPService interface {
	Lookup(ctx context.Context) (model.ExitIP, error)
}

// LANService lets other devices on the network use the proxy port.
type LANService interface {
	Status(ctx context.Context) (model.LANStatus, error)
	Recheck(ctx context.Context) (model.LANStatus, error)
	Apply(ctx context.Context, enabled bool, requireAccount bool) error
	ResetAccount(ctx context.Context) error
}

// MCPService manages Hop's local Streamable HTTP MCP server.
type MCPService interface {
	Status() model.MCPStatus
	Apply(ctx context.Context, enabled bool, mode model.MCPMode) (model.MCPStatus, error)
	ResetToken(ctx context.Context) (model.MCPStatus, error)
	Clients() []model.MCPClientInfo
	InstallClient(clientID string) (model.MCPClientInfo, error)
	SyncOutdatedClients() (int, error)
	AuditLog() []model.MCPAuditEntry
	Undo(ctx context.Context, id string) (model.MCPAuditEntry, error)
}

// PortService changes the port Hop's proxy listens on.
type PortService interface {
	Current() int
	// Skipped is the port the user chose that could not be used at start.
	Skipped() int
	Change(ctx context.Context, port int) error
}

// UnlockService finds which services work through the rules.
type UnlockService interface {
	CheckServices(ctx context.Context, report func(model.UnlockResult)) error
}

// SubscriptionService is what the dashboard needs to manage saved profiles:
// subscriptions kept whole, one of them in use.
type SubscriptionService interface {
	List(ctx context.Context) (model.SubscriptionsView, error)
	Source(ctx context.Context, id string) (model.SubscriptionInput, error)
	Add(ctx context.Context, input model.SubscriptionInput) error
	Edit(ctx context.Context, id string, input model.SubscriptionInput) error
	Use(ctx context.Context, id string) error
	Update(ctx context.Context, id string) error
	UpdateAll(ctx context.Context) error
	// AutoUpdate refreshes what the stored times say is due; interval 0
	// turns it off.
	AutoUpdate(ctx context.Context, interval time.Duration) (bool, error)
	Delete(ctx context.Context, id string, replacementID string) error
}

// ModeService switches the outbound mode.
type ModeService interface {
	Set(ctx context.Context, mode string) error
}

// MonitorService shows what the core is doing.
type MonitorService interface {
	WatchConnections(ctx context.Context, handle func(model.Connections)) error
	CloseConnection(ctx context.Context, id string) error
	CloseAllConnections(ctx context.Context) error
	WatchLogs(ctx context.Context, level string, handle func(model.LogEntry)) error
	WatchMemory(ctx context.Context, handle func(model.Memory)) error
}

// TrafficService records how much traffic Hop carries and reports it.
type TrafficService interface {
	Record(conns model.Connections, source model.TrafficSource, now time.Time)
	Summary(now time.Time) model.TrafficView
}

// CoreService reports which mihomo core runs and upgrades it.
type CoreService interface {
	Info(ctx context.Context) (model.CoreInfo, error)
	CheckLatest(ctx context.Context) (model.CoreRelease, bool, error)
	Upgrade(ctx context.Context, progress func(model.CoreProgress)) error
	RestoreBundled(ctx context.Context) error
}

// SettingsService keeps the user's settings.
type SettingsService interface {
	Load() (model.Settings, error)
	Save(settings model.Settings) error
}

// GeodataService keeps the rule databases current.
type GeodataService interface {
	Status() (model.GeodataStatus, error)
	Update(ctx context.Context) error
	// Due says whether an automatic update is due, before the streams are
	// ended for the restart it causes.
	Due() (bool, error)
	// AutoUpdate updates the databases when the stored last success is old
	// enough; it reports whether one was applied.
	AutoUpdate(ctx context.Context) (bool, error)
}

// CustomRulesService keeps the rules the user puts ahead of every profile's.
type CustomRulesService interface {
	List() ([]model.CustomRule, error)
	Save(ctx context.Context, rules []model.CustomRule) error
}

// FakeIPService keeps the names the user asks the TUN resolver to answer with
// their real addresses.
type FakeIPService interface {
	List() []string
	Save(ctx context.Context, names []string) error
}

// AppUpdateService checks for and installs a newer Hop through mygo's signed
// updater.
type AppUpdateService interface {
	Enabled() bool
	DisabledReason() string
	Due() (bool, error)
	Check(ctx context.Context) (model.AppUpdate, error)
	Install(ctx context.Context, progress func(downloaded int64, total int64)) error
}

// SystemProxyService points the system proxy at Hop and back, never over
// another app's.
type SystemProxyService interface {
	Status(ctx context.Context) (model.SystemProxyStatus, error)
	Enable(ctx context.Context) error
	Disable(ctx context.Context) error
	BypassList() []string
	SaveBypass(ctx context.Context, entries []string) error
}

// TunService turns TUN mode on and off in the core the privileged helper
// runs, keeps that core on the release Hop chose, and removes the helper when
// the user asks.
type TunService interface {
	UnderHelper() bool
	Status(ctx context.Context) (model.TunStatus, error)
	Enable(ctx context.Context) error
	Disable(ctx context.Context) error
	CoreBehind(ctx context.Context) (bool, error)
	FollowCore(ctx context.Context) error
	Uninstall(ctx context.Context) error
}

// LoginItem starts Hop when the user logs in: mygo.App in production.
type LoginItem interface {
	OpenAtLogin() bool
	SetOpenAtLogin(open bool) error
}

// Folders shows a folder in the system's file manager: mygo.Shell in
// production.
type Folders interface {
	OpenPath(path string) error
}

// Services are the business services the dashboard drives.
type Services struct {
	Proxies       ProxyService
	Subscriptions SubscriptionService
	Modes         ModeService
	Monitor       MonitorService
	Traffic       TrafficService
	Core          CoreService
	Settings      SettingsService
	Geodata       GeodataService
	Rules         CustomRulesService
	RuleInspect   RuleInspectService
	FakeIP        FakeIPService
	AppUpdate     AppUpdateService
	SystemProxy   SystemProxyService
	Tun           TunService
	LoginItem     LoginItem
	Folders       Folders
	// LogDir is the folder Hop's log files are in.
	LogDir string
	ExitIP ExitIPService
	Place  PlaceService
	Unlock UnlockService
	LAN    LANService
	Port   PortService
	MCP    MCPService
}

// Updater runs fn on the window's UI thread, as mygo.Window does.
type Updater interface {
	Update(fn func())
}

// subscriptionEditor is the state of the add/edit dialog.
type subscriptionEditor struct {
	// seq orders opens, so a Source reply from an older open is dropped.
	seq int
	// editingID is the subscription being edited, "" when adding.
	editingID string
	// intent is what the dialog was opened for, which sets its title and
	// description.
	intent editorIntent
	// original is the input as stored; sourceLoaded is set once Source answered,
	// or at once when adding.
	original     model.SubscriptionInput
	sourceLoaded bool
	// sourceIndex is the chosen source, an index of service.ProfileSources.
	// Editing keeps the stored one: a profile cannot change source.
	sourceIndex int
	// name and url are the fields being edited; rulesIndex is the rule
	// source chosen, an index of service.RuleSources.
	name       string
	url        string
	rulesIndex int
	// content holds a pasted config or the text read from a file; fileName is
	// the base name of the file it came from, shown only while the dialog is
	// open and never stored. Editing a local profile leaves content empty to
	// keep what is stored.
	content  string
	fileName string
	// fileBusy is set while the file picker or the read runs; busy is set
	// while Add or Edit runs; err is the form's last error.
	fileBusy bool
	busy     bool
	err      string
}

// deleteDialogState is the state of the delete confirmation.
type deleteDialogState struct {
	// seq orders opens; a completion from an older open turns into a notice.
	seq int
	// id is the subscription to delete and name what the copy calls it.
	id   string
	name string
	// replacement is the successor chosen when the subscription in use is
	// deleted and others remain.
	replacement string
	// busy is set while Delete runs; err is the form's last error.
	busy bool
	err  string
}

// subscriptionsState is the saved collection, the entry in use and the dialogs
// and busy marks of managing them.
type subscriptionsState struct {
	// view is the latest collection; loaded is set once List answered, so an
	// empty list reads as empty, not unread.
	view   model.SubscriptionsView
	loaded bool
	// managing shows the management page instead of the nodes page.
	managing bool
	// activeChoice is what the bar's picker holds, set back to the view's
	// ActiveID after every reload.
	activeChoice string
	// busyIDs are the subscriptions with an operation running; listBusy marks
	// the refresh of all of them; mutations counts running mutations, at most
	// one at a time, whose applies the mode switch waits for.
	busyIDs   map[string]struct{}
	listBusy  bool
	mutations int
	// editorOpen and deleteOpen show the dialogs; editor and deleting hold
	// their fields between frames.
	editorOpen bool
	editor     subscriptionEditor
	deleteOpen bool
	deleting   deleteDialogState
}

// connectionsState is what the connections page shows and edits.
type connectionsState struct {
	data    model.Connections
	dataGen uint64
	list    ui.ListState
	filter  string
	// routeFilter narrows connections: 0 = all, 1 = proxy, 2 = direct.
	routeFilter int
	// sort orders visible connections: 0 = newest, 1 = traffic, 2 = host.
	sort int
	// paused freezes the rendered table on pausedSnapshot while live traffic
	// recording continues in the background.
	paused         bool
	pausedSnapshot model.Connections

	cacheValid    bool
	cacheGen      uint64
	cachePaused   bool
	cacheLen      int
	cacheUpload   int64
	cacheDownload int64
	cacheFilter   string
	cacheRoute    int
	cacheSort     int
	cacheVisible  []model.Connection
}

// logsState is what the log page shows and edits.
type logsState struct {
	entries    []model.LogEntry
	entriesGen uint64
	list       ui.ListState
	// level is the index of the level filter: all, warnings and up, errors.
	level  int
	filter string

	filterValid   bool
	filterGen     uint64
	filterLen     int
	filterLevel   int
	filterQuery   string
	filterVisible []model.LogEntry
}

// Dashboard is the main window's state. Everything but the fields set in
// Start is read and written on the UI thread only: background work hands
// its results over through Updater.Update.
type Dashboard struct {
	services Services
	// proxyHost is the address Hop's proxy listens on; the port is the
	// service's, since the user can change it.
	proxyHost string
	// appVersion is Hop's own version, as the settings row shows it.
	appVersion string
	// isDev marks an isolated development instance (mygo dev or HOP_INSTANCE=dev).
	isDev bool

	page int
	// activity is the view the activity page shows, one of the activity constants.
	activity     int
	status       string
	failures     failuresState
	subscription subscriptionsState
	core         coreState
	settings     settingsState
	geodata      geodataState
	rules        customRulesState
	ruleInspect  rulesInspectState
	fakeIP       fakeIPState
	proxyBypass  proxyBypassState
	appUpdate    appUpdateState
	sysProxy     sysProxyState
	tun          tunState
	lan          lanUIState
	port         portUIState
	mcp          mcpUIState
	recovery     recoveryState
	// autoBusy is set while the background check refreshes what is due; it
	// locks the controls like any other mutation.
	autoBusy bool
	// quickTestedAt is when opening the menu bar panel last tested its
	// routes.
	quickTestedAt time.Time
	// openAtLogin is whether Hop starts at login, as the system says.
	openAtLogin bool
	// watchCancel ends the streams from the core, which restart with it.
	watchCancel context.CancelFunc
	// reconnecting is true while a check runs whether a core Hop could not
	// reach answers again (reconnect.go).
	reconnecting bool
	view         model.ProxyView
	// modeIndex is the index in service.Modes the mode switch shows.
	modeIndex int
	// modeBusy is set while the outbound mode is being applied, so subscription
	// mutations wait: an apply right after a mode change could read a stale mode
	// and undo the user's choice.
	modeBusy bool
	// viewGen is the core's runtime epoch: work that changes or reads the
	// runtime takes the token on the UI thread as it launches, and replies from
	// an older epoch are dropped.
	viewGen int
	// coreEpoch counts core starts and restarts, so the same resolved exit
	// is asked for its IP again after the core comes back.
	coreEpoch int
	// exitIP is the default route's public address, as the last lookup found
	// it, and the lookup's state.
	exitIP exitIPState
	// home is where the system's time zone is, read once at the start.
	home homeState
	// markRun is the logo's run, played when the route's exit changes;
	// hopExit is the exit it last saw, and onHop hears each change.
	markRun markRun
	hopExit string
	onHop   func()
	// unlock is what the unlock check found for each node, and its run.
	unlock unlockState
	// delayCancel is UI-thread-owned and cancels the previous epoch's delay
	// probes.
	delayCancel context.CancelFunc
	// activeGroup is the group whose nodes the grid shows.
	activeGroup string
	// nodePickerOpen and nodeHideTimeout drive the centered Node Picker
	// palette on the Horizon home.
	nodePickerOpen  bool
	nodeHideTimeout bool
	// testingNode names one node currently being probed individually.
	testingNode string
	// subPickerOpen drives the centered Subscription Switcher palette.
	subPickerOpen bool
	// homeRightTab selects the right shelf view on the Horizon home:
	// 0 for services, 1 for live connections.
	homeRightTab int
	// statsRange selects the daily chart window (0 = 30d, 1 = 7d),
	// statsMetric selects the stacked dimension (0 = proxy/direct, 1 = down/up),
	// and statsSessionTab selects the right ranking tab (0 = apps, 1 = nodes).
	statsRange      int
	statsMetric     int
	statsSessionTab int
	// hackPickerOpen is whether the Hack theme's node list of activeGroup shows.
	hackPickerOpen bool
	// hackShown is whether the last frame was the Hack theme, hackShownKnown
	// whether there was one; hackBooting and hackBootRun are the power-on that
	// plays as the theme turns into Hack.
	hackShown, hackShownKnown, hackBooting bool
	hackBootRun                            uint64
	// testing is the group whose delays are being measured, testingAll
	// during the test at startup, "" for none.
	testing string
	// delaysBeforeTest are the node delays when the running test began; the
	// delay order ranks by them until it ends.
	delaysBeforeTest map[string]model.Delay
	// nodeOrder is how the node grid orders its tiles, one of the nodeOrder
	// constants; it is not kept between starts.
	nodeOrder int
	// nodeRegion is the filter over the node grid, one of the nodeFilter
	// values; it is not kept between starts.
	nodeRegion     string
	last           model.Traffic
	trafficHistory []int64
	peakDown       int64
	connections    connectionsState
	// memory is the last memory sample of Hop and its core; memoryKnown says
	// one came since the core started.
	memory      model.Memory
	memoryKnown bool
	// foreground says the window is shown and focused; the services are
	// checked again on a timer only while it is.
	foreground bool
	logs       logsState
	// stats is what the statistics page shows, refreshed lazily when the main
	// window paints after new traffic arrives.
	stats model.TrafficView
	// routeLabelCache caches parsed exit node display labels for connection
	// rows so visible tables do not re-run ParseNode every frame.
	routeLabelCache map[string]string
	// Cross-goroutine snapshots read by background watchers without touching
	// UI-thread-owned fields.
	winVisible       atomic.Bool
	panelOpen        atomic.Bool
	coreFailed       atomic.Bool
	uiPage           atomic.Int32
	uiActivity       atomic.Int32
	uiManaging       atomic.Bool
	menuBarSpeed     atomic.Bool
	statsDirty       atomic.Bool
	activeTrafficSrc atomic.Pointer[model.TrafficSource]
	pendingConns     atomic.Pointer[model.Connections]
	pendingMem       atomic.Pointer[model.Memory]
	trafficBufMu     sync.Mutex
	trafficBuf       []model.Traffic
	logBufMu         sync.Mutex
	logBuf           []model.LogEntry
	// coreRestarts carries what the runner's supervision did after the core
	// left on its own; it is a channel because it is fed from the
	// supervisor's goroutine, unlike everything else here.
	coreRestarts chan model.CoreRestart

	// onTraffic, when set, hears every traffic sample on the UI thread.
	onTraffic func(model.Traffic)
	// onTrayWake, when set, runs fn on the main thread without invalidating
	// the main window when only the menu bar speed changed.
	onTrayWake func(func())
	// onTrayChange, when set, notifies the menu bar after synchronous UI edits
	// that affect the tray icon (such as toggling menu bar speed or language).
	onTrayChange func()

	// coreReady, when set before Start, delays core-dependent startup work
	// until the core has finished booting in the background.
	coreReady    <-chan error
	coreStarting bool

	// opCtx/opWin are the context and updater Start got, for late starters such
	// as dialog submits.
	opCtx context.Context
	opWin Updater

	selectProxy             func(group string, proxy string)
	resetProxy              func(group string)
	testNode                func(node string)
	toggleWindow            func()
	setMode                 func(mode string)
	testDelay               func(group string)
	useSubscription         func(id string)
	refreshSubscription     func(id string)
	refreshAllSubscriptions func()
	// openEditor opens the editor for an intent, "" id to add.
	openEditor   func(intent editorIntent, id string)
	submitEditor func()
	// pendingToast is a one-shot toast message queued by background work to be
	// shown on the next UI frame.
	pendingToast string

	openDelete       func(id string)
	submitDelete     func()
	closeConnection  func(id string)
	closeConnections func(ids []string)
	closeAll         func()
}

// NewDashboard returns a dashboard that has not started loading yet, on the
// settings saved from the last run.
func NewDashboard(services Services, proxyHost string, settings model.Settings, appVersion string) *Dashboard {
	d := &Dashboard{
		services:     services,
		proxyHost:    proxyHost,
		appVersion:   appVersion,
		settings:     newSettingsState(settings),
		status:       statusConnecting,
		coreRestarts: make(chan model.CoreRestart, 8),
	}
	d.subscription.busyIDs = map[string]struct{}{}
	d.port.input = strconv.Itoa(services.Port.Current())
	d.fakeIP.names = services.FakeIP.List()
	if services.SystemProxy != nil {
		d.proxyBypass.entries = services.SystemProxy.BypassList()
	}
	if services.AppUpdate != nil {
		d.appUpdate.enabled = services.AppUpdate.Enabled()
		d.appUpdate.disabledReason = services.AppUpdate.DisabledReason()
	}
	if services.MCP != nil {
		d.mcp = newMCPUIState(services.MCP.Status())
		d.mcp.clients = services.MCP.Clients()
		d.mcp.audit = services.MCP.AuditLog()
	}
	d.logs.list.FollowEnd = true
	d.winVisible.Store(true)
	d.menuBarSpeed.Store(settings.MenuBarSpeed)
	d.syncTrafficSource()
	d.stats = services.Traffic.Summary(time.Now())
	return d
}

// SetCoreReady configures Start to defer core-dependent watchers and probes
// until ready receives nil (or reports a startup failure).
func (d *Dashboard) SetCoreReady(ready <-chan error) {
	d.coreReady = ready
	d.coreStarting = ready != nil
}

// OnTrayWake registers a main-thread dispatcher for tray-only traffic updates
// that must not invalidate the main window. Call it before Start.
func (d *Dashboard) OnTrayWake(fn func(func())) {
	d.onTrayWake = fn
}

// SetDevInstance marks the dashboard as an isolated development instance so
// labels such as the menu bar tooltip distinguish it from the release app.
func (d *Dashboard) SetDevInstance(dev bool) {
	d.isDev = dev
}

// SetWindowVisible records whether the main window is currently shown, so
// background watchers skip redundant redraws while Hop sits hidden in the menu
// bar.
func (d *Dashboard) SetWindowVisible(visible bool) {
	d.winVisible.Store(visible)
}

func (d *Dashboard) setPanelOpen(open bool) {
	d.panelOpen.Store(open)
}

func (d *Dashboard) logsViewActive() bool {
	return d.winVisible.Load() && d.uiPage.Load() == pageActivity && d.uiActivity.Load() == activityLog
}

func (d *Dashboard) syncTrafficSource() {
	src := d.trafficSource()
	d.activeTrafficSrc.Store(&src)
}

func (d *Dashboard) currentTrafficSource() model.TrafficSource {
	if src := d.activeTrafficSrc.Load(); src != nil {
		return *src
	}
	return model.TrafficSource{ID: service.TrafficBootstrapID}
}

func (d *Dashboard) bufferLog(entry model.LogEntry) {
	d.logBufMu.Lock()
	if len(d.logBuf) < logLimit {
		d.logBuf = append(d.logBuf, entry)
	} else {
		copy(d.logBuf, d.logBuf[1:])
		d.logBuf[len(d.logBuf)-1] = entry
	}
	d.logBufMu.Unlock()
}

func (d *Dashboard) drainPendingLogs() {
	d.logBufMu.Lock()
	if len(d.logBuf) == 0 {
		d.logBufMu.Unlock()
		return
	}
	batch := d.logBuf
	d.logBuf = nil
	d.logBufMu.Unlock()
	d.logs.entries = service.AppendLogs(d.logs.entries, batch, logLimit)
	d.logs.entriesGen++
}

func (d *Dashboard) clearLogs() {
	d.logBufMu.Lock()
	clear(d.logBuf)
	d.logBuf = d.logBuf[:0]
	d.logBufMu.Unlock()
	clear(d.logs.entries)
	d.logs.entries = d.logs.entries[:0]
	d.logs.entriesGen++
}

func (d *Dashboard) bufferTraffic(sample model.Traffic) {
	d.trafficBufMu.Lock()
	if len(d.trafficBuf) < homeTrafficHistoryMax {
		d.trafficBuf = append(d.trafficBuf, sample)
	} else {
		copy(d.trafficBuf, d.trafficBuf[1:])
		d.trafficBuf[len(d.trafficBuf)-1] = sample
	}
	d.trafficBufMu.Unlock()
}

func (d *Dashboard) drainPendingTraffic() (model.Traffic, bool) {
	d.trafficBufMu.Lock()
	if len(d.trafficBuf) == 0 {
		d.trafficBufMu.Unlock()
		return model.Traffic{}, false
	}
	batch := d.trafficBuf
	d.trafficBuf = nil
	d.trafficBufMu.Unlock()
	for _, sample := range batch {
		d.last = sample
		d.recordTrafficSample(sample)
	}
	return d.last, true
}

func (d *Dashboard) syncPendingTrafficOnly() {
	if latest, ok := d.drainPendingTraffic(); ok && d.onTraffic != nil {
		d.onTraffic(latest)
	}
}

// syncPendingBackground applies the latest background traffic, connection,
// memory, and traffic summary snapshots on the UI thread.
func (d *Dashboard) syncPendingBackground() {
	d.syncPendingTrafficOnly()
	if conns := d.pendingConns.Swap(nil); conns != nil {
		d.connections.data = *conns
		d.connections.dataGen++
	}
	if mem := d.pendingMem.Swap(nil); mem != nil {
		d.memory, d.memoryKnown = *mem, true
	}
	if d.services.Traffic != nil && d.statsDirty.Swap(false) {
		d.stats = d.services.Traffic.Summary(time.Now())
	}
}

// OnHop makes fn hear every run of the logo, on the UI thread. Call it before
// Start.
func (d *Dashboard) OnHop(fn func()) {
	d.onHop = fn
}

// noticeExit runs the logo when the route's exit changes to another exit. The
// first exit after a start, and one that returns after the route was empty,
// are not changes. It runs on the UI thread.
func (d *Dashboard) noticeExit() {
	exit := d.exitIPTarget().exit
	previous := d.hopExit
	d.hopExit = exit
	if previous == "" || exit == "" || exit == previous {
		return
	}
	d.markRun = markRun{started: time.Now()}
	if d.onHop != nil {
		d.onHop()
	}
}

// OnTraffic makes fn hear every traffic sample, on the UI thread. Call it
// before Start.
func (d *Dashboard) OnTraffic(fn func(model.Traffic)) {
	d.onTraffic = fn
}

// OnTrayChange makes fn hear synchronous UI changes that affect the menu bar
// icon or tooltip. Call it before Start.
func (d *Dashboard) OnTrayChange(fn func()) {
	d.onTrayChange = fn
}

// Start begins loading the profile and streaming traffic, connections and
// the log. The goroutines it starts belong to main: they end when ctx is
// cancelled.
func (d *Dashboard) Start(ctx context.Context, win Updater) {
	d.opCtx, d.opWin = ctx, win
	d.home = d.loadHome()
	d.selectProxy = func(group string, proxy string) {
		if d.controlsLocked() {
			return
		}
		go d.choose(ctx, win, group, proxy, d.nextViewGen())
	}
	d.resetProxy = func(group string) {
		if d.controlsLocked() {
			return
		}
		go d.unpinGroup(ctx, win, group, d.nextViewGen())
	}
	d.setMode = func(mode string) {
		// A mode change and a subscription apply cannot run together, or the
		// reload could carry the mode the user just left back in.
		if d.controlsLocked() {
			return
		}
		d.modeBusy = true
		go d.switchMode(ctx, win, mode, d.nextViewGen())
	}
	d.testDelay = func(group string) {
		if d.controlsLocked() {
			return
		}
		gen := d.nextViewGen()
		testCtx, cancel := context.WithCancel(ctx)
		d.delayCancel = cancel
		d.startTesting(group)
		timeout := service.DelayTimeout(d.settings.settings)
		testURL := service.DelayTestURL(d.settings.settings)
		// The probe belongs to the runtime epoch and window context.
		go func() {
			defer cancel()
			stop := d.refreshWhileTesting(testCtx, win, gen)
			err := d.services.Proxies.TestDelay(testCtx, group, testURL, timeout)
			stop()
			d.finishDelayTest(testCtx, win, gen, err)
		}()
	}
	d.testNode = func(node string) {
		if d.controlsLocked() || d.testing != "" || d.testingNode != "" {
			return
		}
		d.testingNode = node
		gen := d.viewGen
		timeout := service.DelayTimeout(d.settings.settings)
		testURL := service.DelayTestURL(d.settings.settings)
		go func() {
			_, err := d.services.Proxies.TestNode(ctx, node, testURL, timeout)
			win.Update(func() {
				if d.testingNode == node {
					d.testingNode = ""
				}
				if err != nil {
					d.fail(actionTestLatency, err)
					return
				}
			})
			d.loadView(ctx, win, gen)
		}()
	}
	d.useSubscription = func(id string) {
		if d.controlsLocked() || id == d.subscription.view.ActiveID {
			return
		}
		d.beginSubOp(subOp{
			a: actionUseSubscription, id: id,
			// A failed switch may have left the runtime mid-way; reload either
			// way.
			reloadAfter: true, reloadOnError: true,
			run: func(opCtx context.Context) error { return d.services.Subscriptions.Use(opCtx, id) },
			finish: func(err error) {
				if err != nil {
					d.fail(actionUseSubscription, err)
				}
			},
		})
	}
	d.refreshSubscription = func(id string) {
		if d.controlsLocked() {
			return
		}
		isActive := id == d.subscription.view.ActiveID
		d.beginSubOp(subOp{
			a: actionRefreshSubscription, id: id,
			// Read actual runtime after an apply, persistence or rollback
			// failure.
			reloadAfter: isActive, reloadOnError: isActive,
			run: func(opCtx context.Context) error { return d.services.Subscriptions.Update(opCtx, id) },
			finish: func(err error) {
				if err != nil {
					d.fail(actionRefreshSubscription, err)
				}
			},
		})
	}
	d.refreshAllSubscriptions = func() {
		refreshable := slices.ContainsFunc(d.subscription.view.Items, func(item model.SubscriptionSummary) bool {
			return item.Source == model.SourceRemote
		})
		if d.controlsLocked() || d.subscription.listBusy || !refreshable {
			return
		}
		hasActive := d.subscription.view.ActiveID != ""
		d.beginSubOp(subOp{
			a: actionRefreshSubscription, list: true,
			// A partial failure may still have refreshed the entry in use;
			// reload then too.
			reloadAfter: hasActive, reloadOnError: hasActive,
			run: func(opCtx context.Context) error { return d.services.Subscriptions.UpdateAll(opCtx) },
			finish: func(err error) {
				if err != nil {
					d.fail(actionRefreshSubscription, err)
				}
			},
		})
	}
	d.openEditor = func(intent editorIntent, id string) {
		if seq := d.openEditorDialog(intent, id); id != "" {
			go d.loadSource(ctx, win, id, seq)
		}
	}
	d.submitEditor = func() { d.beginEditorSubmit() }
	d.openDelete = func(id string) {
		for _, item := range d.subscription.view.Items {
			if item.ID == id {
				s := &d.subscription
				s.deleting = deleteDialogState{seq: s.deleting.seq + 1, id: item.ID, name: item.Name}
				s.deleteOpen = true
				return
			}
		}
	}
	d.submitDelete = func() { d.beginDeleteSubmit() }
	d.closeConnection = func(id string) { go d.runClose(ctx, win, id) }
	d.closeConnections = func(ids []string) { go d.runCloseMany(ctx, win, ids) }
	d.closeAll = func() { go d.runCloseAll(ctx, win) }
	go d.loadSubscriptions(ctx, win)
	go d.loadRules(ctx, win)
	go d.loadGeodata(ctx, win)
	d.openAtLogin = d.services.LoginItem.OpenAtLogin()
	go d.watchCoreRestarts(ctx, win)
	if d.coreReady == nil {
		d.startCoreWork(ctx, win)
		return
	}
	ready := d.coreReady
	go func() {
		select {
		case <-ctx.Done():
			return
		case err := <-ready:
			win.Update(func() {
				d.coreStarting = false
				if err != nil {
					d.failConnection(actionLoadGroups, err)
					return
				}
				d.port.input = strconv.Itoa(d.services.Port.Current())
				d.startCoreWork(ctx, win)
			})
		}
	}()
}

func (d *Dashboard) startCoreWork(ctx context.Context, win Updater) {
	go d.startupTest(ctx, win, d.viewGen)
	go d.loadCore(ctx, win)
	go d.startSystemProxy(ctx, win, d.settings.settings.SystemProxy)
	go d.startTun(ctx, win)
	go d.readLAN(ctx, win)
	go d.watchNetState(ctx, win)
	go d.watchServicesRefresh(ctx, win)
	d.startWatchers(ctx, win)
	go d.runUpdateScheduler(ctx, win)
}

// nextViewGen starts work that publishes a new view and supersedes older views
// and test indicators.
func (d *Dashboard) nextViewGen() int {
	d.viewGen++
	if d.delayCancel != nil {
		d.delayCancel()
		d.delayCancel = nil
	}
	d.stopTesting()
	return d.viewGen
}

// startTesting marks group as being measured and keeps the delays the nodes
// show now for ranking.
func (d *Dashboard) startTesting(group string) {
	d.testing = group
	d.delaysBeforeTest = nodeDelays(d.view)
}

func (d *Dashboard) stopTesting() {
	d.testing = ""
	d.delaysBeforeTest = nil
}

// loadView reads the node view; a reply from an epoch older than the current one
// is dropped, so state from an old profile cannot cover the new one.
func (d *Dashboard) loadView(ctx context.Context, win Updater, gen int) {
	view, err := d.services.Proxies.View(ctx, gen)
	win.Update(func() {
		if gen != d.viewGen {
			return
		}
		if err != nil {
			d.failConnection(actionLoadGroups, err)
			return
		}
		d.applyView(view)
	})
}

// applyView shows a view the core answered with: the core is reachable.
func (d *Dashboard) applyView(view model.ProxyView) {
	d.status = statusConnected
	d.coreFailed.Store(false)
	d.view = view
	d.modeIndex = modeIndexOf(view.Mode)
	d.activeGroup = keepActiveGroup(view, d.activeGroup)
	d.noticeExit()
	d.considerExitIP()
	d.refreshServices(false)
}

// startupTest loads the profile and starts background probes without holding
// subscription completion.
func (d *Dashboard) startupTest(ctx context.Context, win Updater, gen int) {
	// A new core epoch is taken before the view so its apply asks for the
	// exit IP again, even when the same node is still selected.
	win.Update(func() {
		if gen != d.viewGen || ctx.Err() != nil {
			return
		}
		d.coreEpoch++
		d.invalidateRuleInspect()
		d.considerExitIP()
	})
	d.loadView(ctx, win, gen)
	win.Update(func() {
		if gen != d.viewGen || ctx.Err() != nil {
			return
		}
		testCtx, cancel := context.WithCancel(ctx)
		d.delayCancel = cancel
		d.startTesting(testingAll)
		timeout := service.DelayTimeout(d.settings.settings)
		testURL := service.DelayTestURL(d.settings.settings)
		// The probes belong to the runtime epoch and window context.
		go func() {
			defer cancel()
			stop := d.refreshWhileTesting(testCtx, win, gen)
			err := d.services.Proxies.TestAutoGroups(testCtx, testURL, timeout)
			stop()
			d.finishDelayTest(testCtx, win, gen, err)
		}()
	})
}

// refreshWhileTesting reloads the node view at a steady pace while a delay
// test runs, so each node shows its latency as soon as it answers instead of
// all of them at the end. The returned function ends it and waits until its
// last reload is in, so none arrives after the test's own final one.
func (d *Dashboard) refreshWhileTesting(ctx context.Context, win Updater, gen int) (stop func()) {
	done := make(chan struct{})
	exited := make(chan struct{})
	go func() {
		defer close(exited)
		ticker := time.NewTicker(testRefreshEvery)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				d.loadView(ctx, win, gen)
			}
		}
	}()
	return func() {
		close(done)
		<-exited
	}
}

// finishDelayTest publishes only current probe results; intentional cancellation
// is not a failure.
func (d *Dashboard) finishDelayTest(ctx context.Context, win Updater, gen int, err error) {
	if ctx.Err() != nil {
		return
	}
	d.loadView(ctx, win, gen)
	win.Update(func() {
		if gen != d.viewGen {
			return
		}
		d.delayCancel = nil
		d.stopTesting()
		if err != nil {
			d.fail(actionTestLatency, err)
		}
	})
}

func modeIndexOf(mode string) int {
	for i, m := range service.Modes {
		if m == mode {
			return i
		}
	}
	return 0
}

// keepActiveGroup keeps the group the user was looking at when it still
// exists, and starts at the view's first group otherwise.
func keepActiveGroup(view model.ProxyView, current string) string {
	for _, g := range view.Groups {
		if g.Name == current {
			return current
		}
	}
	if len(view.Groups) == 0 {
		return ""
	}
	return view.Groups[0].Name
}

func (d *Dashboard) watchTraffic(ctx context.Context, win Updater) {
	var (
		lastTrayKey string
		hasTrayKey  bool
	)
	keepStreaming(ctx, actionWatchTraffic, func(ctx context.Context, delivered func()) error {
		return d.services.Proxies.WatchTraffic(ctx, func(sample model.Traffic) {
			delivered()
			d.bufferTraffic(sample)
			page := d.uiPage.Load()
			needWindow := d.winVisible.Load() && ((page == pageNodes && !d.uiManaging.Load()) || (page == pageActivity && d.uiActivity.Load() == activityConnections))
			needPanel := d.panelOpen.Load()
			needTray := menuBarFitsSpeed() && d.menuBarSpeed.Load()
			trayChanged := false
			if needTray {
				key := compactRate(sample.Up) + "/" + compactRate(sample.Down)
				if !hasTrayKey || key != lastTrayKey {
					trayChanged = true
					lastTrayKey, hasTrayKey = key, true
				}
			} else {
				hasTrayKey = false
			}
			if needWindow || needPanel {
				win.Update(d.syncPendingBackground)
				return
			}
			if trayChanged {
				if d.onTrayWake != nil {
					d.onTrayWake(d.syncPendingTrafficOnly)
					return
				}
				win.Update(d.syncPendingTrafficOnly)
			}
		})
	}, streamRetryDelay, func(err error) {
		win.Update(func() { d.failConnection(actionWatchTraffic, err) })
	})
}

// recordTrafficSample appends sample.Down to the rolling horizon history and
// updates peakDown for the current session.
func (d *Dashboard) recordTrafficSample(sample model.Traffic) {
	d.trafficHistory = append(d.trafficHistory, sample.Down)
	if len(d.trafficHistory) > homeTrafficHistoryMax {
		d.trafficHistory = d.trafficHistory[len(d.trafficHistory)-homeTrafficHistoryMax:]
	}
	if sample.Down > d.peakDown {
		d.peakDown = sample.Down
	}
}

func (d *Dashboard) watchMemory(ctx context.Context, win Updater) {
	var (
		last    model.Memory
		hasLast bool
	)
	keepStreaming(ctx, actionWatchMemory, func(ctx context.Context, delivered func()) error {
		return d.services.Monitor.WatchMemory(ctx, func(m model.Memory) {
			delivered()
			sample := m
			d.pendingMem.Store(&sample)
			if !d.winVisible.Load() || d.uiPage.Load() != pageSettings {
				return
			}
			if hasLast && last == sample {
				return
			}
			last, hasLast = sample, true
			win.Update(d.syncPendingBackground)
		})
	}, streamRetryDelay, func(err error) {
		win.Update(func() { d.fail(actionWatchMemory, err) })
	})
}

func (d *Dashboard) watchConnections(ctx context.Context, win Updater) {
	keepStreaming(ctx, actionWatchConnections, func(ctx context.Context, delivered func()) error {
		return d.services.Monitor.WatchConnections(ctx, func(conns model.Connections) {
			delivered()
			d.services.Traffic.Record(conns, d.currentTrafficSource(), time.Now())
			d.statsDirty.Store(true)
			snap := conns
			d.pendingConns.Store(&snap)
			page := d.uiPage.Load()
			showConnsOrStats := (page == pageNodes && !d.uiManaging.Load()) ||
				(page == pageActivity && d.uiActivity.Load() == activityConnections) ||
				page == pageStats
			if d.winVisible.Load() && showConnsOrStats {
				win.Update(d.syncPendingBackground)
			}
		})
	}, streamRetryDelay, func(err error) {
		win.Update(func() { d.fail(actionWatchConnections, err) })
	})
}

func (d *Dashboard) watchLogs(ctx context.Context, win Updater) {
	notify := make(chan struct{}, 1)
	go func() {
		timer := time.NewTimer(logFlushInterval)
		timer.Stop()
		defer timer.Stop()
		armed := false
		for {
			select {
			case <-ctx.Done():
				return
			case <-notify:
				if !armed {
					timer.Reset(logFlushInterval)
					armed = true
				}
			case <-timer.C:
				armed = false
				if d.logsViewActive() {
					win.Update(d.drainPendingLogs)
				}
			}
		}
	}()
	keepStreaming(ctx, actionWatchLogs, func(ctx context.Context, delivered func()) error {
		return d.services.Monitor.WatchLogs(ctx, model.LogInfo, func(entry model.LogEntry) {
			delivered()
			d.bufferLog(entry)
			if d.logsViewActive() {
				select {
				case notify <- struct{}{}:
				default:
				}
			}
		})
	}, streamRetryDelay, func(err error) {
		win.Update(func() { d.fail(actionWatchLogs, err) })
	})
}

func (d *Dashboard) choose(ctx context.Context, win Updater, group string, proxy string, gen int) {
	if err := d.services.Proxies.Select(ctx, group, proxy); err != nil {
		win.Update(func() { d.fail(actionSwitchNode, err) })
	}
	// Reload either way, so the view shows what the core really uses.
	d.loadView(ctx, win, gen)
}

func (d *Dashboard) unpinGroup(ctx context.Context, win Updater, group string, gen int) {
	if err := d.services.Proxies.Reset(ctx, group); err != nil {
		win.Update(func() { d.fail(actionSwitchNode, err) })
	}
	d.loadView(ctx, win, gen)
}

// switchMode applies the outbound mode and reloads the view; modeBusy clears
// whatever the epoch, as it must.
func (d *Dashboard) switchMode(ctx context.Context, win Updater, mode string, gen int) {
	err := d.services.Modes.Set(ctx, mode)
	win.Update(func() {
		d.modeBusy = false
		if err != nil {
			d.fail(actionSwitchMode, err)
		}
	})
	d.loadView(ctx, win, gen)
}

func (d *Dashboard) runClose(ctx context.Context, win Updater, id string) {
	if err := d.services.Monitor.CloseConnection(ctx, id); err != nil {
		win.Update(func() { d.fail(actionCloseConnection, err) })
	}
}

func (d *Dashboard) runCloseMany(ctx context.Context, win Updater, ids []string) {
	if len(ids) == 0 {
		return
	}
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		firstErr error
		slots    = make(chan struct{}, min(closeConnWorkers, len(ids)))
	)
	for _, id := range ids {
		if ctx.Err() != nil {
			break
		}
		slots <- struct{}{}
		wg.Add(1)
		connID := id
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			if err := d.services.Monitor.CloseConnection(ctx, connID); err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if firstErr != nil {
		win.Update(func() { d.fail(actionCloseConnection, firstErr) })
	}
}

func (d *Dashboard) runCloseAll(ctx context.Context, win Updater) {
	if err := d.services.Monitor.CloseAllConnections(ctx); err != nil {
		win.Update(func() { d.fail(actionCloseConnection, err) })
	}
}

// action names what the user or the dashboard was doing: id is for the log,
// and title is worded for the user as the title of its failure.
type action struct {
	id    string
	title func() string
}

var (
	actionReadSubscription    = action{"read-subscription", locales.ActionReadSubscription}
	actionLoadSource          = action{"load-source", locales.ActionLoadSource}
	actionLoadGroups          = action{"load-groups", locales.ActionLoadGroups}
	actionWatchTraffic        = action{"watch-traffic", locales.ActionWatchTraffic}
	actionWatchConnections    = action{"watch-connections", locales.ActionWatchConnections}
	actionWatchLogs           = action{"watch-logs", locales.ActionWatchLogs}
	actionWatchMemory         = action{"watch-memory", locales.ActionWatchMemory}
	actionOpenLogFolder       = action{"open-log-folder", locales.ActionOpenLogFolder}
	actionSwitchNode          = action{"switch-node", locales.ActionSwitchNode}
	actionSwitchMode          = action{"switch-mode", locales.ActionSwitchMode}
	actionTestLatency         = action{"test-latency", locales.ActionTestLatency}
	actionCheckUnlock         = action{"check-unlock", locales.ActionCheckUnlock}
	actionLAN                 = action{"l-a-n", locales.ActionLan}
	actionPort                = action{"port", locales.ActionPort}
	actionUseSubscription     = action{"use-subscription", locales.ActionUseSubscription}
	actionAddSubscription     = action{"add-subscription", locales.ActionAddSubscription}
	actionEditSubscription    = action{"edit-subscription", locales.ActionEditSubscription}
	actionDeleteSubscription  = action{"delete-subscription", locales.ActionDeleteSubscription}
	actionRefreshSubscription = action{"refresh-subscription", locales.ActionRefreshSubscription}
	actionCloseConnection     = action{"close-connection", locales.ActionCloseConnection}
	actionReadCore            = action{"read-core", locales.ActionReadCore}
	actionCheckCore           = action{"check-core", locales.ActionCheckCore}
	actionUpgradeCore         = action{"upgrade-core", locales.ActionUpgradeCore}
	actionRestoreCore         = action{"restore-core", locales.ActionRestoreCore}
	actionFollowCore          = action{"follow-core", locales.ActionFollowCore}
	actionCoreRestarted       = action{"core-restarted", locales.ActionCoreRestarted}
	actionCoreGaveUp          = action{"core-gave-up", locales.ActionCoreGaveUp}
	actionSaveSettings        = action{"save-settings", locales.ActionSaveSettings}
	actionReadRules           = action{"read-rules", locales.ActionReadRules}
	actionSaveRules           = action{"save-rules", locales.ActionSaveRules}
	actionExportRules         = action{"export-rules", locales.ActionExportRules}
	actionImportRules         = action{"import-rules", locales.ActionImportRules}
	actionOpenURL             = action{"open-url", locales.ActionOpenUrl}
	actionLoadRulesInspect    = action{"load-rules-inspect", locales.ActionLoadRulesInspect}
	actionUpdateProvider      = action{"update-provider", locales.ActionUpdateProvider}
	actionGlobalShortcuts     = action{"global-shortcuts", locales.ActionGlobalShortcuts}
	actionSaveFakeIP          = action{"save-fake-ip", locales.ActionSaveFakeIP}
	actionSaveProxyBypass     = action{"save-proxy-bypass", locales.ActionSaveProxyBypass}
	actionReadGeodata         = action{"read-geodata", locales.ActionReadGeodata}
	actionUpdateGeodata       = action{"update-geodata", locales.ActionUpdateGeodata}
	actionCheckAppUpdate      = action{"check-app-update", locales.ActionCheckAppUpdate}
	actionInstallAppUpdate    = action{"install-app-update", locales.ActionInstallAppUpdate}
	actionReadSystemProxy     = action{"read-system-proxy", locales.ActionReadSystemProxy}
	actionSystemProxyOn       = action{"system-proxy-on", locales.ActionSystemProxyOn}
	actionSystemProxyOff      = action{"system-proxy-off", locales.ActionSystemProxyOff}
	actionOpenAtLogin         = action{"open-at-login", locales.ActionOpenAtLogin}
	actionReadTun             = action{"read-tun", locales.ActionReadTun}
	actionTunOn               = action{"tun-on", locales.ActionTunOn}
	actionTunOff              = action{"tun-off", locales.ActionTunOff}
	actionUninstallHelper     = action{"uninstall-helper", locales.ActionUninstallHelper}
	actionCopyLANPassword     = action{"copy-lan-password", locales.ActionCopyLanPassword}
	actionMCP                 = action{"mcp", locales.ActionMcp}
	actionCopyMCPToken        = action{"copy-mcp-token", locales.ActionCopyMcpToken}
)

// View builds one frame of the main window.
func (d *Dashboard) View(c *ui.Context) {
	d.uiPage.Store(int32(d.page))
	d.uiActivity.Store(int32(d.activity))
	d.uiManaging.Store(d.subscription.managing)
	d.menuBarSpeed.Store(d.settings.settings.MenuBarSpeed)
	d.syncPendingBackground()
	if d.pendingToast != "" {
		c.Toast(d.pendingToast)
		d.pendingToast = ""
	}
	c.SetTheme(d.windowTheme(c))
	t := c.Theme()
	d.failures.windowSeen = d.showFailures(c, d.failures.windowSeen)
	d.toasts(c, t, pagePadding)
	// The material paints the themed backdrop and veil before any controls.
	c.Root().Background(ui.Transparent)
	root := ui.Column(c).Fill()
	if hackTheme(t) {
		// The backdrop shows through the regions' veils; there is no base veil.
		// Every text glows a little, as on a phosphor screen.
		root.Material(themedWindowMaterial{palette: materialPalette(true, d.settings.settings.Theme), veil: ui.Transparent}).
			TextShadow(0, 0, hackTextGlow, t.Accent.Alpha(hackTextGlowAlpha))
	} else if onGlass(t) {
		root.Material(themedWindowMaterial{palette: materialPalette(t.Dark, d.settings.settings.Theme), veil: glassBaseColor(t)})
	} else {
		root.Background(t.Background)
	}
	root.Children(func() {
		d.header(c, t)
		d.notice(c, t)
		// One surface per page, keyed by the page, so landing on another page is a
		// new element that enters.
		ui.Column(c.Key("page-" + strconv.Itoa(d.page))).Grow(1).Basis(0).MinHeight(0).Transition(pageTransition).Children(func() {
			switch d.page {
			case pageActivity:
				d.activityPage(c, t)
			case pageStats:
				d.statsPage(c, t)
			case pageSettings:
				d.settingsPage(c, t)
			default:
				d.nodesPage(c, t)
			}
		})
		if hackTheme(t) {
			hackScanlines(c)
		}
		d.hackBoot(c, t)
	})
	// The subscription and settings dialogs sit over whatever page shows.
	d.editorDialog(c, t)
	d.deleteDialog(c, t)
	d.tunDialog(c, t)
	d.customRuleDialog(c, t)
	d.fakeIPDialog(c, t)
	d.proxyBypassDialog(c, t)
	d.servicesDialog(c, t)
	d.nodePickerDialog(c, t)
	d.subPickerDialog(c, t)
	d.hackPickerDialog(c, t)
}

// header holds what applies to every page: the page switch, the active
// subscription capsule, and whether Hop carries traffic now.
func (d *Dashboard) header(c *ui.Context, t *ui.Theme) {
	// The window has no title bar of its own: the header is it. It keeps
	// clear of the native window controls on either side and drags the window.
	left := max(pagePadding, c.TitleBar().Left+gapSmall)
	right := max(pagePadding, c.TitleBar().Right+gapSmall)
	width, _ := c.Size()
	controls := c.TitleBar()
	headerGap := gapLarge
	if width >= 1050 {
		headerGap = 30
	}
	isHorizon := d.page == pageNodes && !d.subscription.managing && !hackTheme(t)
	barFill := ui.Transparent
	switch {
	case hackTheme(t):
		barFill = headerFill(t)
	case isHorizon && !onGlass(t):
		barFill = t.Background.Mix(t.Accent, glassHorizonSkyTint)
	}
	ui.Column(c).Background(barFill).Children(func() {
		if controls.Right > 0 && width-controls.Right < headerMinContentWidth {
			ui.Box(c).Height(controls.Height).DragWindow()
			right = pagePadding
		}
		ui.Row(c).Gap(headerGap).AlignItems(ui.Center).Height(headerHeight).Padding(0, right, 0, left).DragWindow().Children(func() {
			if hackTheme(t) {
				d.hackHeader(c, t)
				return
			}
			if width >= 760 {
				brandLockup(c, t, 28, d.markRun)
			} else {
				brandMark(c, t, 28, d.markRun)
			}
			pageTabs(c, t, locales.PageSwitchLabel(), &d.page, pageLabels(), func(int) {
				d.subscription.managing = false
			})
			// The right side takes what the tabs leave. Where that is too little
			// (a narrow window, a longer language, a long name), the
			// subscription's name gives way, down to its chevron; the status
			// and the port stay whole, as saying them is the header's job.
			ui.Row(c.Key("headerRight")).Grow(1).Basis(0).MinWidth(0).Justify(ui.End).Gap(gapSmall).AlignItems(ui.Center).Children(func() {
				d.headerSubscriptionPill(c, t)
				// Every page shows whether Hop carries the traffic; the switches
				// themselves live on the home page's floating dock.
				ui.Row(c.Key("headerStatus")).Shrink(0).Height(homeHeaderPillHeight).Padding(0, 11).Gap(gapSmall).
					Radius(homeHeaderPillHeight / 2).AlignItems(ui.Center).Background(horizonPillIdle(t)).Children(func() {
					statusDot(c, d.statusColor(t), d.proxying())
					mutedText(c, t, d.statusText()).MaxLines(1)
					d.headerPort(c, t)
				})
			})
		})
	})
}

// headerPort is the port the core listens on, after the status: a hairline and
// the number, while the core answers.
func (d *Dashboard) headerPort(c *ui.Context, t *ui.Theme) {
	if d.status != statusConnected {
		return
	}
	ui.Box(c).Width(hairlineWidth).Height(fontBody).Background(t.Border)
	captionText(c, t, proxyPort(d.proxyAddress())).FontFeatures("tnum").NoWrap().
		Tooltip(locales.SidebarProxyAddress(d.proxyAddress()))
}

// proxying says whether traffic is handed to Hop now: its core runs and the
// system proxy points at it or its TUN has taken the routes. That, not the
// core merely running, is what the status dot shows as live.
func (d *Dashboard) proxying() bool {
	return d.status == statusConnected && (d.sysProxy.on || d.tun.on)
}

// trayState resolves the dashboard's current traffic state into the menu bar
// icon state.
func (d *Dashboard) trayState() trayState {
	switch {
	case d.status == statusFailed:
		return trayStateError
	case d.status == statusConnected && d.tun.on:
		return trayStateTun
	case d.status == statusConnected && d.sysProxy.on:
		return trayStateProxy
	default:
		return trayStateIdle
	}
}

func (d *Dashboard) statusText() string {
	switch {
	case d.proxying():
		return locales.StatusProxying()
	case d.status == statusConnected:
		return locales.StatusProxyOff()
	case d.status == statusFailed:
		return locales.StatusNotConnected()
	default:
		return locales.StatusConnecting()
	}
}

// statusColor is green only while Hop carries the system's traffic, red
// when the core cannot be reached, and quiet otherwise.
func (d *Dashboard) statusColor(t *ui.Theme) ui.Color {
	switch {
	case d.proxying():
		return t.Success
	case d.status == statusFailed:
		return t.Danger
	default:
		return t.TextMuted
	}
}

// notice shows what another app took from Hop, in plain words first and the
// detail after, for as long as it holds it: a condition has no dismiss button,
// it ends when the system does. A failure is a toast instead (failure.go). It
// draws nothing while all is well.
func (d *Dashboard) notice(c *ui.Context, t *ui.Theme) {
	for _, condition := range service.Conditions(d.conditionInput()) {
		title, detail := conditionText(condition)
		noticeBar(c, t, "condition-"+string(condition.Kind), title, detail, t.Warning, textOn(t, t.Warning), nil)
	}
}

// conditionInput is what the system proxy and TUN pills hold, as the network
// watch last read it. A pill whose change is running is not known yet.
func (d *Dashboard) conditionInput() model.ConditionInput {
	return model.ConditionInput{
		WantSystemProxy:  d.settings.settings.SystemProxy,
		SystemProxy:      d.sysProxy.status,
		SystemProxyKnown: d.sysProxy.loaded && !d.sysProxy.busy,
		WantTun:          d.settings.settings.Tun,
		Tun:              model.TunStatus{Taken: d.tun.taken, TakenBy: d.tun.takenBy, On: d.tun.on},
		TunKnown:         d.tun.loaded && !d.tun.busy,
	}
}

// conditionActive says whether the notice shows a condition of this kind.
func (d *Dashboard) conditionActive(kind model.ConditionKind) bool {
	for _, condition := range service.Conditions(d.conditionInput()) {
		if condition.Kind == kind {
			return true
		}
	}
	return false
}

// conditionText says a condition as a title and the detail under it.
func conditionText(condition model.Condition) (string, string) {
	if condition.Kind == model.ConditionTunTaken {
		return locales.ConditionTunTakenTitle(), locales.ConditionTunTakenDetail(condition.Holder)
	}
	return locales.ConditionSystemProxyTakenTitle(), locales.ConditionSystemProxyTakenDetail(condition.Holder)
}

// noticeBar is one full-width strip under the header: a title in ink, a muted
// detail, and what trails it, if anything. tone washes the strip.
func noticeBar(c *ui.Context, t *ui.Theme, key string, title string, detail string, tone ui.Color, ink ui.Color, trailing func()) {
	fill := tone.Alpha(0.1)
	if onGlass(t) {
		// The notice is read over the page; give it a panel face so its
		// text never meets the desktop.
		fill = glassPanel(t).Mix(tone, glassNoticeTint)
	}
	ui.Column(c.Key(key)).Children(func() {
		ui.Row(c).Gap(gapMedium).AlignItems(ui.Center).Padding(10, pagePadding).Background(fill).Children(func() {
			ui.Column(c).Grow(1).Gap(2).Children(func() {
				ui.Text(c, title).FontSize(fontBody).FontWeight(weightSemibold).TextColor(ink)
				mutedText(c, t, detail)
			})
			if trailing != nil {
				trailing()
			}
		})
		horizontalHairline(c, t)
	})
}
