package lan

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"hop/internal/model"
)

const (
	fwProfileDomain  = 1
	fwProfilePrivate = 2
	fwProfilePublic  = 4

	fwDirectionInbound = 1

	fwActionBlock = 0
	fwActionAllow = 1

	fwProtocolTCP = 6
	fwProtocolAny = 256
)

var windowsHotspotSubnet = netip.MustParsePrefix("192.168.137.0/24")

// stringList accepts null, a single JSON string, or a JSON string array.
// PowerShell 5.1 can serialize single-element COM Variant arrays as a string.
type stringList []string

func (s *stringList) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*s = nil
		return nil
	}
	if trimmed[0] == '"' {
		var single string
		if err := json.Unmarshal(trimmed, &single); err != nil {
			return err
		}
		if single == "" {
			*s = nil
			return nil
		}
		*s = []string{single}
		return nil
	}
	var list []string
	if err := json.Unmarshal(trimmed, &list); err != nil {
		return err
	}
	*s = list
	return nil
}

type firewallSnapshot struct {
	CurrentProfileTypes int                 `json:"currentProfileTypes"`
	Profiles            []firewallProfile   `json:"profiles"`
	Connections         []connectionProfile `json:"connections"`
	Rules               []firewallRule      `json:"rules"`
}

type firewallProfile struct {
	ID                   int    `json:"id"`
	Name                 string `json:"name"`
	Enabled              bool   `json:"enabled"`
	BlockAllInbound      bool   `json:"blockAllInbound"`
	DefaultInboundAction int    `json:"defaultInboundAction"`
}

type connectionProfile struct {
	InterfaceIndex int    `json:"interfaceIndex"`
	InterfaceAlias string `json:"interfaceAlias"`
	Category       string `json:"category"`
}

type firewallRule struct {
	Name            string     `json:"name"`
	Enabled         bool       `json:"enabled"`
	Direction       int        `json:"direction"`
	Action          int        `json:"action"`
	Profiles        int        `json:"profiles"`
	ApplicationName string     `json:"applicationName"`
	Protocol        int        `json:"protocol"`
	LocalPorts      string     `json:"localPorts"`
	LocalAddresses  string     `json:"localAddresses"`
	RemoteAddresses string     `json:"remoteAddresses"`
	Interfaces      stringList `json:"interfaces"`
	InterfaceTypes  string     `json:"interfaceTypes"`
}

type ipv4Range struct {
	start uint32
	end   uint32
}

func parseFirewallSnapshot(raw []byte) (firewallSnapshot, error) {
	trimmed := bytes.TrimPrefix(bytes.TrimSpace(raw), []byte{0xEF, 0xBB, 0xBF})
	if len(trimmed) == 0 {
		return firewallSnapshot{}, fmt.Errorf("empty Windows Firewall snapshot")
	}
	var snap firewallSnapshot
	if err := json.Unmarshal(trimmed, &snap); err != nil {
		return firewallSnapshot{}, fmt.Errorf("decode Windows Firewall snapshot: %w", err)
	}
	return snap, nil
}

