// Package model holds the types shared across Hop's layers.
package model

import (
	"errors"
	"net/netip"
	"time"
)

// ErrTrafficCorrupt marks a stored traffic history that cannot be read as
// one Hop wrote, such as a file a power loss left zero-filled.
var ErrTrafficCorrupt = errors.New("traffic history is corrupt")

// Group types as the core reports them.
const (
	GroupSelector    = "Selector"
	GroupURLTest     = "URLTest"
	GroupFallback    = "Fallback"
	GroupLoadBalance = "LoadBalance"
	GroupRelay       = "Relay"
)

// ProxyGroup is a policy group of the core.
type ProxyGroup struct {
	Name     string
	Type     string
	Selected string
	// Fixed is the manually pinned option on a URLTest or Fallback group, ""
	// while the group picks automatically.
	Fixed   string
	Options []string
}

// Snapshot is the core's groups, in the order the profile declares them,
// and the latest delay measured for each proxy.
type Snapshot struct {
	Groups []ProxyGroup
	// Global is the core's own group that global mode sends all traffic
	// through.
	Global ProxyGroup
	// Delays holds milliseconds by proxy name; 0 means the last test failed
	// and a missing name was never tested.
	Delays map[string]int
	// Facts describes each proxy, by name.
	Facts map[string]ProxyFacts
	// ProviderNodes maps a provider node's name to the proxy providers that
	// supply a node of that name. Such a node is not in the core's /proxies, so
	// only the provider's healthcheck tests it. A name /proxies also lists is
	// absent: the core's own proxy is the one tested.
	ProviderNodes map[string][]string
}

// ProxyTarget names one proxy to delay-test. Provider is "" for a proxy the
// core's /proxies lists, and otherwise the provider whose healthcheck tests
// the node.
type ProxyTarget struct {
	Name     string
	Provider string
}

// ProxyFacts is what the core says about a proxy itself.
type ProxyFacts struct {
	// Protocol is the core's name for it, such as "Shadowsocks" or "AnyTLS".
	Protocol string
	// UDP reports whether the proxy carries UDP.
	UDP bool
}

// Traffic is one second of throughput reported by the core, in bytes per
// second.
type Traffic struct {
	Up   int64
	Down int64
}

// ExitIP is the public address the default route leaves by, and the ISO 3166
// alpha-2 country that address is registered in. It is the user's address:
// keep it in memory only.
type ExitIP struct {
	Address netip.Addr
	Country string
}

// GeoPoint is a place on the earth, in degrees east and north.
type GeoPoint struct {
	Lon float32
	Lat float32
}

// ExitPlaceKind says how the map came to know where the exit is.
type ExitPlaceKind uint8

const (
	// ExitPlaceUnknown is an exit the map cannot place: it draws no route.
	ExitPlaceUnknown ExitPlaceKind = iota
	// ExitPlaceDirect is traffic that leaves from where the user is.
	ExitPlaceDirect
	// ExitPlaceByName is a place read from the node's name, a guess.
	ExitPlaceByName
	// ExitPlaceMeasured is the country the exit's address is registered in.
	ExitPlaceMeasured
)

// ExitPlace is where the route leaves, for the map.
type ExitPlace struct {
	Kind    ExitPlaceKind
	Country string
	Point   GeoPoint
}

// TrafficSplit is how much traffic Hop carried, through a proxy or direct,
// in each direction.
type TrafficSplit struct {
	ProxyUp    int64
	ProxyDown  int64
	DirectUp   int64
	DirectDown int64
}

// TrafficSource names who carried traffic: the subscription in use, or the
// bootstrap config when none is.
type TrafficSource struct {
	ID   string
	Name string
}

// TrafficDay is one local day's traffic for one source, as stored.
type TrafficDay struct {
	// Date is the local calendar day, as "2006-01-02".
	Date       string
	SourceID   string
	SourceName string
	Split      TrafficSplit
}

// TrafficDayView is one of the last thirty days, for the chart.
type TrafficDayView struct {
	Date  string
	Split TrafficSplit
}

