package service

import (
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/i18n"

	"hop/internal/model"
	"hop/locales"
)

// countryNames names the regions providers use most, by flag.
var countryNames = map[string]string{
	"🇭🇰": "香港", "🇹🇼": "台湾", "🇯🇵": "日本", "🇸🇬": "新加坡", "🇰🇷": "韩国",
	"🇺🇸": "美国", "🇬🇧": "英国", "🇩🇪": "德国", "🇫🇷": "法国", "🇳🇱": "荷兰",
	"🇨🇦": "加拿大", "🇦🇺": "澳大利亚", "🇷🇺": "俄罗斯", "🇮🇳": "印度", "🇹🇷": "土耳其",
	"🇲🇾": "马来西亚", "🇹🇭": "泰国", "🇵🇭": "菲律宾", "🇻🇳": "越南", "🇦🇷": "阿根廷",
	"🇧🇷": "巴西", "🇮🇩": "印度尼西亚", "🇲🇴": "澳门", "🇨🇳": "中国", "🇨🇭": "瑞士",
}

// regionWord is a way providers write a region at the start of a node's
// name, with the alpha-2 code of the flag that region groups under.
type regionWord struct {
	word string
	code string
}

// regionWords are the ways providers write a region at the start of a
// node's name, longest first so "South Korea" wins over "Korea". A name
// keeps the provider's own wording as its region.
var regionWords = sortedLongestFirst([]regionWord{
	{"香港", "HK"}, {"台湾", "TW"}, {"臺灣", "TW"}, {"日本", "JP"}, {"新加坡", "SG"},
	{"狮城", "SG"}, {"韩国", "KR"}, {"美国", "US"}, {"英国", "GB"}, {"德国", "DE"},
	{"法国", "FR"}, {"荷兰", "NL"}, {"加拿大", "CA"}, {"澳大利亚", "AU"}, {"澳洲", "AU"},
	{"俄罗斯", "RU"}, {"印度", "IN"}, {"土耳其", "TR"}, {"马来西亚", "MY"}, {"泰国", "TH"},
	{"菲律宾", "PH"}, {"越南", "VN"}, {"阿根廷", "AR"}, {"巴西", "BR"}, {"印度尼西亚", "ID"},
	{"印尼", "ID"}, {"澳门", "MO"}, {"中国", "CN"}, {"瑞士", "CH"},
	{"Hong Kong", "HK"}, {"Taiwan", "TW"}, {"Japan", "JP"}, {"Singapore", "SG"},
	{"South Korea", "KR"}, {"Korea", "KR"}, {"United States", "US"}, {"USA", "US"},
	{"United Kingdom", "GB"}, {"UK", "GB"}, {"Germany", "DE"}, {"France", "FR"},
	{"Netherlands", "NL"}, {"Canada", "CA"}, {"Australia", "AU"}, {"Russia", "RU"},
	{"India", "IN"}, {"Turkey", "TR"}, {"Malaysia", "MY"}, {"Thailand", "TH"},
	{"Philippines", "PH"}, {"Vietnam", "VN"}, {"Argentina", "AR"}, {"Brazil", "BR"},
	{"Indonesia", "ID"}, {"Macau", "MO"}, {"Macao", "MO"}, {"China", "CN"},
	{"Switzerland", "CH"},
})

