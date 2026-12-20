//go:build windows || linux

package handler

import (
	"io/fs"
	"strings"
	"testing"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"hop/internal/service"
)

// withRegionNames pins the region names these tests read to Chinese, whichever
// language the machine runs in.
func withRegionNames(t *testing.T) {
	t.Helper()
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
}

// TestFlagTextWritesCodes checks the text alone shows a flag's code, which is
// all Windows can draw.
func TestFlagTextWritesCodes(t *testing.T) {
	for flag, want := range flagNames {
		if got := flagText(flag); got != want {
			t.Errorf("flagText(%q) = %q, want %q", flag, got, want)
		}
	}
}

// TestFlagPictureIsThere checks that every flag Hop shows has its Twemoji
// picture, so that none falls back to its code.
func TestFlagPictureIsThere(t *testing.T) {
	for flag, code := range flagNames {
		path := flagPath(code)
		if path == "" {
			t.Fatalf("flagPath(%q) = %q", code, path)
		}
		if _, err := flagAssets.ReadFile(path); err != nil {
			t.Errorf("no picture of %q at %q: %v", flag, path, err)
		}
	}
}

// TestFlagPictureIsOnlyFlags keeps the subdivision tag flags out: only the
// two letters of a country's code are Hop's.
func TestFlagPictureIsOnlyFlags(t *testing.T) {
	entries, err := fs.ReadDir(flagAssets, "flags")
	if err != nil {
		t.Fatalf("read the flags folder: %v", err)
	}
	count := 0
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".png") {
			continue
		}
		count++
		if strings.Count(strings.TrimSuffix(name, ".png"), "-") != 1 {
			t.Errorf("flag picture %q is not a pair of regional indicators", name)
		}
		if strings.HasPrefix(name, "1f3f4") {
			t.Errorf("flag picture %q is a subdivision tag flag", name)
		}
	}
	if count == 0 {
		t.Fatal("no flag pictures embedded")
	}
}

// TestFlagPathOfNothing checks that only two letters name a picture.
func TestFlagPathOfNothing(t *testing.T) {
	for _, code := range []string{"", "H", "hk", "HKG", "1A"} {
		if path := flagPath(code); path != "" {
			t.Errorf("flagPath(%q) = %q, want none", code, path)
		}
		if flagBitmap(code) != nil {
			t.Errorf("flagBitmap(%q) has a picture", code)
		}
	}
}

// TestFlagBitmapIsCached checks that a flag decodes once and is kept.
func TestFlagBitmapIsCached(t *testing.T) {
	first := flagBitmap("HK")
	if first == nil {
		t.Fatal("no bitmap of HK")
	}
	if second := flagBitmap("HK"); second != first {
		t.Fatal("HK decoded twice")
	}
}

// TestShownNameWritesFlagsAsCodes checks the names a text line shows: a
// leading flag becomes its code, and the rest of the name is untouched.
func TestShownNameWritesFlagsAsCodes(t *testing.T) {
	for _, test := range []struct{ name, want string }{
		{"🇭🇰 香港 01", "HK 香港 01"},
		{"🇹🇼 台湾", "CN 台湾"},
		{"🇯🇵", "JP"},
		{"香港 01", "香港 01"},
		{"DIRECT", "DIRECT"},
		{"", ""},
	} {
		if got := shownName(test.name); got != test.want {
			t.Errorf("shownName(%q) = %q, want %q", test.name, got, test.want)
		}
	}
}

// TestNodeDisplayWritesFlagsAsCodes checks the names the route and its menu
// show: the flag becomes its code wherever Windows cannot draw it.
func TestNodeDisplayWritesFlagsAsCodes(t *testing.T) {
	withRegionNames(t)

	for name, want := range map[string]string{
		"🇭🇰 香港 01": "HK 香港 01",
		"🇹🇼 台湾":    "CN 台湾 台湾",
		"GB-1-02":  "GB GB-1-02",
		"Azure-MY": "MY Azure-MY",
		"香港 01":    "HK 香港 01",
		"DIRECT":   "DIRECT",
	} {
		if got := nodeDisplay(service.ParseNode(name, nil)); got != want {
			t.Errorf("nodeDisplay(%q) = %q, want %q", name, got, want)
		}
	}
}

// TestFlagPictureIsDrawn checks that the flag widget paints the picture, and
// that a flag without a picture falls back to its code.
func TestFlagPictureIsDrawn(t *testing.T) {
	if err := RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		flag    string
		picture bool
	}{
		{"🇭🇰", true},
		{"🇯🇵", true},
		{"🇦🇦", false},
	} {
		red, ink := drawFlag(t, test.flag)
		if test.picture && (red == 0 || ink != 0) {
			t.Errorf("%q drew red=%d ink=%d, want a picture", test.flag, red, ink)
		}
		if !test.picture && (red != 0 || ink == 0) {
			t.Errorf("%q drew red=%d ink=%d, want its code", test.flag, red, ink)
		}
	}
}

// drawFlag paints one flag alone and counts its red and dark pixels.
func drawFlag(t *testing.T, flag string) (red int, ink int) {
	t.Helper()
	d := shotDashboard(shotZH, pageNodes)
	tester := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Width(80).Height(80).Center().Children(func() {
			flagImage(c, d.theme(c), flag, 48)
		})
	}, 80, 80)
	tester.SetScale(1)
	tester.Advance(0)
	picture := tester.Image()
	bounds := picture.Bounds()
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			r, g, b, a := picture.At(x, y).RGBA()
			if a>>8 < 200 {
				continue
			}
			R, G, B := int(r>>8), int(g>>8), int(b>>8)
			if R > 150 && R-G > 70 && R-B > 70 {
				red++
			}
			if R < 200 && G < 200 && B < 200 {
				ink++
			}
		}
	}
	return red, ink
}
