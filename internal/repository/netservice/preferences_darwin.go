//go:build darwin

package netservice

import (
	"bufio"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"

	"hop/internal/model"
)

const (
	// preferencesPlistPath is macOS's SystemConfiguration preferences file,
	// world-readable (0644), holding every network service's proxy and DNS
	// configuration.
	preferencesPlistPath = "/Library/Preferences/SystemConfiguration/preferences.plist"

	// scutilCommand and plutilCommand are absolute paths because hop-helper
	// runs under launchd, whose PATH does not carry /usr/sbin.
	scutilCommand = "/usr/sbin/scutil"
	plutilCommand = "/usr/bin/plutil"
)

// AllServices returns every enabled network service in the current macOS
// network set along with its persisted proxy and DNS settings. Reading
// preferences.plist directly avoids spawning dozens of sequential networksetup
// queries.
func AllServices(ctx context.Context) ([]ServiceState, error) {
	raw, err := os.ReadFile(preferencesPlistPath)
	if err != nil {
		return nil, fmt.Errorf("read network preferences (path=%q): %w", preferencesPlistPath, err)
	}
	if bytes.HasPrefix(raw, []byte("bplist")) {
		raw, err = exec.CommandContext(ctx, plutilCommand, "-convert", "xml1", "-o", "-", preferencesPlistPath).Output()
		if err != nil {
			return nil, fmt.Errorf("convert binary network preferences (path=%q): %w", preferencesPlistPath, err)
		}
	}
	return parsePreferencesPlist(raw)
}

// ActiveServices returns the enabled network services that currently carry a
// live IPv4 or IPv6 state in macOS's SCDynamicStore, with the primary service
// first. When no service is currently active (for example, while completely
// offline), it returns all enabled services so toggles still take effect.
func ActiveServices(ctx context.Context) ([]ServiceState, error) {
	all, err := AllServices(ctx)
	if err != nil {
		return nil, err
	}
	primary, active, err := activeServiceIDs(ctx)
	if err != nil {
		return nil, err
	}
	picked := filterActiveServices(all, primary, active)
	if len(picked) == 0 {
		return all, nil
	}
	return picked, nil
}

// filterActiveServices returns the subset of all whose IDs are in active or
// match primary, keeping primary first and preserving relative order for the
// rest.
func filterActiveServices(all []ServiceState, primary string, active map[string]struct{}) []ServiceState {
	var first []ServiceState
	var rest []ServiceState
	for _, svc := range all {
		if svc.ID == primary {
			first = append(first, svc)
			continue
		}
		if _, ok := active[svc.ID]; ok {
			rest = append(rest, svc)
		}
	}
	return append(first, rest...)
}

// activeServiceIDs queries scutil once for the primary IPv4 service and every
// service currently holding a live IPv4 or IPv6 dynamic store key.
func activeServiceIDs(ctx context.Context) (primary string, active map[string]struct{}, err error) {
	cmd := exec.CommandContext(ctx, scutilCommand)
	cmd.Stdin = strings.NewReader("show State:/Network/Global/IPv4\nlist State:/Network/Service/[^/]+/IPv4\nlist State:/Network/Service/[^/]+/IPv6\n")
	out, err := cmd.Output()
	if err != nil {
		return "", nil, fmt.Errorf("read active network services (scutil): %w", err)
	}
	primary, active = parseScutilActiveServices(string(out))
	return primary, active, nil
}

// parseScutilActiveServices extracts the PrimaryService UUID and all
// State:/Network/Service/<UUID>/IPv{4,6} UUIDs from scutil's output.
func parseScutilActiveServices(out string) (string, map[string]struct{}) {
	var primary string
	active := make(map[string]struct{})
	scanner := bufio.NewScanner(strings.NewReader(out))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if key, val, ok := strings.Cut(line, " : "); ok && strings.TrimSpace(key) == "PrimaryService" {
			if id := strings.TrimSpace(val); id != "" {
				primary = id
				active[id] = struct{}{}
			}
			continue
		}
		const prefix = "State:/Network/Service/"
		idx := strings.Index(line, prefix)
		if idx < 0 {
			continue
		}
		rest := line[idx+len(prefix):]
		id, _, ok := strings.Cut(rest, "/")
		if ok && id != "" {
			active[id] = struct{}{}
		}
	}
	return primary, active
}

// parsePreferencesPlist parses an XML SystemConfiguration preferences.plist
// into the ordered list of enabled services for CurrentSet.
func parsePreferencesPlist(raw []byte) ([]ServiceState, error) {
	rootVal, err := decodeXMLPlist(raw)
	if err != nil {
		return nil, fmt.Errorf("parse network preferences plist: %w", err)
	}
	root, ok := rootVal.(map[string]any)
	if !ok {
		return nil, errors.New("network preferences plist root is not a dict")
	}
	networkServices, _ := root["NetworkServices"].(map[string]any)
	if len(networkServices) == 0 {
		return nil, nil
	}

	order := currentSetServiceOrder(root, networkServices)
	services := make([]ServiceState, 0, len(order))
	for _, id := range order {
		rawSvc, ok := networkServices[id].(map[string]any)
		if !ok || dictInactive(rawSvc) {
			continue
		}
		name, _ := rawSvc["UserDefinedName"].(string)
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		services = append(services, parseServiceState(id, name, rawSvc))
	}
	return services, nil
}