func evaluateFirewallConflicts(snap firewallSnapshot, endpoints []model.LANEndpoint, port int, program string) []model.LANFirewallConflict {
	if port <= 0 || len(endpoints) == 0 {
		return nil
	}
	profileByID := make(map[int]firewallProfile, len(snap.Profiles))
	for _, p := range snap.Profiles {
		profileByID[p.ID] = p
	}
	var conflicts []model.LANFirewallConflict
	for _, ep := range endpoints {
		addr := ep.Addr.Unmap()
		if !addr.IsValid() || !addr.Is4() {
			continue
		}
		profileBit, profileName, ok := resolveEndpointProfile(snap, ep, addr)
		if !ok {
			continue
		}
		profile, exists := profileByID[profileBit]
		if !exists || !profile.Enabled {
			continue
		}
		subnet := ep.Subnet.Masked()
		if !subnet.IsValid() || !subnet.Addr().Is4() {
			subnet = netip.PrefixFrom(addr, 32)
		}
		conflict := model.LANFirewallConflict{
			Address:   net.JoinHostPort(addr.String(), strconv.Itoa(port)),
			Interface: ep.InterfaceName,
			Subnet:    subnet.String(),
			Profile:   profileName,
			Port:      port,
			Program:   program,
		}
		if profile.BlockAllInbound {
			conflict.Reason = model.LANFirewallBlockAllInbound
			conflicts = append(conflicts, conflict)
			continue
		}

		var (
			blockRules      []string
			hasProgramBlock bool
			hasAllowRule    bool
		)
		for _, rule := range snap.Rules {
			if !rule.Enabled || rule.Direction != fwDirectionInbound {
				continue
			}
			if rule.Profiles&profileBit == 0 {
				continue
			}
			if rule.Protocol != fwProtocolAny && rule.Protocol != fwProtocolTCP {
				continue
			}
			if !ruleMatchesProgram(rule.ApplicationName, program) {
				continue
			}
			if !ruleMatchesPort(rule.LocalPorts, port) {
				continue
			}
			if !ruleMatchesInterface(rule.Interfaces, ep.InterfaceName) {
				continue
			}
			if !ruleMatchesInterfaceTypes(rule.InterfaceTypes) {
				continue
			}
			if !ruleMatchesLocalAddress(rule.LocalAddresses, addr) {
				continue
			}
			isBlock := rule.Action == fwActionBlock
			if !ruleMatchesRemoteSubnet(rule.RemoteAddresses, subnet, isBlock) {
				continue
			}
			if isBlock {
				name := strings.TrimSpace(rule.Name)
				if name != "" {
					blockRules = append(blockRules, name)
				}
				if ruleTargetsProgram(rule.ApplicationName, program) {
					hasProgramBlock = true
				}
			} else if rule.Action == fwActionAllow {
				hasAllowRule = true
			}
		}

		if len(blockRules) > 0 || hasProgramBlock {
			slices.Sort(blockRules)
			conflict.BlockingRules = slices.Compact(blockRules)
			conflict.Reason = model.LANFirewallBlockedByRule
			conflict.AllowCommand = buildScopedAllowCommand(conflict, hasProgramBlock)
			conflicts = append(conflicts, conflict)
			continue
		}
		if hasAllowRule {
			continue
		}
		if profile.DefaultInboundAction == fwActionBlock {
			conflict.Reason = model.LANFirewallDefaultBlock
			conflict.AllowCommand = buildScopedAllowCommand(conflict, false)
			conflicts = append(conflicts, conflict)
		}
	}
	return conflicts
}

func resolveEndpointProfile(snap firewallSnapshot, ep model.LANEndpoint, addr netip.Addr) (int, string, bool) {
	for _, conn := range snap.Connections {
		if ep.InterfaceIndex > 0 && conn.InterfaceIndex == ep.InterfaceIndex {
			if bit, name, ok := mapConnectionCategory(conn.Category); ok {
				return bit, name, true
			}
		}
	}
	for _, conn := range snap.Connections {
		if ep.InterfaceName != "" && strings.EqualFold(strings.TrimSpace(conn.InterfaceAlias), strings.TrimSpace(ep.InterfaceName)) {
			if bit, name, ok := mapConnectionCategory(conn.Category); ok {
				return bit, name, true
			}
		}
	}
	if snap.CurrentProfileTypes == 0 {
		return 0, "", false
	}
	if windowsHotspotSubnet.Contains(addr) && snap.CurrentProfileTypes&fwProfilePublic != 0 {
		return fwProfilePublic, "Public", true
	}
	var matching []int
	for _, bit := range []int{fwProfileDomain, fwProfilePrivate, fwProfilePublic} {
		if snap.CurrentProfileTypes&bit != 0 {
			matching = append(matching, bit)
		}
	}
	if len(matching) == 1 {
		return profileBitToName(matching[0])
	}
	if snap.CurrentProfileTypes&fwProfilePublic != 0 {
		return fwProfilePublic, "Public", true
	}
	return 0, "", false
}