// TrafficSourceView is one source's traffic this month.
type TrafficSourceView struct {
	ID    string
	Name  string
	Split TrafficSplit
}

// TrafficEntryView is one app's or exit node's traffic during the current run.
// Session entries live in memory only and are never persisted to disk.
type TrafficEntryView struct {
	Name   string
	Direct bool
	Split  TrafficSplit
}

// TrafficView is what the statistics page shows: today, this month, the last
// thirty days, this month per source, and in-memory session rankings.
type TrafficView struct {
	Today        TrafficSplit
	Month        TrafficSplit
	Days         []TrafficDayView
	Sources      []TrafficSourceView
	SessionApps  []TrafficEntryView
	SessionNodes []TrafficEntryView
}

// Download is what a provider returned for a subscription link: the Clash
// YAML and its subscription-userinfo header, "" when it sent none.
type Download struct {
	Body     []byte
	UserInfo string
}

// SubscriptionSource is where a profile's content comes from: a provider's
// link, which refreshes, or a file or pasted text the user added, which does
// not.
type SubscriptionSource string

const (
	// SourceRemote is a subscription downloaded from a provider's link.
	SourceRemote SubscriptionSource = "remote"
	// SourceLocal is a config the user added from a file or pasted text. Hop
	// keeps a copy, so the file may move or vanish.
	SourceLocal SubscriptionSource = "local"
)

// SubscriptionInput is what the user typed about a profile: where it comes
// from, the name to show for it, the link it is downloaded from or the content
// read from a local file or pasted text, and whose rules it runs with. Content
// is empty when a stored local profile keeps its content.
type SubscriptionInput struct {
	Source  SubscriptionSource
	Name    string
	URL     string
	Content []byte
	Rules   RuleSource
}

// RuleSource is where a subscription's policy groups and rules come from:
// the provider's own, or Hop's template in one of its two modes. Either way
// the nodes are the provider's.
type RuleSource string

const (
	// RulesProvider keeps the groups and rules the provider wrote.
	RulesProvider RuleSource = "provider"
	// RulesHop is Hop's template: blocked and known foreign sites through a
	// node, known Chinese sites direct, and the rest by where their address
	// is.
	RulesHop RuleSource = "hop"
)

// Subscription is a stored profile: its stable identity and name, where it
// came from, the Clash YAML or node links it holds as received, its usage
// header (a provider's, empty for a local profile), when it was downloaded,
// and why its last refresh failed ("" when it worked, always "" for a local
// profile, which never refreshes).
type Subscription struct {
	ID        string
	Name      string
	Source    SubscriptionSource
	URL       string
	Raw       []byte
	UserInfo  string
	UpdatedAt time.Time
	// LastError is why the last refresh failed, cleared by a success.
	LastError string
	// AttemptedAt is when a refresh was last tried, successful or not: the
	// automatic refresh is due by this and UpdatedAt, so a failure waits a
	// full interval instead of retrying at every check.
	AttemptedAt time.Time
	// Rules says whose groups and rules the core runs this subscription with.
	Rules RuleSource
}

// Usage is the traffic and term of the account, as the provider reports
// them. Total and Expire are zero when the provider gives no limit.
type Usage struct {
	Upload   int64
	Download int64
	Total    int64
	Expire   time.Time
}

// SubscriptionSummary is what the subscriptions page shows of one stored
// profile. Neither a remote profile's link nor a local profile's content is
// part of it: both are credentials.
type SubscriptionSummary struct {
	ID     string
	Name   string
	Source SubscriptionSource
	// Host is the link's host for a remote profile, "" for a local one.
	Host      string
	UpdatedAt time.Time
	Usage     Usage
	// HasUsage is set when the provider sent usage with the profile.
	HasUsage bool
	// LastError is why the last refresh failed, cleared by a success.
	LastError string
	Rules     RuleSource
}

// SubscriptionsView is all the subscriptions page shows: one summary per stored
// subscription, and the ID of the one the core runs.
type SubscriptionsView struct {
	Items    []SubscriptionSummary
	ActiveID string
}