// currentSetServiceOrder returns the service UUIDs present in CurrentSet in
// ServiceOrder order, followed by any remaining services in the set sorted by
// ID. When CurrentSet is absent, it falls back to sorted NetworkServices keys.
func currentSetServiceOrder(root map[string]any, networkServices map[string]any) []string {
	currentSetPath, _ := root["CurrentSet"].(string)
	_, setID, ok := strings.Cut(strings.TrimPrefix(currentSetPath, "/"), "/")
	if !ok {
		setID = strings.TrimPrefix(currentSetPath, "/")
	}
	sets, _ := root["Sets"].(map[string]any)
	curSet, _ := sets[setID].(map[string]any)
	netDict, _ := curSet["Network"].(map[string]any)
	setServices, _ := netDict["Service"].(map[string]any)

	var ordered []string
	seen := make(map[string]struct{})
	if globalDict, _ := netDict["Global"].(map[string]any); globalDict != nil {
		if ipv4Dict, _ := globalDict["IPv4"].(map[string]any); ipv4Dict != nil {
			for _, id := range stringSlice(ipv4Dict["ServiceOrder"]) {
				if len(setServices) > 0 {
					if _, inSet := setServices[id]; !inSet {
						continue
					}
				}
				if _, dup := seen[id]; dup {
					continue
				}
				seen[id] = struct{}{}
				ordered = append(ordered, id)
			}
		}
	}

	source := setServices
	if len(source) == 0 {
		source = networkServices
	}
	extra := make([]string, 0, len(source))
	for id := range source {
		if _, dup := seen[id]; !dup {
			extra = append(extra, id)
		}
	}
	sort.Strings(extra)
	return append(ordered, extra...)
}

func parseServiceState(id string, name string, raw map[string]any) ServiceState {
	state := ServiceState{ID: id, Name: name, DNS: []string{}}
	if proxies, ok := raw["Proxies"].(map[string]any); ok && !dictInactive(proxies) {
		state.HTTP = proxyEndpoint(proxies, "HTTP")
		state.HTTPS = proxyEndpoint(proxies, "HTTPS")
		state.SOCKS = proxyEndpoint(proxies, "SOCKS")
		state.AutoConfig = intVal(proxies["ProxyAutoConfigEnable"]) == 1
		state.Bypass = stringSlice(proxies["ExceptionsList"])
	}
	if dns, ok := raw["DNS"].(map[string]any); ok && !dictInactive(dns) {
		if servers := stringSlice(dns["ServerAddresses"]); len(servers) > 0 {
			state.DNS = servers
		}
	}
	return state
}

func proxyEndpoint(proxies map[string]any, prefix string) model.ProxyEndpoint {
	host, _ := proxies[prefix+"Proxy"].(string)
	return model.ProxyEndpoint{
		Enabled: intVal(proxies[prefix+"Enable"]) == 1,
		Host:    strings.TrimSpace(host),
		Port:    intVal(proxies[prefix+"Port"]),
	}
}

func dictInactive(d map[string]any) bool {
	return intVal(d["__INACTIVE__"]) == 1
}

func intVal(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case bool:
		if n {
			return 1
		}
	}
	return 0
}

func stringSlice(v any) []string {
	items, ok := v.([]any)
	if !ok || len(items) == 0 {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// decodeXMLPlist decodes the root value of an Apple XML property list.
func decodeXMLPlist(raw []byte) (any, error) {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	for {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		start, ok := tok.(xml.StartElement)
		if !ok || start.Name.Local == "plist" {
			continue
		}
		return decodePlistElement(dec, start)
	}
}

func decodePlistElement(dec *xml.Decoder, start xml.StartElement) (any, error) {
	switch start.Name.Local {
	case "dict":
		m := make(map[string]any)
		for {
			tok, err := nextPlistStartOrEnd(dec, "dict")
			if err != nil {
				return nil, err
			}
			if tok == nil {
				return m, nil
			}
			if tok.Name.Local != "key" {
				return nil, fmt.Errorf("expected <key> inside <dict>, got <%s>", tok.Name.Local)
			}
			key, err := readPlistText(dec)
			if err != nil {
				return nil, err
			}
			valStart, err := nextPlistStartOrEnd(dec, "dict")
			if err != nil {
				return nil, err
			}
			if valStart == nil {
				return nil, fmt.Errorf("missing value for plist key %q", key)
			}
			val, err := decodePlistElement(dec, *valStart)
			if err != nil {
				return nil, err
			}
			m[key] = val
		}
	case "array":
		var items []any
		for {
			tok, err := nextPlistStartOrEnd(dec, "array")
			if err != nil {
				return nil, err
			}
			if tok == nil {
				return items, nil
			}
			val, err := decodePlistElement(dec, *tok)
			if err != nil {
				return nil, err
			}
			items = append(items, val)
		}
	case "string":
		return readPlistText(dec)
	case "integer":
		text, err := readPlistText(dec)
		if err != nil {
			return nil, err
		}
		n, err := strconv.Atoi(strings.TrimSpace(text))
		if err != nil {
			return 0, fmt.Errorf("parse plist integer %q: %w", text, err)
		}
		return n, nil
	case "true":
		if err := dec.Skip(); err != nil {
			return nil, err
		}
		return true, nil
	case "false":
		if err := dec.Skip(); err != nil {
			return nil, err
		}
		return false, nil
	default:
		if err := dec.Skip(); err != nil {
			return nil, err
		}
		return nil, nil
	}
}

func nextPlistStartOrEnd(dec *xml.Decoder, endTag string) (*xml.StartElement, error) {
	for {
		tok, err := dec.Token()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil, fmt.Errorf("unexpected EOF inside <%s>", endTag)
			}
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			return &t, nil
		case xml.EndElement:
			if t.Name.Local == endTag {
				return nil, nil
			}
		}
	}
}

func readPlistText(dec *xml.Decoder) (string, error) {
	var b strings.Builder
	for {
		tok, err := dec.Token()
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.CharData:
			b.Write(t)
		case xml.EndElement:
			return b.String(), nil
		}
	}
}
