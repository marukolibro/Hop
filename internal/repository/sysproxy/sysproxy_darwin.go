//go:build darwin

package sysproxy

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"sync"

	"github.com/ebitengine/purego"

	"hop/internal/model"
	"hop/internal/repository/netservice"
)

const (
	cfStringEncodingUTF8 = 0x08000100
	cfNumberSInt32Type   = 3
)

type darwinProxyAPI struct {
	release       func(cf uintptr)
	typeID        func(cf uintptr) uint
	stringTypeID  func() uint
	numberTypeID  func() uint
	dictGet       func(dict, key uintptr) uintptr
	stringCreate  func(alloc uintptr, s string, encoding uint32) uintptr
	stringLength  func(s uintptr) int
	stringMaxSize func(length int, encoding uint32) int
	stringGet     func(s uintptr, buf *byte, size int, encoding uint32) bool
	numberGet     func(n uintptr, typ int, value *int32) bool
	copyProxies   func(store uintptr) uintptr

	strType uint
	numType uint

	keyHTTPEnable  uintptr
	keyHTTPProxy   uintptr
	keyHTTPPort    uintptr
	keyHTTPSEnable uintptr
	keyHTTPSProxy  uintptr
	keyHTTPSPort   uintptr
	keySOCKSEnable uintptr
	keySOCKSProxy  uintptr
	keySOCKSPort   uintptr
	keyPAC         uintptr
}

var getDarwinProxyAPI = sync.OnceValues(loadDarwinProxyAPI)

