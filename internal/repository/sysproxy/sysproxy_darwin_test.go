//go:build darwin

package sysproxy

import (
	"bufio"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"hop/internal/model"
)

func parseScutilForTest(out string) model.SystemProxyState {
	values := map[string]string{}
	scanner := bufio.NewScanner(strings.NewReader(out))
	for scanner.Scan() {
		key, value, ok := strings.Cut(scanner.Text(), " : ")
		if ok {
			values[strings.TrimSpace(key)] = strings.TrimSpace(value)
		}
	}
	endpoint := func(prefix string) model.ProxyEndpoint {
		port, _ := strconv.Atoi(values[prefix+"Port"])
		return model.ProxyEndpoint{Enabled: values[prefix+"Enable"] == "1", Host: values[prefix+"Proxy"], Port: port}
	}
	return model.SystemProxyState{
		HTTP:       endpoint("HTTP"),
		HTTPS:      endpoint("HTTPS"),
		SOCKS:      endpoint("SOCKS"),
		AutoConfig: values["ProxyAutoConfigEnable"] == "1",
	}
}

func TestCurrentDarwinMatchesScutil(t *testing.T) {
	ctrl := &Controller{}
	got, err := ctrl.Current(t.Context())
	if err != nil {
		t.Fatalf("Current: %v", err)
	}
	out, err := exec.CommandContext(t.Context(), "/usr/sbin/scutil", "--proxy").Output()
	if err != nil {
		t.Fatalf("scutil --proxy: %v", err)
	}
	want := parseScutilForTest(string(out))
	if got != want {
		t.Fatalf("Current() = %+v, scutil = %+v", got, want)
	}
}

func BenchmarkCurrentDarwin(b *testing.B) {
	ctrl := &Controller{}
	ctx := b.Context()
	for b.Loop() {
		if _, err := ctrl.Current(ctx); err != nil {
			b.Fatalf("Current: %v", err)
		}
	}
}
