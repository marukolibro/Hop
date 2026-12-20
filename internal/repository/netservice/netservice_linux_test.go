//go:build linux

package netservice

import "testing"

func TestParseResolvectlLinks(t *testing.T) {
	got := parseResolvectlLinks(`Global:
Link 2 (eth0): 192.168.1.1
Link 3 (lo): 127.0.0.53
`)
	if len(got) != 1 || got[0].Name != "eth0" || len(got[0].DNS) != 1 || got[0].DNS[0] != "192.168.1.1" {
		t.Fatalf("parseResolvectlLinks = %+v", got)
	}
}