// DeepLinkSubscription is a subscription pre-filled from a clash://, mihomo://
// or hop:// install-config deep link. The URL is a credential and is never
// logged or stored until the user confirms in the add-subscription dialog.
type DeepLinkSubscription struct {
	Name string
	URL  string
}

// Delay is a proxy's latest delay test. Millis is 0 when a test ran and got
// no answer.
type Delay struct {
	Millis   int
	Measured bool
}

// UnlockState is what a check found about a service through a node.
type UnlockState uint8

const (
	// UnlockUnknown: the check could not tell, such as a request that failed.
	UnlockUnknown UnlockState = iota
	// UnlockBlocked: the service refuses this node's address.
	UnlockBlocked
	// UnlockPartial: the service works in part, such as Netflix showing only
	// its own productions.
	UnlockPartial
	// UnlockAvailable: the service works.
	UnlockAvailable
)

// UnlockService is a service the unlock check looks at.
type UnlockService string

// The services the unlock check looks at.
const (
	UnlockGoogle  UnlockService = "google"
	UnlockGitHub  UnlockService = "github"
	UnlockYouTube UnlockService = "youtube"
	UnlockChatGPT UnlockService = "chatgpt"
	UnlockClaude  UnlockService = "claude"
	UnlockGemini  UnlockService = "gemini"
	UnlockNetflix UnlockService = "netflix"
	UnlockDisney  UnlockService = "disney"
	UnlockPrime   UnlockService = "prime"
	UnlockSpotify UnlockService = "spotify"
	UnlockTikTok  UnlockService = "tiktok"
	UnlockDiscord UnlockService = "discord"
)

// UnlockServices are the services the unlock check looks at, in the order
// they show.
var UnlockServices = []UnlockService{
	UnlockGoogle, UnlockGitHub, UnlockYouTube, UnlockChatGPT, UnlockClaude, UnlockGemini,
	UnlockNetflix, UnlockDisney, UnlockPrime, UnlockSpotify, UnlockTikTok, UnlockDiscord,
}

// UnlockResult is one service's check through a route.
type UnlockResult struct {
	Service UnlockService
	State   UnlockState
	// Region is the ISO 3166 alpha-2 code the service placed the route in,
	// "" when it gave none.
	Region string
	// Latency is how long the service took to answer the check's first
	// request, the proxy and TLS handshakes included; 0 when it did not.
	Latency time.Duration
	// Route is the path the first request took, from the outermost group to
	// the proxy it left by; empty when the core no longer had it.
	Route []string
}

// NodeView is a proxy as the node grid shows it, its name taken apart.
type NodeView struct {
	// Name is the proxy's full name, which selecting it sends to the core.
	Name string
	// Flag and Region place the node, such as "🇯🇵" and "日本". A name that
	// starts with no flag still gets the flag of the region it names, as
	// "GB-1-02" does, and "" for Region: its Title says the region already.
	// Both are "" when it names no region.
	Flag   string
	Region string
	// Title is the name without its flag, region and the lines after "|", such
	// as "高速01" for "🇯🇵日本高速01|CTCU|0.5x".
	Title      string
	Tags       []string
	Multiplier string
	Delay      Delay
	// Protocol and UDP are the core's facts about a proxy; both are zero
	// for groups and built-in outbounds.
	Protocol string
	UDP      bool
	// PlanNote marks an entry whose name is account details, such as traffic
	// left, that the provider added as a proxy.
	PlanNote bool
	// Via says where an option that is not a proxy sends traffic: the node a
	// group picks now, or that DIRECT skips the proxy. "" for proxies.
	Via string
}

// RegionView is the proxies of one country or area.
type RegionView struct {
	Flag  string
	Name  string
	Nodes []NodeView
}

// What a group is for, as the sidebar sorts groups.
const (
	GroupKindMain    = "main"
	GroupKindAuto    = "auto"
	GroupKindRouting = "routing"
	GroupKindRegion  = "region"
	GroupKindOther   = "other"
)