// placeWords are regionWords and the cities providers name nodes after. A city
// places a name without a flag; after a flag it is part of the node's title.
var placeWords = sortedLongestFirst(slices.Concat(regionWords, []regionWord{
	{"东京", "JP"}, {"大阪", "JP"}, {"首尔", "KR"}, {"台北", "TW"}, {"洛杉矶", "US"}, {"圣何塞", "US"},
	{"硅谷", "US"}, {"西雅图", "US"}, {"纽约", "US"}, {"芝加哥", "US"}, {"达拉斯", "US"}, {"伦敦", "GB"},
	{"法兰克福", "DE"}, {"巴黎", "FR"}, {"阿姆斯特丹", "NL"}, {"多伦多", "CA"}, {"温哥华", "CA"},
	{"悉尼", "AU"}, {"墨尔本", "AU"}, {"莫斯科", "RU"}, {"孟买", "IN"}, {"伊斯坦布尔", "TR"},
	{"吉隆坡", "MY"}, {"曼谷", "TH"}, {"马尼拉", "PH"}, {"胡志明", "VN"}, {"河内", "VN"},
	{"圣保罗", "BR"}, {"雅加达", "ID"}, {"苏黎世", "CH"},
	{"Tokyo", "JP"}, {"Osaka", "JP"}, {"Seoul", "KR"}, {"Taipei", "TW"}, {"Los Angeles", "US"},
	{"San Jose", "US"}, {"Silicon Valley", "US"}, {"Seattle", "US"}, {"New York", "US"},
	{"Chicago", "US"}, {"Dallas", "US"}, {"London", "GB"}, {"Frankfurt", "DE"}, {"Paris", "FR"},
	{"Amsterdam", "NL"}, {"Toronto", "CA"}, {"Vancouver", "CA"}, {"Sydney", "AU"},
	{"Melbourne", "AU"}, {"Moscow", "RU"}, {"Mumbai", "IN"}, {"Istanbul", "TR"},
	{"Kuala Lumpur", "MY"}, {"Bangkok", "TH"}, {"Manila", "PH"}, {"Hanoi", "VN"},
	{"Sao Paulo", "BR"}, {"Jakarta", "ID"}, {"Zurich", "CH"},
}))

// countryFlags are countryNames by alpha-2 code, plus UK as another way
// providers write GB. A name without a flag finds its region through them.
var countryFlags = func() map[string]string {
	flags := make(map[string]string, len(countryNames)+1)
	for flag := range countryNames {
		flags[flagCode(flag)] = flag
	}
	flags["UK"] = flags["GB"]
	return flags
}()

func sortedLongestFirst(words []regionWord) []regionWord {
	out := slices.Clone(words)
	slices.SortStableFunc(out, func(a, b regionWord) int { return len(b.word) - len(a.word) })
	return out
}

var (
	multiplierPattern = regexp.MustCompile(`(?i)^\d+(\.\d+)?\s*[x×]$`)
	// planKeywords mark entries providers add to the proxy list to show
	// account details; they are not proxies.
	hanPlanKeywords = []string{
		"剩余", "流量", "到期", "过期", "重置", "官网", "套餐", "客服", "公告", "已用", "有效期",
	}
	asciiPlanKeywords = []string{
		"expire", "traffic", "reset",
	}
	// planShapes find account details by their form, for providers that
	// write them without any keyword, such as "61.10 GB | 200 GB": a data
	// amount (a unit with B, so "1Gbps" or "10G" bandwidth notes are not
	// one), a date, or a web address. A bare domain is not one: a
	// self-hosted node may be named after its server.
	planShapes = []*regexp.Regexp{
		regexp.MustCompile(`(?i)\d+(\.\d+)?\s*[kmgtp]i?b\b`),
		regexp.MustCompile(`\d{4}\s*[-/.年]\s*\d{1,2}\s*[-/.月]\s*\d{1,2}`),
		regexp.MustCompile(`(?i)https?://|www\.`),
	}
)

// BuildView turns a snapshot of the core into what the dashboard shows for
// mode. Rule mode follows catchAll, the first Match rule's target, or DIRECT
// when there is none. Global mode follows GLOBAL; direct mode skips proxies.
func BuildView(snapshot model.Snapshot, mode string, catchAll string) model.ProxyView {
	byName := make(map[string]model.ProxyGroup, len(snapshot.Groups)+1)
	for _, g := range snapshot.Groups {
		byName[g.Name] = g
	}
	if snapshot.Global.Name != "" {
		byName[snapshot.Global.Name] = snapshot.Global
	}
	picks := make(map[string]string, len(byName))
	groups := snapshot.Groups
	if mode == model.ModeGlobal {
		groups = append([]model.ProxyGroup{snapshot.Global}, snapshot.Groups...)
	}
	main := slices.IndexFunc(groups, func(g model.ProxyGroup) bool { return g.Type == model.GroupSelector })
	view := model.ProxyView{Mode: mode, Groups: make([]model.GroupView, len(groups))}
	for i, g := range groups {
		view.Groups[i] = buildGroupWithPicks(g, byName, snapshot, picks)
		view.Groups[i].Kind = groupKind(g, i == main, byName)
		view.Groups[i].Pick = pickLabel(g.Selected)
		if exit := finalPickCached(g.Name, byName, picks); exit != "" {
			view.Groups[i].Exit = describeNode(exit, snapshot)
		}
	}
	if mode == model.ModeGlobal {
		view.Groups[0].Label = locales.ModeGlobal()
	}
	view.Plan = planNotes(snapshot.Groups)
	start := catchAll
	switch mode {
	case model.ModeGlobal:
		start = snapshot.Global.Name
	case model.ModeDirect:
		start = "DIRECT"
	}
	if start == "" {
		start = "DIRECT"
	}
	view.Route = resolveRoute(start, byName, snapshot)
	return view
}

