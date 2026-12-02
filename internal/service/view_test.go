package service

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/i18n"

	"hop/internal/model"
)

// withChineseLocale names regions the way a reader of Chinese sees them,
// whatever language the machine runs in.
func withChineseLocale(t *testing.T) {
	t.Helper()
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
}

func TestParseNodeRegionWithoutFlag(t *testing.T) {
	withChineseLocale(t)

	cases := []struct {
		name   string
		flag   string
		region string
	}{
		{"GB-1-02", "🇬🇧", "英国"},
		{"FR-1-01", "🇫🇷", "法国"},
		{"DE-1-01", "🇩🇪", "德国"},
		{"US-0-05", "🇺🇸", "美国"},
		{"Azure-MY", "🇲🇾", "马来西亚"},
		{"UK-01", "🇬🇧", "英国"},
		{"Russia-01", "🇷🇺", "Russia"},
		{"越南3-X", "🇻🇳", "越南"},
		{"日本高速01", "🇯🇵", "日本"},
		{"Hong Kong 01", "🇭🇰", "Hong Kong"},
		{"Japan 01", "🇯🇵", "Japan"},
		{"United States 01", "🇺🇸", "United States"},
	}
	for _, c := range cases {
		node := ParseNode(c.name, nil)
		if node.Flag != c.flag || node.Region != c.region {
			t.Errorf("ParseNode(%q) = flag %q region %q, want %q %q", c.name, node.Flag, node.Region, c.flag, c.region)
		}
		if node.Name != c.name || node.Title != c.name {
			t.Errorf("ParseNode(%q) = name %q title %q, want both %q", c.name, node.Name, node.Title, c.name)
		}
	}
}

func TestParseNodeRegionlessNameStaysOther(t *testing.T) {
	withChineseLocale(t)

	// A name that names no region is not guessed into one: "USB" is not "US",
	// and a lowercase word is no code at all.
	for _, name := range []string{"高速01", "USB-01", "us-01", "Node-01", "Japanese 01"} {
		node := ParseNode(name, nil)
		if node.Flag != "" || node.Region != "" {
			t.Errorf("ParseNode(%q) = flag %q region %q, want no region", name, node.Flag, node.Region)
		}
	}
}

func TestParseNodeKeepsFlaggedNames(t *testing.T) {
	withChineseLocale(t)

	const name = "🇯🇵日本高速01|CTCU|0.5x"
	node := ParseNode(name, map[string]int{name: 42})
	switch {
	case node.Flag != "🇯🇵" || node.Region != "日本":
		t.Errorf("flag and region = %q %q, want 🇯🇵 日本", node.Flag, node.Region)
	case node.Title != "高速01":
		t.Errorf("title = %q, want 高速01", node.Title)
	case node.Name != name:
		t.Errorf("name = %q, want %q", node.Name, name)
	case !slices.Equal(node.Tags, []string{"CTCU"}) || node.Multiplier != "0.5x":
		t.Errorf("tags and multiplier = %q %q, want [CTCU] 0.5x", node.Tags, node.Multiplier)
	case node.Delay.Millis != 42 || !node.Delay.Measured:
		t.Errorf("delay = %+v, want 42ms", node.Delay)
	}
}

func TestBuildGroupSharesOneRegion(t *testing.T) {
	withChineseLocale(t)

	group := model.ProxyGroup{
		Name:     "节点选择",
		Type:     model.GroupSelector,
		Selected: "GB-1-02",
		Options:  []string{"🇬🇧英国01", "GB-1-02", "高速01", "Azure-MY"},
	}
	view := buildGroup(group, map[string]model.ProxyGroup{group.Name: group}, model.Snapshot{})
	if len(view.Regions) != 3 {
		t.Fatalf("regions = %+v, want 3: the United Kingdom, the other and Malaysia", view.Regions)
	}
	uk := view.Regions[0]
	if uk.Flag != "🇬🇧" || uk.Name != "英国" || len(uk.Nodes) != 2 {
		t.Fatalf("first region = %+v, want 🇬🇧 英国 with 2 nodes", uk)
	}
	if uk.Nodes[1].Name != "GB-1-02" || uk.Nodes[1].Title != "GB-1-02" {
		t.Errorf("no-flag node = %q %q, want its name kept whole", uk.Nodes[1].Name, uk.Nodes[1].Title)
	}
	if other := view.Regions[1]; other.Flag != "" || other.Name != "其他" || len(other.Nodes) != 1 {
		t.Errorf("second region = %+v, want the other region with 高速01", other)
	}
	if my := view.Regions[2]; my.Flag != "🇲🇾" || my.Name != "马来西亚" || len(my.Nodes) != 1 {
		t.Errorf("third region = %+v, want 🇲🇾 马来西亚 with Azure-MY", my)
	}
}

func TestLeadingRegionCodes(t *testing.T) {
	withChineseLocale(t)

	// The codes providers write as a name segment of their own.
	codes := []string{
		"HK", "TW", "JP", "SG", "KR", "US", "GB", "DE", "FR", "NL", "CA", "AU", "RU",
		"IN", "TR", "MY", "TH", "PH", "VN", "AR", "BR", "ID", "MO", "CN", "CH",
	}
	for _, code := range codes {
		flag, known := countryFlags[code]
		if !known {
			t.Fatalf("code %q carries no flag", code)
		}
		if gotFlag, gotRegion := nameRegion(code + "-1-01"); gotFlag != flag || gotRegion != countryNames[flag] {
			t.Errorf("nameRegion(%s-1-01) = %q %q, want %q %q", code, gotFlag, gotRegion, flag, countryNames[flag])
		}
	}
}

func TestRegionWordsNameARegion(t *testing.T) {
	withChineseLocale(t)

	for _, word := range regionWords {
		flag, known := countryFlags[word.code]
		if !known {
			t.Errorf("region word %q names code %q, which no flag carries", word.word, word.code)
			continue
		}
		// A word spelled as a code, as UK is, reads as the name of its
		// region; any other word keeps the provider's wording.
		want := word.word
		if len(word.word) == 2 && word.word == strings.ToUpper(word.word) {
			want = regionName(flag, true)
		}
		if gotFlag, gotRegion := nameRegion(word.word); gotFlag != flag || gotRegion != want {
			t.Errorf("nameRegion(%q) = %q %q, want %q %q", word.word, gotFlag, gotRegion, flag, want)
		}
	}
	if flag, region := nameRegion("UK-01"); flag != countryFlags["GB"] || region != "英国" {
		t.Errorf("nameRegion(UK-01) = %q %q, want the British region", flag, region)
	}
}
