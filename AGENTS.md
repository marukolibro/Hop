# Hop — agent guide

Hop is a native macOS GUI for the mihomo (Clash.Meta) core, written in Go with
[MyGo](https://github.com/egoist/mygo)'s native UI (package `ui`, no webview).
It runs its own mihomo as a sidecar process on loopback and drives it through
the REST/WebSocket controller. The README covers features and how to run it;
this file covers how to change it.

The user's global rules (strict typing, pure functions, explicit errors,
structured logging, no fallbacks, minimal tests) apply. Code comments are
English only: the UI copy is in the catalogs (English and Chinese), and a comment
may quote a UI label but is never written in Chinese. Below are the rules specific to this project.

## Safety: never disturb the user's running proxy

Hop's users may run another client beside it (Clash Verge, mihomo-party,
each with its own mihomo, possibly in service mode and with TUN). Hop must
never interfere with one.

- Never set or change DNS, routes or network settings. TUN is the one
  exception, and only through Hop's privileged helper (`cmd/hop-helper`).
  Once the helper is installed (the first time the user turns TUN on), Hop's
  core always runs under it as root, TUN on or off, like Clash Verge's
  service mode: turning TUN on or off is a reload of that one core
  (`TunService.reloadTun`, the helper's `/core/apply`), so its ports never
  pass between root and the user, which on macOS would keep them from the
  user's core for TIME_WAIT (30 s; issue #20). Hop runs its own core only
  without the helper, with one of another version, or when starting under it
  failed; the core moves back to the user only when the helper is
  uninstalled. While its core runs with TUN on, the helper points the system DNS of the
  enabled network services at public resolvers whose traffic enters the TUN
  (so lookups get fake IPs, except the built-in `tunFakeIPFilter` and the
  user's own `fake-ip-exceptions.json`), backs up what was there first, and
  restores it when the core stops or a reload turns TUN off, when the helper
  starts and finds a backup, and at quit. Tests never let the helper touch the real DNS. TUN is off
  by default, turned on by the user, refused while another TUN holds the
  default routes, and never turned on in a test or experiment unless the user
  is present and agrees. Never run `sudo`, `osascript ... with administrator
  privileges`, `launchctl`, or write under `/Library` yourself: installing the
  helper is the user's action. The system proxy
  is the other exception, and only through `service.SystemProxyService`: it
  changes it only when the user turns it on (off by default),
  refuses when another app already holds it, and clears only a proxy that
  points at Hop itself (at quit and when the core gives up). Never run
  `networksetup` or touch the proxy registry keys anywhere else, and never
  turn the real system proxy on in a test or experiment.
- Never read, write, stop or signal another client's processes or files, such as Clash Verge's
  (`~/.config/mihomo`, `/Library/Application Support/clash-verge-service`,
  `~/Library/Application Support/io.github.clash-verge-rev.*`, mihomo-party).
- Hop runs its own core, fetched by `scripts/fetch-mihomo.sh` — the core
  into `resources/<os>-<arch>/bin` with its LICENSE beside it, the geodata
  the generated configs can need into `resources/geodata` — all pinned in
  `mihomo.version`; never read the
  core from, or point it at, another client's files. Executing another
  client's core binary through `HOP_MIHOMO_BINARY` is fine.
- A leftover core is stopped only through `mihomo.ReapStale`, which acts on
  the pid in Hop's own `mihomo.pid` and only when that process's command line
  carries Hop's home directory. Never kill a process by name or by port.
- Subscription downloads go direct (`subscription.NewDirectClient`): they never
  read `HTTP(S)_PROXY` from the environment, where another client may have left
  a dead port. Core releases, geodata, the exit IP and service status checks go
  through Hop's own mixed port.
- Hop listens only on `127.0.0.1:17890` (mixed, or the port the user chose in
  settings, see below) and `127.0.0.1:19090`
  (controller), plus `127.0.0.1:17853` (the core's DNS, opened only for a
  subscription that points its node servers at other names, see below). The
  dev build (`mygo dev`, or any build with `HOP_INSTANCE=dev`) is its own
  instance (`config.Development`, `IsDev: true`): ports `17892`/`19092`/`17855`
  and its own data dir `hop-dev` (or an absolute `HOP_APP_DIR`, rejected on
  helper-enabled release instances), so it runs beside an installed Hop without
  taking the single-instance lock, touching the system login item
  (`disabledLoginItem`), sharing window geometry (`main-dev`), or reaping the
  release core; it starts with no subscription and shows `Hop (Dev)` / `[Dev]`
  labels. It also never talks to the privileged helper (`helper.Absent`,
  `Instance.UsesHelper`): the helper is one per machine, so a dev start or quit
  would stop the core the installed Hop runs under it. Invalid `HOP_INSTANCE`
  values fail at startup. Use `scripts/run-dev.sh` (`--build`, `--clone-data`,
  `--fresh`, `--clean`) for side-by-side dev runs (`--clone-data` strips
  secrets/port and forces `systemProxy`/`tun`/`globalShortcuts` off), and
  `scripts/try-local.sh` (`--no-build`, `--restore`) to test real System Proxy
  and TUN changes with a backup and graceful handoff from `/Applications/Hop.app`.
  The integration tests use `17891`/`19091`/`17854`. Check a port is free before
  adding one.
- The mixed port is the one port the user can change (`service/mixed_port.go`,
  settings 代理端口). `MixedPortState` is the live value, shared like `TunFlag`:
  `SubscriptionService` overlays it on every config it builds (`baseSettings`),
  and the system proxy, the LAN addresses, the runner's port wait and Hop's own
  proxy clients read it, so nothing keeps an old port. Never copy
  `cfg.MixedPort` into a long-lived value. `MixedPortService.Change` checks the
  port (1024-65535, not one of `Config.OwnPorts`, free to bind), reloads the
  core through `SubscriptionService.ApplyCurrent` (which also covers the
  bootstrap profile), then dials the new port: the core answers a reload with
  204 even when it could not bind the port, and has already dropped the old
  listener, so a port that does not answer puts the old one back. Only then the
  system proxy follows (`SystemProxyService.Follow`, only a proxy that pointed
  at Hop on the old port) and the choice is saved (`mixed-port` file, apart from
  `settings.json` so a settings save cannot put an older one back). The saved
  port is validated at start (a corrupt or out-of-range one is an error). If the
  core cannot start and the chosen port is held by another program, `startCore`
  runs this time on the instance's own port (`FallBack`, only then, so a leftover
  core or one the helper runs is never mistaken for a taken port);
  the choice stays saved and the settings row says which port was skipped. The dial cannot tell
  the core from another program that took the port between the check and the
  bind. Tests keep `17891`; `TestMixedPortChange` covers the change, the
  rollback and the refusals against a real core.
- LAN access (`service/lan.go`) is the one thing that opens the mixed port to
  the network, and only while the user turned it on (`Settings.AllowLAN`, off
  by default). `LANState` is the live value every config built by
  `SubscriptionService.runtimeConfig` carries, like `TunFlag`: `applyLAN` sets
  `allow-lan`, `bind-address: "*"`, `lan-allowed-ips` to loopback and the
  private ranges only, and, unless the user chose no password
  (`Settings.LANNoPassword`, so older settings stay safe), `authentication`
  with a random password kept in `lan-credential` (0600) and
  `skip-auth-prefixes` for `127.0.0.1` and `::1`, so the system proxy and Hop's
  own requests need no account. Everything else (the controller, the core's
  DNS) names `127.0.0.1` itself and never follows
  `bind-address`; `TestLANAccess` checks that against a real core. Never widen
  `lanAllowedSources`, and never open any other port to the network. Once the
  helper is installed the core is the helper's and runs as root, and a root process must not parse
  requests from the whole internet, so the helper (`controllerKeys`,
  `checkLANSources`) accepts `allow-lan` only with a `lan-allowed-ips` list
  inside `helper.LANSources` (the one list the app writes too), and refuses a
  config with listeners of its own (the app writes none); `TestHelperServesItsCore` checks that
  against a real helper. That rule is a privileged boundary: widening it needs
  the user's say, and it changes `helper.Version` (now 13), which makes an
  installed older helper be replaced on the user's authorization.
- The unlock check is the services card and its dialog (`service/unlock.go`,
  `repository/unlock`). Its requests go through the mixed port, where the
  rules pick each service's route as they do for the user's traffic. A request
  cannot say which route the rules gave it, so `repository/unlock` reads that
  from `/connections` by the request's own local port while its connection is
  open (keep-alives off, one connection per request). It runs when the window
  is shown and, while the window is shown and focused, again every ten
  minutes (`refreshServices`, checked once a minute); a new check keeps the
  old results on screen until each service answers. The services and their
  order are `model.UnlockServices`; each check's endpoints were tried by hand
  from a region the service serves.
- Subscriptions are filtered by a whitelist (`service/runtime_config.go`):
  only `proxies`, `proxy-groups`, `proxy-providers`, `rules`, `rule-providers`,
  `sub-rules` pass through. Hop owns every other key. Never widen this list
  without a dry run of the generated config first. The one narrow exception
  is `service/node_dns.go`: `hosts` entries whose name is one of the
  subscription's own node servers, its encrypted `dns.nameserver`
  resolvers used only for the names those entries point at, and its
  encrypted `dns.proxy-server-nameserver` resolvers used only for node
  servers. Providers use them to send nodes through their nearest entry
  (measured 24-28 ms against 77-111 ms through public DNS); nothing else from
  `hosts` or `dns` is taken, and plain or local resolvers never are. A subscription may instead
  run with Hop's own template (`service/hop_rules.go`, rule source
  `hop`): then only its nodes (`proxies`, `proxy-providers`)
  are taken. A body that is not a Clash profile is read as node links with
  the pinned core's own converter (`github.com/metacubex/mihomo/common/convert`,
  kept at the bundled core's version) and always runs with the template;
  links never go to a third-party conversion service. The template's rules
  use only the shipped geodata, which main seeds into the core's home and
  into the config checks' directory. A profile the user adds from a local
  file or pasted text goes through exactly the same reading, whitelist and
  core test; Hop keeps a copy (0600, atomic) and never refreshes it, so the
  original file may move or vanish.
