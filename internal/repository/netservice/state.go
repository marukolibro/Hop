package netservice

import "hop/internal/model"

// ServiceState is the persisted configuration of one enabled macOS network
// service as read from SystemConfiguration/preferences.plist.
type ServiceState struct {
	ID         string
	Name       string
	HTTP       model.ProxyEndpoint
	HTTPS      model.ProxyEndpoint
	SOCKS      model.ProxyEndpoint
	AutoConfig bool
	Bypass     []string
	DNS        []string
}