// GroupView is a policy group as the dashboard shows it.
type GroupView struct {
	// Name identifies the group to the core; Label is what the tab shows.
	Name       string
	Label      string
	Type       string
	Selected   string
	Fixed      string
	Selectable bool
	// Kind is what the group is for, one of the GroupKind constants.
	Kind string
	// Service is the kind of service a group routes, one of the Service
	// constants, "" when its name says none.
	Service string
	// Pick words the group's direct choice, and Exit is the proxy that
	// choice leads to through nested groups (zero when none).
	Pick    string
	Exit    NodeView
	Regions []RegionView
	// Others are the options that belong to no region: built-in outbounds
	// and other groups.
	Others []NodeView
}

// RouteHop is one step from the main group to the proxy traffic leaves by.
type RouteHop struct {
	Name  string
	Node  NodeView
	Group bool
}

// ExitBranch is one place traffic leaves by and the groups that send traffic
// there now: Exit is the proxy they lead to, or, for groups that lead to no
// proxy (DIRECT, REJECT), zero with Key naming their pick.
type ExitBranch struct {
	Key    string
	Exit   NodeView
	Groups []GroupView
}

// ProxyView is everything the dashboard shows about the profile.
type ProxyView struct {
	// Mode is the outbound mode the view was built for.
	Mode   string
	Groups []GroupView
	// Plan is what the provider says about the account, such as traffic
	// left or the expiry date, taken from entries that are not proxies.
	Plan  []string
	Route []RouteHop
}

// Outbound modes of the core.
const (
	ModeRule   = "rule"
	ModeGlobal = "global"
	ModeDirect = "direct"
)

// Connection is one connection the core is carrying.
type Connection struct {
	ID string
	// Host is the domain asked for, or the destination IP without one.
	Host    string
	Port    string
	Network string
	// Process is the name of the local program that opened it, "" when the
	// core could not tell.
	Process string
	// SourcePort is the local port the connection came from, which tells
	// Hop's own requests to the mixed port apart.
	SourcePort string
	// Rule is the rule that matched, with its payload, such as
	// "DomainSuffix(google.com)".
	Rule string
	// Chain is the path the connection takes, from the outermost group to
	// the proxy it leaves by.
	Chain    []string
	Upload   int64
	Download int64
	Start    time.Time
}

// Memory is the physical memory Hop's process and its core's process hold,
// in bytes.
type Memory struct {
	App  uint64
	Core uint64
}

// Connections is the core's connection table at one moment.
type Connections struct {
	Active        []Connection
	UploadTotal   int64
	DownloadTotal int64
}

// Log levels of the core, from the most to the least verbose.
const (
	LogDebug   = "debug"
	LogInfo    = "info"
	LogWarning = "warning"
	LogError   = "error"
)

// LogEntry is one line of the core's log.
type LogEntry struct {
	Level   string
	Message string
	Time    time.Time
}

// CoreOrigin says where the running mihomo core came from.
type CoreOrigin string

const (
	// CoreBundled is the core that ships inside Hop.
	CoreBundled CoreOrigin = "bundled"
	// CoreInstalled is a core Hop downloaded when the user upgraded.
	CoreInstalled CoreOrigin = "installed"
	// CoreOverride is a core named by HOP_MIHOMO_BINARY, for development.
	CoreOverride CoreOrigin = "override"
)

// CoreInfo describes the mihomo core that is running.
type CoreInfo struct {
	// Version is what the core itself reports, such as "v1.19.33".
	Version string
	Origin  CoreOrigin
}

// CoreRelease is a mihomo release for this platform, with the one asset Hop
// would install and the digest GitHub published for it.
type CoreRelease struct {
	Tag       string
	AssetName string
	AssetURL  string
	Size      int64
	SHA256    string
}

// CoreArchive is the GitHub release archive of a core version, kept on disk:
// what the privileged helper verifies against GitHub before it runs a core.
type CoreArchive struct {
	Tag  string
	Path string
}

// AppUpdate is what checking for a newer Hop found with mygo's signed
// updater: whether one is newer than the running version, its version and
// release notes.
type AppUpdate struct {
	Available bool
	Version   string
	Notes     string
}