func buildGroup(g model.ProxyGroup, groups map[string]model.ProxyGroup, snapshot model.Snapshot) model.GroupView {
	return buildGroupWithPicks(g, groups, snapshot, nil)
}

func buildGroupWithPicks(g model.ProxyGroup, groups map[string]model.ProxyGroup, snapshot model.Snapshot, picks map[string]string) model.GroupView {
	selectable := g.Type == model.GroupSelector || g.Type == model.GroupURLTest || g.Type == model.GroupFallback
	view := model.GroupView{Name: g.Name, Label: g.Name, Type: g.Type, Selected: g.Selected, Fixed: g.Fixed, Selectable: selectable, Service: ServiceOf(g.Name)}
	regionIndex := map[string]int{}
	// A profile may list an option twice; it is still one choice.
	seen := map[string]bool{}
	for _, name := range g.Options {
		if isPlanNote(name) || seen[name] {
			continue
		}
		seen[name] = true
		if _, isGroup := groups[name]; isGroup || name == "DIRECT" || name == "REJECT" {
			view.Others = append(view.Others, optionNodeCached(name, groups, snapshot, picks))
			continue
		}
		node := describeNode(name, snapshot)
		// The flag groups the node, whether the name leads with one or
		// names only its region; a name that names neither joins the
		// profiles Hop cannot place.
		key, label := node.Flag, node.Region
		switch {
		case key == "":
			key, label = locales.SidebarOther(), locales.SidebarOther()
		case label == "":
			label = regionName(node.Flag, true)
		}
		i, known := regionIndex[key]
		if !known {
			i = len(view.Regions)
			regionIndex[key] = i
			view.Regions = append(view.Regions, model.RegionView{Flag: node.Flag, Name: label})
		}
		view.Regions[i].Nodes = append(view.Regions[i].Nodes, node)
	}
	return view
}

// groupKind sorts a group by what it is for: the first manual selector is
// the main group; groups that pick by delay are automatic; a selector over
// other groups only, such as "Netflix", routes a service; a selector named
// after a flag lists a region's nodes.
func groupKind(g model.ProxyGroup, main bool, groups map[string]model.ProxyGroup) string {
	switch {
	case main:
		return model.GroupKindMain
	case slices.Contains(autoGroupTypes, g.Type):
		return model.GroupKindAuto
	case g.Type == model.GroupSelector && onlyRoutes(g.Options, groups):
		return model.GroupKindRouting
	}
	if _, isRegional := LeadingFlag(g.Name); isRegional {
		return model.GroupKindRegion
	}
	return model.GroupKindOther
}

// onlyRoutes reports options that are all groups or built-in outbounds.
func onlyRoutes(options []string, groups map[string]model.ProxyGroup) bool {
	if len(options) == 0 {
		return false
	}
	for _, name := range options {
		if _, isGroup := groups[name]; !isGroup && name != "DIRECT" && name != "REJECT" {
			return false
		}
	}
	return true
}

// pickLabel words a group's direct choice for the sidebar.
func pickLabel(selected string) string {
	switch selected {
	case "DIRECT":
		return locales.RouteDirect()
	case "REJECT":
		return locales.RouteReject()
	}
	node := ParseNode(selected, nil)
	if node.Flag == "" {
		return selected
	}
	return strings.TrimSpace(node.Flag + " " + NodeTitle(node))
}

// NodeTitle names a node by its region and title, as "Hong Kong 01". A name
// without a leading flag is a title that says its region itself.
func NodeTitle(node model.NodeView) string {
	return strings.TrimSpace(node.Region + " " + node.Title)
}

// optionNode describes an option that is not a proxy: a group shows the
// node it picks now and that node's delay.
func optionNode(name string, groups map[string]model.ProxyGroup, snapshot model.Snapshot) model.NodeView {
	return optionNodeCached(name, groups, snapshot, nil)
}