func mapConnectionCategory(category string) (int, string, bool) {
	switch strings.ToLower(strings.TrimSpace(category)) {
	case "domainauthenticated", "domain":
		return fwProfileDomain, "Domain", true
	case "private":
		return fwProfilePrivate, "Private", true
	case "public":
		return fwProfilePublic, "Public", true
	default:
		return 0, "", false
	}
}

func profileBitToName(bit int) (int, string, bool) {
	switch bit {
	case fwProfileDomain:
		return fwProfileDomain, "Domain", true
	case fwProfilePrivate:
		return fwProfilePrivate, "Private", true
	case fwProfilePublic:
		return fwProfilePublic, "Public", true
	default:
		return 0, "", false
	}
}

func normalizeWindowsPath(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.Trim(s, `"`)
	s = strings.ReplaceAll(s, "/", `\`)
	s = strings.TrimPrefix(s, `\\?\`)
	return strings.ToLower(s)
}

func isWildcardToken(raw string) bool {
	s := strings.ToLower(strings.TrimSpace(raw))
	return s == "" || s == "*" || s == "any"
}

func ruleMatchesProgram(ruleProgram string, targetProgram string) bool {
	if isWildcardToken(ruleProgram) {
		return true
	}
	if strings.TrimSpace(targetProgram) == "" {
		return false
	}
	return normalizeWindowsPath(ruleProgram) == normalizeWindowsPath(targetProgram)
}

func ruleTargetsProgram(ruleProgram string, targetProgram string) bool {
	if isWildcardToken(ruleProgram) || strings.TrimSpace(targetProgram) == "" {
		return false
	}
	return normalizeWindowsPath(ruleProgram) == normalizeWindowsPath(targetProgram)
}

func ruleMatchesPort(localPorts string, port int) bool {
	if isWildcardToken(localPorts) {
		return true
	}
	for _, token := range strings.Split(localPorts, ",") {
		part := strings.TrimSpace(token)
		if part == "" {
			continue
		}
		if isWildcardToken(part) {
			return true
		}
		if startStr, endStr, isRange := strings.Cut(part, "-"); isRange {
			start, errStart := strconv.Atoi(strings.TrimSpace(startStr))
			end, errEnd := strconv.Atoi(strings.TrimSpace(endStr))
			if errStart == nil && errEnd == nil && start <= port && port <= end {
				return true
			}
			continue
		}
		p, err := strconv.Atoi(part)
		if err == nil && p == port {
			return true
		}
	}
	return false
}

func ruleMatchesInterface(interfaces []string, target string) bool {
	if len(interfaces) == 0 {
		return true
	}
	trimmedTarget := strings.TrimSpace(target)
	for _, iface := range interfaces {
		trimmed := strings.TrimSpace(iface)
		if trimmed == "" {
			continue
		}
		if strings.EqualFold(trimmed, trimmedTarget) {
			return true
		}
	}
	return false
}

func ruleMatchesInterfaceTypes(interfaceTypes string) bool {
	if strings.TrimSpace(interfaceTypes) == "" {
		return true
	}
	for _, token := range strings.Split(interfaceTypes, ",") {
		switch strings.ToLower(strings.TrimSpace(token)) {
		case "all", "wireless", "lan":
			return true
		}
	}
	return false
}

func ruleMatchesLocalAddress(localAddresses string, addr netip.Addr) bool {
	if isWildcardToken(localAddresses) {
		return true
	}
	target := addrToUint32(addr)
	for _, token := range strings.Split(localAddresses, ",") {
		part := strings.TrimSpace(token)
		if part == "" {
			continue
		}
		if isWildcardToken(part) || strings.EqualFold(part, "localsubnet") {
			return true
		}
		if r, ok := parseIPv4Range(part); ok && r.start <= target && target <= r.end {
			return true
		}
	}
	return false
}

func ruleMatchesRemoteSubnet(remoteAddresses string, subnet netip.Prefix, isBlock bool) bool {
	if isWildcardToken(remoteAddresses) {
		return true
	}
	target := subnetHostRange(subnet)
	var ranges []ipv4Range
	for _, token := range strings.Split(remoteAddresses, ",") {
		part := strings.TrimSpace(token)
		if part == "" {
			continue
		}
		if isWildcardToken(part) || strings.EqualFold(part, "localsubnet") {
			return true
		}
		if r, ok := parseIPv4Range(part); ok {
			if isBlock && r.start <= target.end && target.start <= r.end {
				return true
			}
			ranges = append(ranges, r)
		}
	}
	if isBlock || len(ranges) == 0 {
		return false
	}
	return rangesCover(ranges, target)
}

func subnetHostRange(prefix netip.Prefix) ipv4Range {
	masked := prefix.Masked()
	start := addrToUint32(masked.Addr())
	hostBits := 32 - masked.Bits()
	var end uint32
	if hostBits >= 32 {
		end = ^uint32(0)
	} else {
		end = start + (uint32(1)<<hostBits - 1)
	}
	if masked.Bits() < 31 && end > start+1 {
		return ipv4Range{start: start + 1, end: end - 1}
	}
	return ipv4Range{start: start, end: end}
}

func parseIPv4Range(token string) (ipv4Range, bool) {
	if startStr, endStr, isRange := strings.Cut(token, "-"); isRange {
		startAddr, errStart := netip.ParseAddr(strings.TrimSpace(startStr))
		endAddr, errEnd := netip.ParseAddr(strings.TrimSpace(endStr))
		if errStart != nil || errEnd != nil || !startAddr.Is4() || !endAddr.Is4() {
			return ipv4Range{}, false
		}
		start, end := addrToUint32(startAddr), addrToUint32(endAddr)
		if start > end {
			return ipv4Range{}, false
		}
		return ipv4Range{start: start, end: end}, true
	}
	if ipStr, maskStr, isSlash := strings.Cut(token, "/"); isSlash {
		ipStr = strings.TrimSpace(ipStr)
		maskStr = strings.TrimSpace(maskStr)
		if bits, err := strconv.Atoi(maskStr); err == nil {
			prefix, err := netip.ParsePrefix(ipStr + "/" + strconv.Itoa(bits))
			if err != nil || !prefix.Addr().Is4() {
				return ipv4Range{}, false
			}
			masked := prefix.Masked()
			start := addrToUint32(masked.Addr())
			hostBits := 32 - masked.Bits()
			end := start
			if hostBits >= 32 {
				end = ^uint32(0)
			} else {
				end = start + (uint32(1)<<hostBits - 1)
			}
			return ipv4Range{start: start, end: end}, true
		}
		baseAddr, errBase := netip.ParseAddr(ipStr)
		maskAddr, errMask := netip.ParseAddr(maskStr)
		if errBase != nil || errMask != nil || !baseAddr.Is4() || !maskAddr.Is4() {
			return ipv4Range{}, false
		}
		maskBytes := maskAddr.As4()
		ones, bits := net.IPMask(maskBytes[:]).Size()
		if bits != 32 {
			return ipv4Range{}, false
		}
		prefix := netip.PrefixFrom(baseAddr, ones).Masked()
		start := addrToUint32(prefix.Addr())
		hostBits := 32 - prefix.Bits()
		end := start + (uint32(1)<<hostBits - 1)
		return ipv4Range{start: start, end: end}, true
	}
	addr, err := netip.ParseAddr(strings.TrimSpace(token))
	if err != nil || !addr.Is4() {
		return ipv4Range{}, false
	}
	v := addrToUint32(addr)
	return ipv4Range{start: v, end: v}, true
}

func rangesCover(ranges []ipv4Range, target ipv4Range) bool {
	slices.SortFunc(ranges, func(a, b ipv4Range) int {
		if a.start != b.start {
			if a.start < b.start {
				return -1
			}
			return 1
		}
		if a.end < b.end {
			return -1
		}
		if a.end > b.end {
			return 1
		}
		return 0
	})
	cursor := target.start
	for _, r := range ranges {
		if r.end < cursor {
			continue
		}
		if r.start > cursor {
			return false
		}
		if r.end >= target.end {
			return true
		}
		cursor = r.end + 1
	}
	return false
}

func addrToUint32(addr netip.Addr) uint32 {
	b := addr.Unmap().As4()
	return binary.BigEndian.Uint32(b[:])
}

func psSingleQuote(s string) string {
	cleaned := strings.ReplaceAll(strings.ReplaceAll(s, "\r", ""), "\n", "")
	return "'" + strings.ReplaceAll(cleaned, "'", "''") + "'"
}

func sanitizeRuleToken(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r == '.', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	return b.String()
}

func buildScopedAllowCommand(c model.LANFirewallConflict, disableProgramBlock bool) string {
	subnetToken := sanitizeRuleToken(c.Subnet)
	if subnetToken == "" {
		subnetToken = "local"
	}
	ruleName := fmt.Sprintf("Hop-LAN-%s-TCP-%d", subnetToken, c.Port)
	displayName := fmt.Sprintf("Hop LAN (%s TCP %d)", c.Subnet, c.Port)
	if c.Subnet == "" {
		displayName = fmt.Sprintf("Hop LAN (TCP %d)", c.Port)
	}

	var parts []string
	if disableProgramBlock && strings.TrimSpace(c.Program) != "" {
		parts = append(parts, fmt.Sprintf(
			"Get-NetFirewallApplicationFilter | Where-Object { $_.Program -and [Environment]::ExpandEnvironmentVariables($_.Program) -ieq %s } | Get-NetFirewallRule | Where-Object { $_.Direction -eq 'Inbound' -and $_.Action -eq 'Block' -and $_.Enabled -eq 'True' -and $_.Profile -match %s -and (($_ | Get-NetFirewallPortFilter).Protocol -in 'TCP','Any') } | Disable-NetFirewallRule",
			psSingleQuote(c.Program),
			psSingleQuote(c.Profile+"|Any"),
		))
	}

	var cmd strings.Builder
	fmt.Fprintf(&cmd, "Remove-NetFirewallRule -Name %s -ErrorAction SilentlyContinue; New-NetFirewallRule -Name %s -DisplayName %s -Direction Inbound -Action Allow -Profile %s",
		psSingleQuote(ruleName),
		psSingleQuote(ruleName),
		psSingleQuote(displayName),
		c.Profile,
	)
	if strings.TrimSpace(c.Interface) != "" {
		fmt.Fprintf(&cmd, " -InterfaceAlias %s", psSingleQuote(c.Interface))
	}
	if localIP, _, err := net.SplitHostPort(c.Address); err == nil && localIP != "" {
		fmt.Fprintf(&cmd, " -LocalAddress %s", psSingleQuote(localIP))
	}
	if strings.TrimSpace(c.Subnet) != "" {
		fmt.Fprintf(&cmd, " -RemoteAddress %s", psSingleQuote(c.Subnet))
	}
	if strings.TrimSpace(c.Program) != "" {
		fmt.Fprintf(&cmd, " -Program %s", psSingleQuote(c.Program))
	}
	fmt.Fprintf(&cmd, " -Protocol TCP -LocalPort %d", c.Port)
	parts = append(parts, cmd.String())
	return strings.Join(parts, "; ")
}
