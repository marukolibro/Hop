package mihomo

import (
	"encoding/json/v2"
	"fmt"
	"strings"
	"testing"
	"time"
)

func benchConnectionsPayload500() []byte {
	var sb strings.Builder
	sb.WriteString(`{"downloadTotal":1234567890,"uploadTotal":987654321,"connections":[`)
	now := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC).Format(time.RFC3339Nano)
	for i := range 500 {
		if i > 0 {
			sb.WriteByte(',')
		}
		fmt.Fprintf(&sb,
			`{"id":"conn-%04d","metadata":{"network":"tcp","host":"api-%d.example.com","sniffHost":"","destinationIP":"198.51.100.%d","destinationPort":"443","sourcePort":"%d","process":"curl"},"upload":%d,"download":%d,"start":"%s","chains":["🇭🇰 香港 01","自动选择","节点选择"],"rule":"DomainSuffix","rulePayload":"example.com"}`,
			i, i, i%250, 50000+i, i*512, i*4096, now,
		)
	}
	sb.WriteString(`]}`)
	return []byte(sb.String())
}

func BenchmarkDecodeConnections500(b *testing.B) {
	raw := benchConnectionsPayload500()
	for b.Loop() {
		var msg connectionsMessage
		if err := json.Unmarshal(raw, &msg); err != nil {
			b.Fatalf("unmarshal: %v", err)
		}
		got := toConnections(msg)
		if len(got.Active) != 500 {
			b.Fatalf("len=%d, want 500", len(got.Active))
		}
	}
}