func optionNodeCached(name string, groups map[string]model.ProxyGroup, snapshot model.Snapshot, picks map[string]string) model.NodeView {
	node := model.NodeView{Name: name, Title: name}
	// A region's group names its flag once, in the line under the title.
	if flag, isRegional := LeadingFlag(name); isRegional {
		node.Title = strings.TrimSpace(strings.TrimPrefix(name, flag))
	}
	switch name {
	case "DIRECT":
		node.Via = locales.ViewDirect()
		return node
	case "REJECT":
		node.Via = locales.ViewReject()
		return node
	}
	pick := finalPickCached(name, groups, picks)
	if pick == "" {
		return node
	}
	picked := ParseNode(pick, snapshot.Delays)
	node.Via = strings.TrimSpace(picked.Flag + " " + NodeTitle(picked))
	if picked.PlanNote {
		node.Via = locales.PlanInfoNode()
	}
	node.Delay = picked.Delay
	return node
}

// finalPick follows a group's choice through nested groups to a proxy, ""
// when the chain ends without one.
func finalPick(name string, groups map[string]model.ProxyGroup) string {
	return finalPickCached(name, groups, nil)
}

func finalPickCached(name string, groups map[string]model.ProxyGroup, memo map[string]string) string {
	if memo != nil {
		if cached, ok := memo[name]; ok {
			return cached
		}
	}
	current := name
	result := ""
	for range len(groups) + 1 {
		g, isGroup := groups[current]
		if !isGroup {
			result = current
			break
		}
		current = g.Selected
	}
	if memo != nil {
		memo[name] = result
	}
	return result
}

// describeNode is ParseNode with what the core knows of the proxy: its
// protocol and whether it carries UDP.
func describeNode(name string, snapshot model.Snapshot) model.NodeView {
	node := ParseNode(name, snapshot.Delays)
	facts := snapshot.Facts[name]
	node.Protocol, node.UDP = facts.Protocol, facts.UDP
	return node
}

const nodeParseCacheMax = 4096

type nodeParseKey struct {
	locale string
	name   string
}

var (
	nodeParseCacheMu sync.RWMutex
	nodeParseCache   = make(map[nodeParseKey]model.NodeView, 256)
)

// ParseNode takes a proxy name apart, as "🇯🇵日本高速01|CTCU|0.5x" into the
// title "高速01", the tag "CTCU" and the multiplier "0.5x". A name without a
// leading flag keeps its text whole, the region word included, and still gets
// the flag of the region it names, as "GB-1-02" does.
func ParseNode(name string, delays map[string]int) model.NodeView {
	key := nodeParseKey{locale: i18n.Locale(), name: name}
	nodeParseCacheMu.RLock()
	node, ok := nodeParseCache[key]
	nodeParseCacheMu.RUnlock()
	if !ok {
		node = parseNodeUncached(name)
		nodeParseCacheMu.Lock()
		if len(nodeParseCache) >= nodeParseCacheMax {
			clear(nodeParseCache)
		}
		nodeParseCache[key] = node
		nodeParseCacheMu.Unlock()
	}
	if ms, ok := delays[name]; ok {
		node.Delay = model.Delay{Millis: ms, Measured: true}
	}
	return node
}

func parseNodeUncached(name string) model.NodeView {
	flag, isRegional := LeadingFlag(name)
	rest := strings.TrimSpace(strings.TrimPrefix(name, flag))
	parts := strings.Split(rest, "|")
	title := strings.TrimSpace(parts[0])
	region := ""
	if isRegional {
		title, region = splitRegion(title)
	}
	node := model.NodeView{Name: name, Title: title, PlanNote: isPlanNote(name)}
	switch {
	case isRegional:
		node.Flag, node.Region = flag, region
		if region == "" {
			node.Region = regionName(flag, true)
		}
	default:
		node.Flag = nameFlag(title)
	}
	for _, part := range parts[1:] {
		part = strings.TrimSpace(part)
		switch {
		case part == "":
		case multiplierPattern.MatchString(part):
			node.Multiplier = strings.ToLower(strings.ReplaceAll(part, " ", ""))
		default:
			node.Tags = append(node.Tags, part)
		}
	}
	return node
}

// splitRegion takes the region a title starts with off it, as "Hong Kong
// 01" into "01" and "Hong Kong". A title that is only a region, or names
// none, stays whole and gives no region.
func splitRegion(title string) (string, string) {
	for _, region := range regionWords {
		rest, found := strings.CutPrefix(title, region.word)
		rest = strings.TrimSpace(rest)
		if found && rest != "" {
			return rest, region.word
		}
	}
	return title, ""
}