- The subscription link is a credential, and so is a local profile's content
  (it carries node passwords). Never log either, print it, put it in errors
  (use `subscription.Redact` / host or file name only), or paste it into chat.
- Hop's data lives in `~/Library/Application Support/hop/` (files mode 0600); the dev build's in `hop-dev/`.
- The log file is `logs/hop.log` there (`internal/repository/logfile`, 2 MiB, three files). It holds Hop's own
  `slog` output and the core's warnings and errors, never the core's info lines: those name the host of every
  connection, a browsing history. The log view's "Open log folder" (on the 活动 page) shows it; a user sends it for support.
  The TUN helper keeps its own log (`hop-helper.log` on Windows).

## Architecture

handler → service → repository, interfaces defined where they are used.

- `internal/model` — shared types only, no methods with logic.
- `internal/repository/mihomo` — core process (`process.go`), REST + WebSocket
  client (`client.go`, `monitor.go`). All controller calls go through
  `Client.do` with a per-request timeout; WebSocket streams go through
  `Client.stream` (read limit raised, the default 32 KiB is too small). A
  core that exits on its own is restarted by the runner's supervisor with
  bounded backoff (`supervise.go`); `Stop` and `Restart` never trigger it,
  and after five crashes in a row it gives up and tells the UI through
  `Runner.OnRestart`. The helper supervises its core with the same runner and
  counts the reports in its status (`helper.Status.Restarts`); the dashboard
  reads that every few seconds and shows a new one as it would its own
  core's, giving up included. Geodata that ships with the app is seeded into the
  core's home dir before the first start (`geodata.go`).