// CoreStage is a step of a core upgrade.
type CoreStage string

const (
	CoreStageDownload CoreStage = "download"
	CoreStageVerify   CoreStage = "verify"
	CoreStageRestart  CoreStage = "restart"
)

// CoreProgress is how far a core upgrade has come. Done and Total are bytes
// while downloading and 0 otherwise.
type CoreProgress struct {
	Stage CoreStage
	Done  int64
	Total int64
}

// CoreRestart says what Hop did after its core left on its own: either it
// started the core again (InARow is which crash in a row this was, Exit why
// the core left), or it gave up (GaveUp) and no core runs.
type CoreRestart struct {
	InARow int
	Exit   string
	GaveUp bool
}

// Services a policy group can route, as its name says.
const (
	ServiceVideo     = "video"
	ServiceMusic     = "music"
	ServiceAI        = "ai"
	ServiceSearch    = "search"
	ServiceApple     = "apple"
	ServiceMicrosoft = "microsoft"
	ServiceGame      = "game"
	ServiceChat      = "chat"
	ServiceTelegram  = "telegram"
	ServiceSocial    = "social"
	ServiceCloud     = "cloud"
	ServiceDev       = "dev"
	ServiceShop      = "shop"
	ServiceDownload  = "download"
	ServiceAdBlock   = "adblock"
	ServiceDirect    = "direct"
	ServiceFinal     = "final"
)

// Appearance is the look the user chose for Hop's windows.
type Appearance string

const (
	AppearanceSystem Appearance = "system"
	AppearanceLight  Appearance = "light"
	AppearanceDark   Appearance = "dark"
)

// Language is the language the user chose for Hop's texts, as a BCP 47 tag of
// the languages Hop is translated to; LanguageSystem follows the system's.
type Language string

const (
	LanguageSystem  Language = ""
	LanguageChinese Language = "zh-Hans"
	LanguageEnglish Language = "en"
)

// ColorTheme is the material palette chosen independently of appearance.
type ColorTheme string

const (
	ThemeOcean  ColorTheme = "ocean"
	ThemeDusk   ColorTheme = "dusk"
	ThemeForest ColorTheme = "forest"
	ThemeAmber  ColorTheme = "amber"
	ThemeRose   ColorTheme = "rose"
	ThemeSlate  ColorTheme = "slate"
	ThemePaper  ColorTheme = "paper"
	// ThemeHack is one fixed dark look, drawn the same on every platform:
	// appearance and window clarity do not apply to it.
	ThemeHack ColorTheme = "hack"
)

// DefaultSubscriptionUpdateHours is how often subscriptions refresh on their
// own before the user chooses another interval. A value of 0 turns the
// automatic refresh off.
const DefaultSubscriptionUpdateHours = 12

// DefaultMenuBarSpeed is whether the menu bar shows the live speed before the
// user chooses.
const DefaultMenuBarSpeed = false

// Window clarity controls how much themed backdrop shows through the base
// glass veil: 20 is the most opaque, 85 the most transparent. The default
// matches the approved glass design.
const (
	WindowClarityMin     = 20
	WindowClarityMax     = 85
	DefaultWindowClarity = 68
)