// nameFlag finds the flag of the region a name without a leading flag places
// itself in: the alpha-2 code or the place it starts with, as "GB-1-02", "HK01"
// and "东京01", or else a code it ends with, as "Azure-MY". A code in the middle
// is as likely another word ("Trojan IN 443"), so it says nothing. It is "" when
// the name says no region, which is not guessed.
func nameFlag(name string) string {
	segments := strings.FieldsFunc(name, nameSeparator)
	if len(segments) == 0 {
		return ""
	}
	name = strings.TrimLeftFunc(name, nameSeparator)
	// A code comes before the words, so that UK reads as GB.
	word, code := leadingCode(name)
	if code == "" {
		word, code = leadingPlace(name)
	}
	rest := strings.TrimLeftFunc(name[len(word):], nameSeparator)
	switch {
	case code == "CN" && (word == "CN2" || rest != "" && !startsWithDigit(rest)):
		// China first is where the line enters, and CN2 a kind of line: what
		// follows says where it leaves, as in "CN-HK-01".
		return nameFlag(rest)
	case word == "TR":
		// TR is short for Trojan too, as in "TR-HK-01".
		if flag := nameFlag(rest); flag != "" {
			return flag
		}
	case code == "":
		code = segments[len(segments)-1]
	}
	return countryFlags[code]
}

// leadingCode returns the alpha-2 code a name starts with and how the name
// writes it: "HK" of "HK-01", "HK01" and "HK香港01". In lower case it must be
// numbered, as "hk-01" is, since "my" and "in" are words. CN2 is the line by
// that name.
func leadingCode(name string) (word, code string) {
	prefix := asciiPrefix(name)
	if prefix == "CN2" {
		return prefix, "CN"
	}
	word = strings.TrimRight(prefix, "0123456789")
	code = strings.ToUpper(word)
	if _, known := countryFlags[code]; !known {
		return "", ""
	}
	if word != code && !startsWithDigit(strings.TrimLeftFunc(name[len(word):], nameSeparator)) {
		return "", ""
	}
	return word, code
}

func startsWithDigit(s string) bool {
	return s != "" && s[0] >= '0' && s[0] <= '9'
}

// nameSeparator says whether r parts the words of a node's name.
func nameSeparator(r rune) bool {
	return !unicode.IsLetter(r) && !unicode.IsDigit(r)
}

// leadingPlace returns the region or city a name starts with and the code of
// the region it stands for. An English word must end where another letter
// begins, so "Japanese" is not "Japan"; a Chinese word may run on into digits
// or text, as "越南3-X" and "日本高速01" do.
func leadingPlace(name string) (word, code string) {
	for _, region := range placeWords {
		rest, found := strings.CutPrefix(name, region.word)
		if !found || (rest != "" && asciiLetter(region.word[len(region.word)-1]) && asciiLetter(rest[0])) {
			continue
		}
		return region.word, region.code
	}
	return "", ""
}

// asciiPrefix is the ASCII letters and digits a name starts with, as "US" of
// "US美国01".
func asciiPrefix(name string) string {
	end := strings.IndexFunc(name, func(r rune) bool { return r > unicode.MaxASCII || nameSeparator(r) })
	if end < 0 {
		return name
	}
	return name[:end]
}

func asciiLetter(b byte) bool {
	return b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z'
}

// LeadingFlag returns the flag emoji a name starts with: two regional
// indicator symbols.
func LeadingFlag(name string) (string, bool) {
	r0, size0 := utf8.DecodeRuneInString(name)
	if size0 == 0 || !isRegionalIndicator(r0) {
		return "", false
	}
	r1, size1 := utf8.DecodeRuneInString(name[size0:])
	if size1 == 0 || !isRegionalIndicator(r1) {
		return "", false
	}
	return name[:size0+size1], true
}

func isRegionalIndicator(r rune) bool {
	return r >= 0x1F1E6 && r <= 0x1F1FF
}