- `internal/repository/corerelease` and `corestore` — finding, downloading
  (SHA-256 checked against the digest GitHub publishes) and keeping upgraded
  cores under `<AppDir>/core`. The bundled core is never modified; an upgrade
  is a pointer file (`current.json`) to a downloaded one. `config.Load` runs
  `HOP_MIHOMO_BINARY` first, then the upgraded core, then the bundled one.
  `service.CoreService.Upgrade` checks a candidate with `mihomo -v` and `-t`
  on the running config before `mihomo.Runner.Restart`, or, while the core
  runs under the helper, before the helper's install, and the old core goes
  back when the new one does not come up. Core downloads go through Hop's own
  loopback proxy, never the system's or another client's. A download keeps
  its release archive beside the core (`corestore.ArchivePath`): the
  privileged helper takes a core only as a release archive, which it copies
  in (`plainfile.Read`: no links), checks against the digest GitHub
  publishes for that release (asked over TLS, through Hop's proxy) and
  unpacks itself, and it refuses a release older than the bundled one
  (`scripts/build-helper.sh` stamps that from `mihomo.version`). Nothing a
  caller sends runs as root before that check, so a process running as the
  user can never make the helper run its own binary. An install while the
  helper's core runs checks the archive first (through that core's proxy),
  then stops the core, puts the new file in place and starts it on the same
  config, and puts the previous file back when the new one does not come up.
  The helper runs the release Hop chose (`CoreService.ChosenVersion`): the
  move into the helper installs it when the helper reports another, and at
  start the dashboard has the helper follow (`TunService.FollowCore`) after an
  app update ships a newer one, fetching the archive of that release once
  when Hop has none (the bundled core). The administrator's
  install of the helper copies the bundled core in directly. The helper reads
  geodata through `plainfile.Read` too. This is a privileged boundary: never
  let the helper run or install a file it has not verified.
- `internal/repository/subscription` — downloads, retries with warnings,
  keeps the `subscription-userinfo` header.
- `internal/repository/exitip` — one HTTPS GET of
  `https://1.1.1.1/cdn-cgi/trace` through Hop's own loopback proxy, retried
  once with a warning and bounded to 8 s and 4 KiB; the reply's `ip=` is
  validated with `net/netip` and its `loc=` kept as an ISO 3166 alpha-2 code.
  The IP is the user's public address: keep it in memory only; never write it
  to disk, settings, logs, errors or fixtures.
- `internal/repository/profile` — atomic file store for subscription, meta,
  outbound mode and settings (`settings.json`).