// Settings are the user's preferences, kept between starts.
type Settings struct {
	Appearance Appearance
	// Language is the language of Hop's texts; the zero value follows the
	// system's, so settings saved before this existed keep doing so.
	Language Language
	// Theme selects the colour theme.
	Theme ColorTheme
	// DelayTimeoutSeconds is how long a delay test waits for one node.
	DelayTimeoutSeconds int
	// DelayTestURL is the HTTP endpoint used for delay probes; empty means
	// the default lightweight 204 endpoint.
	DelayTestURL string
	// SubscriptionUpdateHours is how often stored subscriptions refresh on
	// their own; 0 leaves them to the manual refresh.
	SubscriptionUpdateHours int
	// SystemProxy says the user wants the system proxy pointed at Hop; Hop
	// applies it at start unless another app holds the system proxy.
	SystemProxy bool
	// Tun says the user wants the core run under the privileged helper with
	// TUN on; Hop applies it at start unless another TUN holds the default
	// routes.
	Tun bool
	// MenuBarSpeed shows the live speed beside the menu bar mark.
	MenuBarSpeed bool
	// GlobalShortcuts registers system-wide hotkeys for toggling the window,
	// system proxy, and outbound mode. Off by default.
	GlobalShortcuts bool
	// AllowLAN lets other devices on the network use Hop's proxy port.
	AllowLAN bool
	// LANNoPassword lets them in without an account; the zero value asks for
	// one, so settings saved before this existed stay safe.
	LANNoPassword bool
	// WindowClarity is how much backdrop shows through the base veil, from
	// WindowClarityMin to WindowClarityMax. It applies only where the window
	// has a material; solid windows ignore it.
	WindowClarity int
	// MCPEnabled turns on the loopback-only Streamable HTTP MCP server.
	MCPEnabled bool
	// MCPMode selects which MCP tools are exposed while MCP is enabled.
	MCPMode MCPMode
}

// MCPMode selects the access level exposed by Hop's local MCP server.
type MCPMode string

const (
	// MCPModeReadOnly exposes only inspection, diagnostic, and delay-test tools.
	MCPModeReadOnly MCPMode = "readonly"
	// MCPModeConfigure exposes read-only tools plus everyday configuration tools.
	MCPModeConfigure MCPMode = "configure"
)

// MCPStatus is the live state of Hop's local MCP server shown in Settings.
type MCPStatus struct {
	Enabled      bool
	Running      bool
	Mode         MCPMode
	Endpoint     string
	Token        string
	Error        string
	LastActivity time.Time
	CallCount    int64
}

// MCPChangeKind identifies which slice of Hop state an MCP write tool updated.
type MCPChangeKind string

const (
	MCPChangeProxies       MCPChangeKind = "proxies"
	MCPChangeMode          MCPChangeKind = "mode"
	MCPChangeCustomRules   MCPChangeKind = "custom_rules"
	MCPChangeSubscriptions MCPChangeKind = "subscriptions"
	MCPChangeFakeIP        MCPChangeKind = "fakeip"
	MCPChangeProxyBypass   MCPChangeKind = "proxy_bypass"
	MCPChangePort          MCPChangeKind = "port"
	MCPChangeSettings      MCPChangeKind = "settings"
	MCPChangeProviders     MCPChangeKind = "providers"
)

// MCPChangeAction identifies the user-visible operation completed by an MCP
// write tool. The handler localizes each action before showing it in a toast.
type MCPChangeAction string

const (
	MCPChangeSelectProxy          MCPChangeAction = "select_proxy"
	MCPChangeResetProxyGroup      MCPChangeAction = "reset_proxy_group"
	MCPChangeSetMode              MCPChangeAction = "set_mode"
	MCPChangeUpsertCustomRules    MCPChangeAction = "upsert_custom_rules"
	MCPChangeDeleteCustomRules    MCPChangeAction = "delete_custom_rules"
	MCPChangeSetCustomRuleEnabled MCPChangeAction = "set_custom_rule_enabled"
	MCPChangeReorderCustomRules   MCPChangeAction = "reorder_custom_rules"
	MCPChangeUpdateFakeIP         MCPChangeAction = "update_fakeip_exceptions"
	MCPChangeUpdateProxyBypass    MCPChangeAction = "update_proxy_bypass"
	MCPChangeSetProxyPort         MCPChangeAction = "set_proxy_port"
	MCPChangeUseSubscription      MCPChangeAction = "use_subscription"
	MCPChangeUpdateSubscription   MCPChangeAction = "update_subscription_meta"
	MCPChangeRefreshSubscriptions MCPChangeAction = "refresh_subscriptions"
	MCPChangeUpdateProviders      MCPChangeAction = "update_providers"
	MCPChangeUpdateSettings       MCPChangeAction = "update_settings"
	MCPChangePickFastestNode      MCPChangeAction = "pick_fastest_node"
	MCPChangeUndo                 MCPChangeAction = "undo"
)