// regionName is the name of the region a flag stands for: the table's Chinese
// names for a reader of Chinese, CLDR's names in the language Hop shows for
// any other. A flag nothing names shows its two letters.
func regionName(flag string, isRegional bool) string {
	if !isRegional {
		return locales.SidebarOther()
	}
	code := flagCode(flag)
	if strings.HasPrefix(i18n.Locale(), "zh") {
		if name, ok := countryNames[flag]; ok {
			return name
		}
		return code
	}
	return CountryName(code)
}

// flagCode spells a flag as the alpha-2 code its two indicators stand for.
func flagCode(flag string) string {
	letters := make([]rune, 0, 2)
	for _, r := range flag {
		letters = append(letters, 'A'+(r-0x1F1E6))
	}
	return string(letters)
}

func isPlanNote(name string) bool {
	if _, isRegional := LeadingFlag(name); isRegional {
		return false
	}
	for _, kw := range hanPlanKeywords {
		if strings.Contains(name, kw) {
			return true
		}
	}
	for _, kw := range asciiPlanKeywords {
		if containsASCIIFold(name, kw) {
			return true
		}
	}
	hasDigit := hasASCIIDigit(name)
	if hasDigit && (planShapes[0].MatchString(name) || planShapes[1].MatchString(name)) {
		return true
	}
	if containsASCIIFold(name, "http") || containsASCIIFold(name, "www.") {
		return planShapes[2].MatchString(name)
	}
	return false
}

func hasASCIIDigit(s string) bool {
	for i := range len(s) {
		if s[i] >= '0' && s[i] <= '9' {
			return true
		}
	}
	return false
}

func containsASCIIFold(s string, lowerNeedle string) bool {
	n := len(lowerNeedle)
	if n == 0 || n > len(s) {
		return false
	}
	first := lowerNeedle[0]
	limit := len(s) - n
	for i := 0; i <= limit; i++ {
		b := s[i]
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		if b != first {
			continue
		}
		matched := true
		for j := 1; j < n; j++ {
			c := s[i+j]
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			}
			if c != lowerNeedle[j] {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
}

// planNotes collects the account details providers list as proxies, once
// each, in order.
func planNotes(groups []model.ProxyGroup) []string {
	var notes []string
	seen := make(map[string]struct{})
	for _, g := range groups {
		for _, name := range g.Options {
			if _, dup := seen[name]; dup {
				continue
			}
			seen[name] = struct{}{}
			if isPlanNote(name) {
				notes = append(notes, strings.TrimFunc(name, unicode.IsSpace))
			}
		}
	}
	return notes
}

// resolveRoute follows start through nested groups to its final outbound.
// A rule can name a node or built-in outbound without any groups at all.
func resolveRoute(start string, byName map[string]model.ProxyGroup, snapshot model.Snapshot) []model.RouteHop {
	var route []model.RouteHop
	current := start
	for len(route) <= len(byName) {
		g, isGroup := byName[current]
		if !isGroup {
			node := describeNode(current, snapshot)
			if current == "DIRECT" {
				node = optionNode(current, byName, snapshot)
			}
			return append(route, model.RouteHop{Name: current, Node: node})
		}
		route = append(route, model.RouteHop{Name: current, Group: true})
		if g.Selected == "" {
			return route
		}
		current = g.Selected
	}
	// A cycle of groups: show the steps found so far.
	return route
}

// QuickRoutes are the choices of group the menu bar panel offers: the
// groups it lists, such as 自动选择 and the regions of Hop's template, or,
// for a profile whose main group lists nodes only, its n fastest nodes.
// DIRECT and REJECT are left out: the outbound mode covers going direct.
func QuickRoutes(group model.GroupView, n int) []model.NodeView {
	var routes []model.NodeView
	for _, option := range group.Others {
		if option.Name != "DIRECT" && option.Name != "REJECT" {
			routes = append(routes, option)
		}
	}
	if len(routes) > 0 {
		return routes
	}
	return FastestNodes(group, n)
}

// FastestNodes returns up to n of group's nodes that answered their last
// delay test, fastest first. Account-detail entries are left out.
func FastestNodes(group model.GroupView, n int) []model.NodeView {
	var measured []model.NodeView
	for _, region := range group.Regions {
		for _, node := range region.Nodes {
			if node.Delay.Measured && node.Delay.Millis > 0 && !node.PlanNote {
				measured = append(measured, node)
			}
		}
	}
	slices.SortStableFunc(measured, func(a, b model.NodeView) int { return a.Delay.Millis - b.Delay.Millis })
	return measured[:min(n, len(measured))]
}