- `internal/service` — business logic. View building (`view.go`) is pure:
  node-name parsing, region grouping, group kinds, route resolution. Keep new
  derivations pure and here, not in handlers. Providers name groups and
  nodes their own way, so anything read from a name (`ParseNode`, `ServiceOf`)
  is a keyword rule with a safe default, never an assumption about one
  provider; a tile or row must stay whole for any content.
- `internal/handler` — native UI. `Dashboard` holds UI state; background work
  runs in goroutines started in `Start` and hands results back through
  `Updater.Update` (UI thread only touches state). `MenuBar` is the Updater in
  production so the menu bar panel redraws with the window. Closing the
  window hides it and the Dock icon (activation policy accessory) and Hop
  keeps running; started at login (`mygo.App.WasOpenedAtLogin`) it starts
  that way. The route bar asks for the exit IP when the resolved exit, the
  mode or the core epoch changes; one lookup runs at a time and a reply for
  an older exit is dropped. While the core cannot be reached, each beat of
  `watchNetState` asks it again (`reconnect.go`, in the current epoch, quietly);
  when it answers, the view shows it and the streams start again on it. A
  stream that ends while the core runs on (a read that fails, a connection
  table past the read limit) opens again by itself (`streams.go`, the
  runner's 1s-30s backoff), reporting only the first end of a run. The login item itself lives in the system (`mygo.App`
  `OpenAtLogin`), not in Hop's settings; never turn it on for a dev build.
- `config` — startup settings; `main.go` wires everything. User settings
  (`service/settings.go`: appearance, delay test timeout, subscription
  interval, geodata updates, color theme and window clarity) load before the UI and are
  validated against the offered choices; the main window's theme is
  `d.windowTheme(c)`, which applies the chosen appearance, color theme and
  clarity; the flyout uses the same palette through `d.theme(c)` with opaque
  cards.
- `mygo.json` — the update public key and the `updates.privateKey` path.
  `service/updates.go` wraps `mygo.Updater`: the settings 版本 row checks; the
  row and the flyout download and install, then `mygo.App.Relaunch`. The manifest and
  the archive come through Hop's own mixed port: `repository/appupdate` is the
  `mygo.Updater.SetSource` that `NewAppUpdateService` installs (mygo still
  checks the signature); mygo's own fetch, which goes direct or through the
  system proxy, is never used, and a platform with no published release does
  not update itself. Never change `http.DefaultTransport`/`DefaultClient`
  globally to route it. The
  quit releases (system proxy, helper core) run in `mygo.App.OnQuit`, which
  fires before a Relaunch's new instance starts; `App.Run` returns only after
  finish, so the releases must not move back below it.

WebSocket is `github.com/coder/websocket`, chosen over faster server-oriented
libraries such as gws: Hop only reads four loopback streams at about one
message a second, and `Read(ctx)` gives the clean shutdown on cancel. Do not
swap it for throughput.

