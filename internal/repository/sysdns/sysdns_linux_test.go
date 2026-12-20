//go:build linux

package sysdns

import (
	"slices"
	"testing"
)

func TestParseResolvectlDNS(t *testing.T) {
	got := parseResolvectlDNS("Link 2 (eth0): 192.168.1.1 1.1.1.1\n")
	want := []string{"192.168.1.1", "1.1.1.1"}
	if !slices.Equal(got, want) {
		t.Fatalf("parseResolvectlDNS = %v, want %v", got, want)
	}
}
