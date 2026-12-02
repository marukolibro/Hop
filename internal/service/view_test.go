package service

import (
	"slices"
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
		name string
		flag string
	}{
		{"GB-1-02", "🇬🇧"},
		{"FR-1-01", "🇫🇷"},
		{"DE-1-01", "🇩🇪"},
		{"US-0-05", "🇺🇸"},
		{"US美国01", "🇺🇸"},
		{"Azure-MY", "🇲🇾"},
		{"【HK】01", "🇭🇰"},
		{"UK-01", "🇬🇧"},
		{"Russia-01", "🇷🇺"},
		{"越南3-X", "🇻🇳"},
		{"日本高速01", "🇯🇵"},
		{"Hong Kong 01", "🇭🇰"},
		{"Japan 01", "🇯🇵"},
		{"United States 01", "🇺🇸"},
		// The region a name starts with wins over a code further on.
		{"日本-US解锁", "🇯🇵"},
		{"香港 IPLC TR", "🇭🇰"},
		// China first is where a line enters; what follows is where it leaves.
		{"CN-HK-01", "🇭🇰"},
		{"中国-香港 01", "🇭🇰"},
		{"中国移动 JP", "🇯🇵"},
		{"CN2-US-01", "🇺🇸"},
		{"中国香港 01", "🇭🇰"},
		{"CN-01", "🇨🇳"},
		{"中国01", "🇨🇳"},
		// TR is Trojan before another region, and Turkey otherwise.
		{"TR-HK-01", "🇭🇰"},
		{"TR-01", "🇹🇷"},
		{"HK01", "🇭🇰"},
		{"JP2-IEPL", "🇯🇵"},
		{"hk-01", "🇭🇰"},
		{"us1", "🇺🇸"},
		{"东京01", "🇯🇵"},
		{"Los Angeles 03", "🇺🇸"},
	}
	for _, c := range cases {
		node := ParseNode(c.name, nil)
		if node.Flag != c.flag {
			t.Errorf("ParseNode(%q) flag = %q, want %q", c.name, node.Flag, c.flag)
		}
		if node.Name != c.name || node.Title != c.name || NodeTitle(node) != c.name {
			t.Errorf("ParseNode(%q) = name %q title %q shown as %q, want all %q", c.name, node.Name, node.Title, NodeTitle(node), c.name)
		}
	}
}

func TestParseNodeRegionlessNameStaysOther(t *testing.T) {
	withChineseLocale(t)

	// A name that names no region is not guessed into one: "USB" is not "US",
	// and a lowercase word without a number is no code.
	for _, name := range []string{
		"高速01", "USB-01", "my server", "in", "CN2 GIA 01", "Node-01", "Japanese 01", "Trojan IN 443", "Node ID 7", "China Telecom 01", "--",
	} {
		node := ParseNode(name, nil)
		if node.Flag != "" || node.Region != "" {
			t.Errorf("ParseNode(%q) = flag %q region %q, want no region", name, node.Flag, node.Region)
		}
	}
}

func TestParseNodeKeepsFlaggedNames(t *testing.T) {
	withChineseLocale(t)

	if city := ParseNode("🇯🇵东京01", nil); city.Region != "日本" || city.Title != "东京01" {
		t.Errorf("flagged city = %q %q, want 日本 and the title 东京01", city.Region, city.Title)
	}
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
		if got := nameFlag(code + "-1-01"); got != flag {
			t.Errorf("nameFlag(%s-1-01) = %q, want %q", code, got, flag)
		}
	}
}

func TestRegionWordsNameARegion(t *testing.T) {
	for _, word := range placeWords {
		flag, known := countryFlags[word.code]
		if !known {
			t.Errorf("region word %q names code %q, which no flag carries", word.word, word.code)
			continue
		}
		if got := nameFlag(word.word); got != flag {
			t.Errorf("nameFlag(%q) = %q, want %q", word.word, got, flag)
		}
	}
}