func loadDarwinProxyAPI() (*darwinProxyAPI, error) {
	cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if err != nil {
		return nil, fmt.Errorf("open CoreFoundation: %w", err)
	}
	sc, err := purego.Dlopen("/System/Library/Frameworks/SystemConfiguration.framework/SystemConfiguration", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if err != nil {
		return nil, fmt.Errorf("open SystemConfiguration: %w", err)
	}
	a := &darwinProxyAPI{}
	for _, f := range []struct {
		lib  uintptr
		fn   any
		name string
	}{
		{cf, &a.release, "CFRelease"},
		{cf, &a.typeID, "CFGetTypeID"},
		{cf, &a.stringTypeID, "CFStringGetTypeID"},
		{cf, &a.numberTypeID, "CFNumberGetTypeID"},
		{cf, &a.dictGet, "CFDictionaryGetValue"},
		{cf, &a.stringCreate, "CFStringCreateWithCString"},
		{cf, &a.stringLength, "CFStringGetLength"},
		{cf, &a.stringMaxSize, "CFStringGetMaximumSizeForEncoding"},
		{cf, &a.stringGet, "CFStringGetCString"},
		{cf, &a.numberGet, "CFNumberGetValue"},
		{sc, &a.copyProxies, "SCDynamicStoreCopyProxies"},
	} {
		sym, symErr := purego.Dlsym(f.lib, f.name)
		if symErr != nil || sym == 0 {
			return nil, fmt.Errorf("resolve %s: %w", f.name, symErr)
		}
		purego.RegisterFunc(f.fn, sym)
	}
	a.strType = a.stringTypeID()
	a.numType = a.numberTypeID()
	keys := []struct {
		dst  *uintptr
		name string
	}{
		{&a.keyHTTPEnable, "HTTPEnable"},
		{&a.keyHTTPProxy, "HTTPProxy"},
		{&a.keyHTTPPort, "HTTPPort"},
		{&a.keyHTTPSEnable, "HTTPSEnable"},
		{&a.keyHTTPSProxy, "HTTPSProxy"},
		{&a.keyHTTPSPort, "HTTPSPort"},
		{&a.keySOCKSEnable, "SOCKSEnable"},
		{&a.keySOCKSProxy, "SOCKSProxy"},
		{&a.keySOCKSPort, "SOCKSPort"},
		{&a.keyPAC, "ProxyAutoConfigEnable"},
	}
	for _, k := range keys {
		ref := a.stringCreate(0, k.name, cfStringEncodingUTF8)
		if ref == 0 {
			for _, created := range keys {
				if *created.dst != 0 {
					a.release(*created.dst)
				}
			}
			return nil, fmt.Errorf("create CFString key %q", k.name)
		}
		*k.dst = ref
	}
	return a, nil
}

func (a *darwinProxyAPI) readInt(dict, key uintptr) int {
	val := a.dictGet(dict, key)
	if val == 0 || a.typeID(val) != a.numType {
		return 0
	}
	var out int32
	if !a.numberGet(val, cfNumberSInt32Type, &out) {
		return 0
	}
	return int(out)
}

func (a *darwinProxyAPI) readString(dict, key uintptr) string {
	val := a.dictGet(dict, key)
	if val == 0 || a.typeID(val) != a.strType {
		return ""
	}
	n := a.stringMaxSize(a.stringLength(val), cfStringEncodingUTF8) + 1
	if n <= 1 {
		return ""
	}
	buf := make([]byte, n)
	if !a.stringGet(val, &buf[0], n, cfStringEncodingUTF8) {
		return ""
	}
	for i, b := range buf {
		if b == 0 {
			return string(buf[:i])
		}
	}
	return string(buf)
}

// Current reads the proxy macOS applies now directly from
// SystemConfiguration.framework via SCDynamicStoreCopyProxies, avoiding
// spawning scutil.
func (c *Controller) Current(ctx context.Context) (model.SystemProxyState, error) {
	if err := ctx.Err(); err != nil {
		return model.SystemProxyState{}, fmt.Errorf("read the system proxy: %w", err)
	}
	api, err := getDarwinProxyAPI()
	if err != nil {
		return model.SystemProxyState{}, fmt.Errorf("load macOS SystemConfiguration proxy API: %w", err)
	}
	dict := api.copyProxies(0)
	if dict == 0 {
		return model.SystemProxyState{}, nil
	}
	defer api.release(dict)
	return model.SystemProxyState{
		HTTP: model.ProxyEndpoint{
			Enabled: api.readInt(dict, api.keyHTTPEnable) == 1,
			Host:    api.readString(dict, api.keyHTTPProxy),
			Port:    api.readInt(dict, api.keyHTTPPort),
		},
		HTTPS: model.ProxyEndpoint{
			Enabled: api.readInt(dict, api.keyHTTPSEnable) == 1,
			Host:    api.readString(dict, api.keyHTTPSProxy),
			Port:    api.readInt(dict, api.keyHTTPSPort),
		},
		SOCKS: model.ProxyEndpoint{
			Enabled: api.readInt(dict, api.keySOCKSEnable) == 1,
			Host:    api.readString(dict, api.keySOCKSProxy),
			Port:    api.readInt(dict, api.keySOCKSPort),
		},
		AutoConfig: api.readInt(dict, api.keyPAC) == 1,
	}, nil
}

// Set points the web, secure web and SOCKS proxies of every active network
// service at host:port, and configures bypass domains so local and LAN traffic
// skips the proxy. Any protocol or bypass list already matching in
// preferences.plist is skipped to avoid redundant networksetup commits.
func (c *Controller) Set(ctx context.Context, host string, port int, bypass []string) error {
	services, err := netservice.ActiveServices(ctx)
	if err != nil {
		return err
	}
	p := strconv.Itoa(port)
	want := model.ProxyEndpoint{Enabled: true, Host: host, Port: port}
	for _, svc := range services {
		var commands [][]string
		if svc.HTTP != want {
			commands = append(commands, []string{"-setwebproxy", svc.Name, host, p})
		}
		if svc.HTTPS != want {
			commands = append(commands, []string{"-setsecurewebproxy", svc.Name, host, p})
		}
		if svc.SOCKS != want {
			commands = append(commands, []string{"-setsocksfirewallproxy", svc.Name, host, p})
		}
		if len(bypass) > 0 && !slices.Equal(svc.Bypass, bypass) {
			bypassArgs := append([]string{"-setproxybypassdomains", svc.Name}, bypass...)
			commands = append(commands, bypassArgs)
		}
		for _, args := range commands {
			if err := netservice.Run(ctx, args); err != nil {
				return err
			}
		}
	}
	return nil
}

// Clear turns off the web, secure web and SOCKS proxies of every enabled
// network service that currently has any of them enabled. Reading
// preferences.plist first avoids calling networksetup on services whose
// proxies are already off.
func (c *Controller) Clear(ctx context.Context) error {
	services, err := netservice.AllServices(ctx)
	if err != nil {
		return err
	}
	for _, svc := range services {
		var commands [][]string
		if svc.HTTP.Enabled {
			commands = append(commands, []string{"-setwebproxystate", svc.Name, "off"})
		}
		if svc.HTTPS.Enabled {
			commands = append(commands, []string{"-setsecurewebproxystate", svc.Name, "off"})
		}
		if svc.SOCKS.Enabled {
			commands = append(commands, []string{"-setsocksfirewallproxystate", svc.Name, "off"})
		}
		for _, args := range commands {
			if err := netservice.Run(ctx, args); err != nil {
				return err
			}
		}
	}
	return nil
}