// MCPChangeFields carries typed values used to format an MCP change toast.
// Values remain data in the MCP layer so the native handler can localize them.
type MCPChangeFields struct {
	Group   string
	Proxy   string
	Mode    string
	Name    string
	Kind    string
	Port    int
	Count   int
	Added   int
	Updated int
	All     bool
}

// MCPChangeEvent notifies the native dashboard when an MCP client mutates state.
type MCPChangeEvent struct {
	Kind   MCPChangeKind
	Tool   string
	Action MCPChangeAction
	Fields MCPChangeFields
}

// MCPAuditEntry describes one recorded MCP write operation and whether it can
// still be undone from Hop Settings.
type MCPAuditEntry struct {
	ID         string
	Timestamp  time.Time
	Tool       string
	Kind       MCPChangeKind
	Action     MCPChangeAction
	Fields     MCPChangeFields
	DurationMs int64
	Undoable   bool
	Undone     bool
}

// MCPClientState describes whether a local AI client is detected and synced
// with Hop's active MCP endpoint and bearer token.
type MCPClientState string

const (
	MCPClientNotInstalled MCPClientState = "not_installed"
	MCPClientAvailable    MCPClientState = "available"
	MCPClientConnected    MCPClientState = "connected"
	MCPClientOutdated     MCPClientState = "outdated"
)

// MCPClientInfo describes one supported local AI agent client and its MCP
// registration status.
type MCPClientInfo struct {
	ID         string
	Name       string
	ConfigPath string
	State      MCPClientState
}

// LANCredential is the account other devices give to use Hop's proxy port.
type LANCredential struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// LANEndpoint is one private IPv4 address of a usable network interface with
// its interface identity and IPv4 subnet.
type LANEndpoint struct {
	InterfaceIndex int
	InterfaceName  string
	Addr           netip.Addr
	Subnet         netip.Prefix
}

// LANFirewallReason describes why the Windows firewall blocks a shared LAN
// proxy address.
type LANFirewallReason string

const (
	// LANFirewallBlockedByRule means an enabled inbound Block rule matches the
	// shared address, profile, port, or core binary.
	LANFirewallBlockedByRule LANFirewallReason = "block_rule"
	// LANFirewallDefaultBlock means the profile blocks inbound connections by
	// default and no matching Allow rule covers this address and port.
	LANFirewallDefaultBlock LANFirewallReason = "default_block"
	// LANFirewallBlockAllInbound means the profile has "Block all incoming
	// connections" enabled, which overrides individual Allow rules.
	LANFirewallBlockAllInbound LANFirewallReason = "block_all_inbound"
)

// LANFirewallConflict is a detected firewall conflict for one shared LAN proxy
// endpoint, with scoped remediation details.
type LANFirewallConflict struct {
	Address       string
	Interface     string
	Subnet        string
	Profile       string
	Port          int
	Program       string
	Reason        LANFirewallReason
	BlockingRules []string
	AllowCommand  string
}

// LANStatus is what the settings page shows about LAN access.
type LANStatus struct {
	Enabled bool
	// Account is what a device gives, zero when no account is asked for.
	Account LANCredential
	// Addresses are host:port a device on the network can reach the proxy
	// at, once the access is on; none while this computer is on no network.
	// They are listed while the access is off too.
	Addresses []string
	// FirewallConflicts reports shared addresses blocked by the host firewall.
	FirewallConflicts []LANFirewallConflict
}

// Custom rule types, as the config file writes them.
const (
	CustomRuleDomainSuffix  = "DOMAIN-SUFFIX"
	CustomRuleDomain        = "DOMAIN"
	CustomRuleDomainKeyword = "DOMAIN-KEYWORD"
	CustomRuleIPCIDR        = "IP-CIDR"
	CustomRuleProcessName   = "PROCESS-NAME"
)

// Custom rule targets. CustomRuleProxy is a placeholder: the config writes
// the dashboard's main proxy group there.
const (
	CustomRuleDirect = "DIRECT"
	CustomRuleProxy  = "PROXY"
	CustomRuleReject = "REJECT"
)