Verify any mihomo API shape against the running core before relying on it
(`curl` with the secret from Hop's own `config.yaml`); do not code from memory.

## Design system

All sizes come from `internal/handler/style.go`, and the control metrics
(`switchHeight`, `opticalLift`) from `motion.go`; do not introduce raw numbers
for font sizes, weights, gaps or radii in views.

- Layout: the main window follows the user's finished glass design. The base is the window's own colour; the header
  and the sidebar are tonal veils, the content column carries a lighter one,
  separated by full-width and full-height hairlines, and the content reaches the
  window's bottom edge (there is no status bar). Under the header the body is
  the sidebar | one vertical hairline | content. The sidebar runs the window's
  height: the subscription in use on a card at its top (picker, the `Hop 智能规则`
  tag only while the profile runs Hop's rules, usage, expiry, refresh and
  manage) and the groups. The content column
  scrolls as one: the hero card, the control bar (`homecards.go`: the system
  proxy and TUN as two switches, then the outbound mode as three buttons, in
  the order it happens, on one capsule; in a narrow window the mode wraps under
  the switches), the services
  card (one strip, name, tiles and buttons side by side, from
  `servicesStripMinWidth` of content width, and two rows under it), one toolbar (the
  region filters on the left; the order and the speed test on the right, with
  no title: the sidebar and the hero already say which group and where
  traffic leaves) and one grid
  of node tiles. What is rarely used stays out of the home: the LAN proxy and
  the memory Hop and its core hold are rows in the settings. Under the header
  one strip (`notice`) shows each condition from `service.Conditions` (the
  user wants the system proxy or TUN on and another app holds it) and nothing
  while all is well. A condition says what happened and what to do, has no
  button that takes the thing back (Hop never takes the system proxy or the
  routes from another app) and ends when the system does; the flyout's hint
  for that pill gives way to it. A failed action is a toast instead
  (`failure.go`), in the window and in the flyout, each showing it once: an
  opaque card at the bottom with what failed, why in the user's words
  (`service.FailureReasonOf`, which reads only what an error really says and
  else says nothing) and the error itself under Details, to copy for a
  report. It goes after eight seconds, stays while the pointer rests on it
  and, with Details open, until closed. There is one such card at a time: a
  new failure takes its place, so one cause that fails several steps (a core
  that stopped answering) shows once, not as a stack. The
  header holds no switch: on the right it says, read only, whether Hop carries
  the traffic (the same dot and words as the flyout) and, while the core
  answers, the port it listens on (tooltip: the address), so every page shows the
  state while the switches live on the home page. The pages are 节点, 活动,
  统计 and 设置: 活动 is what is happening now, the connections or the core's
  log under one switch in its heading (`activity.go`; the log is rarely read,
  so it is a view of that page and not a tab of its own). Node tiles and the
  lists, charts and tables on the other pages
  are translucent cards, as the design shows. Dialogs, picker popups, tooltips,
  toasts and the menu-bar flyout stay opaque cards.
- The hero is one card: the panel glass with the theme's own accent mixed in
  (`heroFace`, so it follows every palette and appearance; never a fixed
  colour), in the window's ink: the ring gauge with the exit's flag (outer arc
  download, inner upload, both easing to the traffic and then resting), the
  exit's name with its latency pill, the `经 …` line, its exit IP and its
  facts as chips; on the right the two speeds, over a dot map of the world that
  fills the card. The only extra over a plain card is a faint light behind
  the gauge (`heroGlow`) whose colour is the state (the accent while Hop
  carries the traffic, red while the core cannot be reached, grey otherwise;
  `dangerFill`, since the glass palette's Danger is a pale ink) and whose
  strength follows the download; the download arc has a soft stroke under it.
  The map (`worldmap.go`: 5-degree land cells baked once into a bitmap per size and colour, 16 rows
  tall whatever the card's width, the land repeating past 180 degrees, fading
  in from the left so the exit's name stays on a quiet ground; then the route as
  a bowed line from the user to the exit, going the short way round the earth).
  The user's end is the system's time zone (`repository/zoneinfo`, from the zone
  table, offline: never an IP lookup, and nothing at all where the system names
  no zone); the exit is placed by `service.ExitPlace`: the country the exit's
  address was measured in, else the flag in the node's name, else not placed (no
  line is drawn; nor when the exit is within 12.5 degrees of the user, where a
  line shows nothing and only the exit is marked), and the map's tooltip says which. Countries are placed by
  `service/country_point.go`, so add a code there before expecting it on the
  map. The map never follows the traffic and never animates; the speeds stay at
  the card's right edge over it.
  Keep the card's size: it was made larger once and lost its refinement. All
  of it eases and then rests; nothing animates on its own. The speeds wrap
  under the exit in a narrow window, and the map is dropped below
  `heroMapMinPane`. It has no current-line caption, and the window has no
  traffic plot on the home (the stats page has the charts). The flyout has the same
  card (`heroFace`) around its own smaller gauge, the exit's name and the groups
  it passes, then the speeds with the latency at the right end (no plot, no
  chips: the name gets the room); fading to half while the core is up but nothing sends traffic to it; then the
  two traffic switches as pills and, below them, the three modes as one
  segmented control (`flyoutModes`), in the order of the window's control bar; its header carries the status and, as two small icons, opening the window
  and quitting; above its routes, the
  subscription in use shows eight characters of its name, a menu of the saved
  ones with the whole name and the one in use checked, so a profile can be
  switched without opening the window. The row names no group, as the window's
  toolbar does; with no subscription in use it offers adding one, which opens
  the window's add dialog.
- Node tiles: the chosen tile is filled with the accent (`onAccentTheme` is
  its ink) and carries a check; there is no choice ring. The region filters
  (`regionChips`: the groups and DIRECT as 线路 first, then 全部, then one per
  region) choose what the grid shows. Until the user chooses, a group that
  has groups and DIRECT shows them (`activeFilter`), so the first view is
  short; 全部 lists every option in titled sections, the groups first, never
  one flat list. The filters sit in one row: the regions that do not fit are
  under 更多 (`splitRegionChips`); a filter left over from another group is
  that group's default.
- Type: 11 caption, 12 secondary, 13 body/controls and page tabs, 14 tile
  and section titles, 18 page headings, 22 the hero's exit, 30 the stats
  total. Weights 500/600/700 only. Numbers use `FontFeatures("tnum")`.
- Radii: chips 4, tiles 10, controls 8, cards and dialogs 12; capsules
  (buttons, switches, status) are `switchHeight` (28) tall with fully rounded
  ends.
- Glass materials live in `theme_glass.go`; the 海蓝 and 暮紫 palettes and
  static backdrop live in `theme_palette.go`. The backdrop is blurred before
  the base veil `(100-clarity)/100` and the regional veils are painted; cards
  blur what lies under them. Never blur the content or draw the backdrop over
  it. 海蓝 is the default theme, with 68% clarity. 设置 → 通用 → 主题 changes
  the palette independently of appearance and persists it. 窗口通透度 changes
  the base veil live on macOS; existing saved clarity values are preserved.
- The Hack theme (`theme_hack.go`, named Hack in both languages) is the
  exception to all of that: one fixed dark palette, a terminal's phosphor
  green on black in JetBrains Mono (`Theme.Font`; the four weights are
  embedded in `fonts/`, SIL OFL, and registered by `RegisterFonts` at start,
  so macOS and Windows draw the same glyphs, with Chinese falling back to the
  system face), with no light or dark variant, and never the window's
  material or the flyout's vibrancy. Its backdrop (the base with a faint green
  light at the top left) sits under veils of the base that the header,
  sidebar and node area carry; cards are opaque. `hackTheme(t)` tells it
  apart; `AppearanceSource` forces the dark native chrome, `flyoutVibrancy`
  returns none, and the settings hide 外观 and 窗口通透度. A new
  theme-dependent colour needs a branch for it. The whole window carries a
  CRT's look: a glow under every text (`hackTextGlow`, set on the root in
  `View`) and `hackScanlines` over everything (scanlines and dark corners,
  pointer passes through). It also has its own home (`hack_home.go`, from
  `nodesPage`): a hero box (the exit's words, `hack_map.go`'s dot map of the
  world from the land mask in `hack_land.go`, which `scripts/landmask`
  writes from Natural Earth), then the capture box (the two switches, the mode
  and the subscriptions), the routes tree (`service.ExitBranches`: each exit
  with the groups that lead there; a click opens `hackPickerDialog`, the
  group's nodes as rows) and the services. Under `hackStackWidth` the routes
  move under the other two, and a short window scrolls. The header has no
  rule under it. Bars are drawn (solid cells and a stippled bitmap), never
  glyphs, so they look the same in any font.
- Colours: theme tokens only, one hue family. Accent (sky blue) = route,
  download, rings, bars, selection; coloured text takes the deeper
  `accentInk`. Upload (ring inner arc, plot upload line, ↑) is a blue-slate
  `uploadColor`. Success marks only the live proxy/TUN pill and the core
  dot; Warning and Danger mark only latency tiers, genuine warnings and
  errors. Node chips and bars are neutral. Brand gradient (`brand.go`) only
  on the mark and wordmark, starting from the accent.
- Buttons: always `button(...)` / `iconButton(...)` from `buttons.go` with
  `primaryButton`, `mainSoftButton` or `mainDangerButton` on main pages;
  `softButton`/`dangerButton` remain for the flyout and dialogs. Never
  `ui.Button`, `ui.PrimaryButton` or `ui.Segmented`. The header's page switch
  is `pageTabs` (a translucent track with a solid light pill that slides to
  the chosen page); settings and mode
  choices are `slidingSwitch`, on/off settings `ui.Switch`. In the window, the
  system proxy and TUN are the control bar's `captureToggle`s (green while on,
  a spinner in place of the switch while the change runs, a breathing ring
  while neither is on and nothing else holds them; what each does, or who holds
  it, is its tooltip) and the outbound mode is three buttons after them (the
  chosen one filled with the accent); the flyout keeps all three as
  `togglePill` (`pill.go`). Text actions are `textButton`.
