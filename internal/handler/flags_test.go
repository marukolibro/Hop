package handler

import (
	"testing"

	"hop/internal/service"
)

// flagNames are the flags Hop shows and the codes they stand for.
var flagNames = map[string]string{
	"🇭🇰": "HK",
	"🇯🇵": "JP",
	"🇸🇬": "SG",
	"🇺🇸": "US",
	"🇬🇧": "GB",
	"🇫🇷": "FR",
	"🇩🇪": "DE",
	"🇲🇾": "MY",
	"🇻🇳": "VN",
}

// TestFlagCodeNamesTheCountry checks the code of every flag Hop shows.
func TestFlagCodeNamesTheCountry(t *testing.T) {
	for flag, want := range flagNames {
		if got := flagCode(flag); got != want {
			t.Errorf("flagCode(%q) = %q, want %q", flag, got, want)
		}
	}
}

// TestFlagCodeShowsTaiwanAsChina keeps the replacement macOS needs: the flag
// of Taiwan shows as the flag of China.
func TestFlagCodeShowsTaiwanAsChina(t *testing.T) {
	if got := flagCode("🇹🇼"); got != "CN" {
		t.Fatalf("flagCode(%q) = %q, want CN", "🇹🇼", got)
	}
}

// TestFlagCodeOfRegionalNodeNames checks the nodes that name their region
// without a flag: they still get the code of a picture to show.
func TestFlagCodeOfRegionalNodeNames(t *testing.T) {
	for name, want := range map[string]string{"GB-1-02": "GB", "Azure-MY": "MY", "越南3-X": "VN"} {
		node := service.ParseNode(name, nil)
		if got := flagCode(node.Flag); got != want {
			t.Errorf("flagCode(%q) = %q, want %q", node.Flag, got, want)
		}
	}
}

// TestFlagCodeOfNothing checks a flag that names no country: no code, and no
// panic on the way.
func TestFlagCodeOfNothing(t *testing.T) {
	for _, flag := range []string{"", "HK", "abc", "🇭🇰🇯🇵"} {
		if code := flagCode(flag); code != "" {
			t.Errorf("flagCode(%q) = %q, want none", flag, code)
		}
	}
}