// CustomRule is one rule the user puts ahead of a profile's own rules.
// Disabled rules stay stored but are omitted from the generated core config.
type CustomRule struct {
	Type     string
	Value    string
	Target   string
	Disabled bool
}

// Provider kinds reported by the core.
const (
	ProviderKindProxy = "proxy"
	ProviderKindRule  = "rule"
)

// ActiveRule is one live routing rule evaluated by the core, in order.
type ActiveRule struct {
	Index    int
	Type     string
	Payload  string
	Proxy    string
	Size     int
	Disabled bool
	HitCount uint64
}

// ProviderSummary describes one external proxy-provider or rule-provider
// loaded by the core.
type ProviderSummary struct {
	Kind        string
	Name        string
	VehicleType string
	Behavior    string
	Count       int
	UpdatedAt   time.Time
}

// RuleDiagnostic is the offline match result for a domain or IP query against
// the core's active rule list.
type RuleDiagnostic struct {
	Query          string
	Matched        bool
	Rule           ActiveRule
	Chain          []string
	Exit           string
	SkippedDynamic int
}

// GeodataStatus is what the settings page shows of the geo databases the
// core's rules load. UpdatedAt is zero while they are the ones the app
// ships.
type GeodataStatus struct {
	UpdatedAt time.Time
}

// TunStatus is what the dashboard shows of TUN mode: whether the privileged
// helper is installed and its version, whether TUN is on, and which interface
// holds the default routes when another client's TUN does.
type TunStatus struct {
	HelperInstalled bool
	HelperVersion   string
	// HelperOutdated says the installed helper is another version than this
	// app's: it must be replaced before TUN can use it.
	HelperOutdated bool
	// On says the helper's core runs with TUN on: only Hop's TUN runs there.
	On      bool
	Taken   bool
	TakenBy string
	// CoreRestarts counts the restarts the helper's supervision reported
	// since the helper started, and LastCoreRestart is the latest of them.
	CoreRestarts    int
	LastCoreRestart CoreRestart
}

// ProxyEndpoint is one proxy the system sends traffic to.
type ProxyEndpoint struct {
	Enabled bool
	Host    string
	Port    int
}

// SystemProxyState is what the system proxy is set to now. AutoConfig is a
// PAC script in use, which only another app sets.
type SystemProxyState struct {
	HTTP       ProxyEndpoint
	HTTPS      ProxyEndpoint
	SOCKS      ProxyEndpoint
	AutoConfig bool
}

// ProxyOwner is who the system proxy points at.
type ProxyOwner string

const (
	// ProxyOwnerNone: no system proxy is set.
	ProxyOwnerNone ProxyOwner = "none"
	// ProxyOwnerHop: every proxy set points at Hop.
	ProxyOwnerHop ProxyOwner = "hop"
	// ProxyOwnerOther: some proxy points elsewhere, so another app holds it.
	ProxyOwnerOther ProxyOwner = "other"
)

// SystemProxyStatus is who holds the system proxy, and where it points when
// another app holds it ("" otherwise).
type SystemProxyStatus struct {
	Owner ProxyOwner
	Other string
}

// ConditionKind names something that went wrong behind the user's back.
type ConditionKind string

const (
	// ConditionSystemProxyTaken: the user wants the system proxy on Hop, and
	// another app holds it now.
	ConditionSystemProxyTaken ConditionKind = "system-proxy-taken"
	// ConditionTunTaken: the user wants TUN, and another client's TUN holds the
	// default routes.
	ConditionTunTaken ConditionKind = "tun-taken"
)

// Condition is one such thing, with the app that holds what Hop was meant to.
type Condition struct {
	Kind   ConditionKind
	Holder string
}

// ConditionInput is what the conditions are read from: what the user wants,
// and what the system holds as last read. A Known flag is false while the
// state is not read yet or a change to it is running.
type ConditionInput struct {
	WantSystemProxy  bool
	SystemProxy      SystemProxyStatus
	SystemProxyKnown bool
	WantTun          bool
	Tun              TunStatus
	TunKnown         bool
}