- Icons: 24-unit SVG strokes in `icons.go`, tinted by text colour.
- CJK text in small controls sits ~1px low: apply `Translate(0, -opticalLift)`.
- UI copy is sentence-short, in the user's terms, in both languages (see
  Languages). No ALL-CAPS labels, no `·` joined meta strings, no decorative
  eyebrows. The TUN switch is called "TUN" in both languages; its helper is
  "增强组件" / "Helper".
- The mark's geometry lives in `trayicon.go`: `markArcs`/`markBall` for
  `hopMark` in the window, and `trayArcs`/`trayBall`, redrawn for the 18 points
  of the menu bar (a smaller ball clear of the second arc). The menu bar icon
  shows the state (`Dashboard.trayState`): a faint template mark with a hollow
  ball while Hop carries no traffic, and its own fixed full-colour gradients
  while the system proxy (sky to cyan) or TUN (blue to violet) is on, or red
  when the core failed (`trayVisualFor`, one per menu bar appearance). These
  are the one place outside the theme tokens: the menu bar is not the window
  and follows no palette.

## Languages

Hop shows English or Simplified Chinese: the system's, or the one chosen in
Settings (`model.Settings.Language`, applied with `mygo.App.SetLocale`, at
once and at every start). The messages are `locales/en.json` (the source) and
`locales/zh-Hans.json`; `go tool mygo generate` writes `locales/catalog_gen.go`
(commit it), and `go tool mygo i18n check` checks the catalogs.

- Never type UI text in Go. Add a message to both catalogs and say it with
  `locales.Xxx(args)`. Plurals and word order belong in the message
  (`{count, plural, one {…} other {…}}`), never in a concatenation.
