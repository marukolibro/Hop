package handler

import (
	"fmt"
	"image"
	"testing"
	"time"

	"hop/internal/model"
)

func BenchmarkVisibleConnectionsFrame(b *testing.B) {
	now := time.Now()
	conns := make([]model.Connection, 500)
	for i := range conns {
		chain := []string{"节点选择", "🇭🇰 香港 01"}
		if i%3 == 0 {
			chain = []string{"DIRECT"}
		}
		conns[i] = model.Connection{
			ID:       fmt.Sprintf("conn-%04d", i),
			Host:     fmt.Sprintf("api-%d.service.example.com", i),
			Port:     "443",
			Network:  "tcp",
			Process:  fmt.Sprintf("app-%d", i%12),
			Rule:     fmt.Sprintf("DomainSuffix(service%d.example.com)", i%20),
			Chain:    chain,
			Upload:   int64(i * 1024),
			Download: int64((500 - i) * 4096),
			Start:    now.Add(-time.Duration(i) * time.Second),
		}
	}
	d := &Dashboard{}
	d.connections.data = model.Connections{Active: conns, DownloadTotal: 999999, UploadTotal: 111111}
	d.connections.filter = "api"
	d.connections.sort = connSortTraffic

	for b.Loop() {
		vis := d.visibleConnections()
		if len(vis) == 0 {
			b.Fatal("expected visible connections")
		}
	}
}

func BenchmarkFilterActiveRulesFrame(b *testing.B) {
	rules := make([]model.ActiveRule, 10000)
	for i := range rules {
		payload := fmt.Sprintf("service-%d.example.com", i)
		if i%50 == 0 {
			payload = fmt.Sprintf("google-svc-%d.example.com", i)
		}
		rules[i] = model.ActiveRule{
			Index:   i,
			Type:    "DomainSuffix",
			Payload: payload,
			Proxy:   "节点选择",
		}
	}
	for b.Loop() {
		vis := filterActiveRules(rules, "google")
		if len(vis) == 0 {
			b.Fatal("expected matching rules")
		}
	}
}

func BenchmarkFilterLogsFrame(b *testing.B) {
	entries := make([]model.LogEntry, 1000)
	levels := []string{model.LogDebug, model.LogInfo, model.LogWarning, model.LogError}
	for i := range entries {
		entries[i] = model.LogEntry{
			Level:   levels[i%len(levels)],
			Message: fmt.Sprintf("[TCP] dial proxy.example.com:%d via HK-01", 443+i),
		}
	}
	wantLevels := []string{model.LogWarning, model.LogError}
	for b.Loop() {
		vis := filterLogs(entries, wantLevels, "proxy.example")
		if len(vis) == 0 {
			b.Fatal("expected matching logs")
		}
	}
}

func BenchmarkTraySpeedIconCompose(b *testing.B) {
	mask := trayArcsMask()
	speed := image.NewRGBA(image.Rect(0, 0, traySpeedWidth*trayScale, trayHeight*trayScale))
	for i := 0; i < len(speed.Pix); i += 4 {
		speed.Pix[i] = 255
		speed.Pix[i+1] = 255
		speed.Pix[i+2] = 255
		speed.Pix[i+3] = 200
	}
	for b.Loop() {
		mark := trayMarkImage(mask, trayStateProxy, true, 0)
		pngBytes, err := traySpeedIcon(mark, speed)
		if err != nil || len(pngBytes) == 0 {
			b.Fatalf("traySpeedIcon: err=%v len=%d", err, len(pngBytes))
		}
	}
}

func BenchmarkTraySpeedIconComposeCached(b *testing.B) {
	cache := newTrayIconCache(trayArcsMask())
	speed := image.NewRGBA(image.Rect(0, 0, traySpeedWidth*trayScale, trayHeight*trayScale))
	for i := 0; i < len(speed.Pix); i += 4 {
		speed.Pix[i] = 255
		speed.Pix[i+1] = 255
		speed.Pix[i+2] = 255
		speed.Pix[i+3] = 200
	}
	mark := cache.restingMark(trayStateProxy, true)
	for b.Loop() {
		pngBytes, err := cache.composeSpeedPNG(mark, speed)
		if err != nil || len(pngBytes) == 0 {
			b.Fatalf("composeSpeedPNG: err=%v len=%d", err, len(pngBytes))
		}
	}
}

func BenchmarkFilterActiveRulesCachedFrame(b *testing.B) {
	rules := make([]model.ActiveRule, 10000)
	for i := range rules {
		payload := fmt.Sprintf("service-%d.example.com", i)
		if i%50 == 0 {
			payload = fmt.Sprintf("google-svc-%d.example.com", i)
		}
		rules[i] = model.ActiveRule{
			Index:   i,
			Type:    "DomainSuffix",
			Payload: payload,
			Proxy:   "节点选择",
		}
	}
	d := &Dashboard{}
	d.ruleInspect.rules = rules
	d.ruleInspect.rulesGen = 1
	d.ruleInspect.filter = "google"
	for b.Loop() {
		vis := d.visibleActiveRules()
		if len(vis) == 0 {
			b.Fatal("expected matching rules")
		}
	}
}

func BenchmarkFilterLogsCachedFrame(b *testing.B) {
	entries := make([]model.LogEntry, 1000)
	levels := []string{model.LogDebug, model.LogInfo, model.LogWarning, model.LogError}
	for i := range entries {
		entries[i] = model.LogEntry{
			Level:   levels[i%len(levels)],
			Message: fmt.Sprintf("[TCP] dial proxy.example.com:%d via HK-01", 443+i),
		}
	}
	wantLevels := []string{model.LogWarning, model.LogError}
	d := &Dashboard{}
	d.logs.entries = entries
	d.logs.entriesGen = 1
	d.logs.level = 1
	d.logs.filter = "proxy.example"
	for b.Loop() {
		vis := d.visibleLogs(wantLevels)
		if len(vis) == 0 {
			b.Fatal("expected matching logs")
		}
	}
}