- Say messages in a function, never in a package-level `var` or `const`: a frame
  is built again for every frame and follows the language, a package variable
  keeps the language of the start. `locales/usage_test.go` fails on both that
  and on Chinese typed into `internal/handler`, and on a message nothing says.
- Names that are data stay as they are: the groups of Hop's template ("节点选择",
  "自动选择"), the words that match node and group names (`serviceof.go`,
  `hop_rules.go`, `view.go`'s tables), and what a provider wrote. Element keys
  (`.Key("…")`) are never shown.
- Logs and errors for the log stay English. An error the user reads is a message,
  as a `service.ExplainedError` (`Reason: locales.Xxx()`, and the `Cause` when
  there is one), so a failure's toast says it as its reason.
- English is longer. Switches and page tabs widen to their labels
  (`fitSegment`); rows that can run out of room wrap or truncate. Look at both
  languages (`MYGO_LOCALE=en` in a preview test, `go tool mygo dev -lang en`) at
  860 and at 700 pixels.
- The Windows service's name and description (`helper/winsetup.go`) are English:
  the helper that writes them has no language to follow.

## Motion

Motion shows change: switches and tabs slide, numbers roll, and the spinner
turns while work runs. The hero's gauge arcs ease to the traffic and then
rest. Continuous drawings
(spinners, the flyout's live pulse) must animate in `Draw` with `p.Now()` +
`p.AnimationFrame()` so they only repaint; never use `Loop`/per-frame state
that rebuilds the whole view. Springs (`ui.Snappy`) for moves, `AnimateColor`
for fills. One orchestrated entrance (the flyout), no scattered fade-ins.

## MyGo pitfalls

- Keys must be unique among siblings, or development builds panic. Dedupe
  data in the service (see the option dedupe in `buildGroup`).
- Panes that scroll inside a flex row need `.Basis(0).MinHeight(0)` on the
  row, the pane and its `Scroll`, or content spills over the header.
- Never store `ui.Element` in state; never touch state off the UI thread.
- `Transition` enter animations do not play on a window's first frame; use
  `Keyframes` (see `entrance`).
- Read MyGo's source for APIs (`go list -m -f '{{.Dir}}' github.com/egoist/mygo`),
  and `.agents/skills/mygo-maintenance/SKILL.md`.

## Verify every change

1. `gofmt -l .` prints nothing, `go vet ./...` and `go tool mygo vet .` pass.
2. `HOP_MIHOMO_BINARY="$PWD/resources/darwin-arm64/bin/mihomo" go test ./...`
   — the integration test starts a real core on 17891/19091. This is Hop's
   own bundled core, which CI uses too (run `scripts/fetch-mihomo.sh` if it is
   missing); never depend on another client being installed.
3. For UI changes, render and look at the result before claiming it works.
   `internal/handler/shots_test.go` does it with sample data (the nodes,
   activity, stats and settings pages, the add-rule dialog and the menu bar
   panel, light and dark): `HOP_SHOTS_DIR=<dir> MYGO_LOCALE=zh-Hans go test
   ./internal/handler -run TestShots -count=1`, then again with
   `MYGO_LOCALE=en`; it does nothing without `HOP_SHOTS_DIR`, so it is not
   part of the test run. Add the page or state you changed to it. For
   anything else (another size, a state it lacks) write a temporary test the
   same way (`ui.NewTester`, `SetScale(2)`, `SetDark`, `SetTitleBar`,
   `Advance` past animations, `Image()` → PNG) and delete it afterwards.
4. If `go tool mygo dev` is running, confirm it rebuilt (`✓ Rebuilt`) and its
   log has no `panic`. Editing files restarts the core: wait before querying it.
5. Report what was verified and what was not (real-window interaction,
   animation feel) honestly.

## Tests

Do not add unit tests by default. The one integration test
(`internal/integration`) covers import, the whitelist, reload, usage header,
token redaction and restart from the store; extend it when those paths change.
`TestWindowsTunEndToEnd` installs the helper service and takes the routes
over, so it runs only with `HOP_WINDOWS_TUN_E2E=1`, which only the Windows
CI job (a disposable runner) sets; never set it on a machine someone uses.

## Distribution

Hop is for the user and colleagues for now, shipped ad hoc signed without an
Apple Developer ID, as one universal app for Apple silicon and Intel (mygo
combines the two pinned cores and helpers). Colleagues install with `curl -fsSL
https://github.com/marukolibro/Hop/releases/latest/download/install.sh | sh`
(curl sets no quarantine attribute, so Gatekeeper lets the app open). That
script is made by `mygo build` and uploaded with each release, so it matches
the release it came with: it checks the archive's size and Ed25519 signature
against `updates.publicKey`, quits a running Hop, replaces the bundle in
`/Applications` (else `~/Applications`) without sudo, and has `--uninstall`.
The `install.sh` in this repository only forwards to it, so the address in
older instructions keeps working, and hands over to PowerShell in Git Bash.
The private key must
stay outside the repository and out of output; `mygo.json` only points at
its path.

Icons: `resources/icon.png` is the master, a square that fills the canvas
(the README and `mygo dev` use it). Windows and macOS before 26 draw no mask
around an icon, so the release builds swap in a rounded tile on a transparent
canvas with a soft shadow, copied over `resources/icon.png` before `mygo
build`: `packaging/icon-macos.png` (824 pixel tile, the macOS icon grid) in the
macOS job and `packaging/icon-windows.png` (944 pixel tile) in the Windows job.
macOS 26 and later mask a square icon themselves and show the rounded one as
it is. Both are made from the master by `scripts/platform-icon.swift`, which
needs a Mac (`swift scripts/platform-icon.swift resources/icon.png
packaging/icon-macos.png 824`, and `... packaging/icon-windows.png 944`); run
it again when the artwork changes. `docs/icon.png` and `docs/favicon.png` are
the Windows tile at 128 and 64 pixels. `mygo dev` shows the square icon.

The Windows counterpart is the `install.ps1` that `mygo build` makes
(`irm .../releases/latest/download/install.ps1 | iex`): it downloads the
installer (`hop-setup-<version>-amd64.exe`), checks its SHA-256 against the
release's `SHA256SUMS`, closes a running Hop and, if Hop is still running ten
seconds later, stops it, then runs the installer silently (per user, no
administrator rights). Stopping skips Hop's own quit work, which puts the
system proxy back. The repository's `install.ps1` only forwards to it. Neither
script has been run on a real Windows PC by us, so try the release's one on a
real PC after a MyGo upgrade.

Releases use a dual-track layout on GitHub, built by `.github/workflows/release.yml`
when a `v<version>` tag is pushed: it checks the tag against `mygo.json` and
`CHANGELOG.md`, builds and signs with the `MYGO_UPDATER_PRIVATE_KEY` repository
secret (`mygo.json` sets `updates.url` to the persistent non-latest `updates`
release and `updates.deltas` to 2), uploads the update archives (`.tar.gz`),
delta patches (`.delta`), and staged manifests (`staging-<version>-update-*.json`)
to the `updates` release, and uploads only the user-facing downloads
(`hop-setup-<version>-amd64.exe`, `SHA256SUMS`, `install.sh`, `install.ps1`, plus
the two tiny `update-*.json` files while `LEGACY_MANIFEST_BRIDGE` stays `"true"`
for `<= 0.6.9` clients) to the draft `v<version>` release. When a person publishes
that draft, `.github/workflows/publish-updates.yml` promotes the staged manifests
to live on `updates` and prunes obsolete archives and deltas. `ci.yml` runs the
checks of "Verify every change" on every push and pull request. Locally,
`scripts/release.sh` runs a `--dry-run` universal macOS build and check. Never use
shared or third-party signing certificates. A Developer ID with notarization
(MyGo's `macos.signingIdentity` and `notarize`) waits for a public release.

## Website

`docs/` is the GitHub Pages site (`https://marukolibro.github.io/Hop/`): one
static `index.html`, no build step, English and Chinese in the same file
(`data-l="zh"` / `data-l="en"` spans; the language follows the browser, the
scheme the system). Its pictures are `docs/assets/<lang>/<page>-<light|dark>.webp`,
made from the PNGs in `docs/screenshots/` (Chinese, which the Chinese README
uses) and `docs/screenshots/en/` (English, for `README.md`) with
`cwebp -q 84 -alpha_q 90`. Retake them with `shots_test.go` as in "Verify
every change" (the names nodes, connections, stats, add-rule and menubar are
the ones the READMEs and the site use), and convert again after a UI change. Keep the
page plain: a sentence and a real screenshot per section, no decoration.
Check it at desktop and phone width, in both languages and both schemes.

The page follows the `landing-page-design` skill (from
`elayadesign/ai-design-skills`, kept locally in `.claude/skills/` and not committed): Tailwind's type scale and radii, the fixed
spacing steps, the decelerating `--ease` curve with transform and opacity only,
scroll reveals and the tagline through `IntersectionObserver` / one
`requestAnimationFrame` scroll handler, and no italics, background gradients or
hyphens in the English copy. Two deliberate departures: the hero heading has
no gradient, and Chinese headings are one size smaller than the Latin ones so
they keep their line breaks. Geist is self-hosted in `docs/assets/fonts/`
(SIL OFL) rather than loaded from Google Fonts, so a visit sends nothing to a
third party. `docs/social-preview.png` (1280×640) and `docs/404.html` belong
to the same design; redo the preview when the hero changes.

## Git

Small commits with messages that say why. End commit messages with the
co-author line the session's attribution instructions give. Do not push or
rewrite history without being asked. Changes made by other agents will be
reviewed later, so keep each commit focused and self-explanatory.
