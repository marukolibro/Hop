package service

import (
	"context"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"hop/internal/model"
)

const recentLogsLimit = 1000

// MonitorCore streams what the core is doing.
type MonitorCore interface {
	Connections(ctx context.Context) (model.Connections, error)
	StreamConnections(ctx context.Context, handle func(model.Connections)) error
	CloseConnection(ctx context.Context, id string) error
	CloseAllConnections(ctx context.Context) error
	StreamLogs(ctx context.Context, level string, handle func(model.LogEntry)) error
	StreamMemory(ctx context.Context, handle func(uint64)) error
}

// ProcessMemory reads the memory Hop's own process holds.
type ProcessMemory interface {
	Resident() (uint64, error)
}

// MonitorService shows the core's connections, log and memory, and Hop's.
type MonitorService struct {
	core       MonitorCore
	self       ProcessMemory
	logMu      sync.Mutex
	recentLogs []model.LogEntry
	latestMem  atomic.Pointer[model.Memory]
}

// NewMonitorService returns a service backed by core, reading Hop's own
// memory through self.
func NewMonitorService(core MonitorCore, self ProcessMemory) *MonitorService {
	return &MonitorService{core: core, self: self}
}

// Connections returns a single snapshot of the core's connection table.
func (s *MonitorService) Connections(ctx context.Context) (model.Connections, error) {
	return s.core.Connections(ctx)
}

// WatchConnections calls handle with each connection table snapshot until ctx
// is done or the stream fails. Ordering is deferred to views that render rows,
// avoiding an O(N log N) clone and sort every second while hidden or idle.
func (s *MonitorService) WatchConnections(ctx context.Context, handle func(model.Connections)) error {
	return s.core.StreamConnections(ctx, handle)
}

// CloseConnection closes one connection.
func (s *MonitorService) CloseConnection(ctx context.Context, id string) error {
	return s.core.CloseConnection(ctx, id)
}

// CloseAllConnections closes every connection.
func (s *MonitorService) CloseAllConnections(ctx context.Context) error {
	return s.core.CloseAllConnections(ctx)
}

// WatchLogs calls handle for every log line at level or above until ctx is
// done or the stream fails.
func (s *MonitorService) WatchLogs(ctx context.Context, level string, handle func(model.LogEntry)) error {
	return s.core.StreamLogs(ctx, level, func(entry model.LogEntry) {
		s.recordLog(entry)
		handle(entry)
	})
}

func (s *MonitorService) recordLog(entry model.LogEntry) {
	s.logMu.Lock()
	defer s.logMu.Unlock()
	s.recentLogs = AppendLogs(s.recentLogs, []model.LogEntry{entry}, recentLogsLimit)
}

// RecentLogs returns up to limit newest buffered core log entries matching the
// minimum level (debug/info/warning/error) and optional case-insensitive query.
func (s *MonitorService) RecentLogs(minLevel string, query string, limit int) []model.LogEntry {
	if limit <= 0 {
		return nil
	}
	levels := levelsAtOrAbove(minLevel)
	needle := strings.ToLower(strings.TrimSpace(query))
	s.logMu.Lock()
	snapshot := slices.Clone(s.recentLogs)
	s.logMu.Unlock()
	var matched []model.LogEntry
	for i := len(snapshot) - 1; i >= 0 && len(matched) < limit; i-- {
		e := snapshot[i]
		if !slices.Contains(levels, e.Level) {
			continue
		}
		if needle != "" && !strings.Contains(strings.ToLower(e.Message), needle) {
			continue
		}
		matched = append(matched, e)
	}
	slices.Reverse(matched)
	return matched
}

func levelsAtOrAbove(minLevel string) []string {
	switch strings.ToLower(strings.TrimSpace(minLevel)) {
	case model.LogDebug:
		return []string{model.LogDebug, model.LogInfo, model.LogWarning, model.LogError}
	case model.LogWarning:
		return []string{model.LogWarning, model.LogError}
	case model.LogError:
		return []string{model.LogError}
	default:
		return []string{model.LogInfo, model.LogWarning, model.LogError}
	}
}

// LatestMemory returns the most recent memory sample recorded by WatchMemory.
func (s *MonitorService) LatestMemory() (model.Memory, bool) {
	if mem := s.latestMem.Load(); mem != nil {
		return *mem, true
	}
	return model.Memory{}, false
}

// NewestFirst returns conns with the most recent connection first. The
// input is not modified.
func NewestFirst(conns model.Connections) model.Connections {
	active := make([]model.Connection, len(conns.Active))
	copy(active, conns.Active)
	sort.SliceStable(active, func(i, j int) bool { return active[i].Start.After(active[j].Start) })
	conns.Active = active
	return conns
}

// AppendLogs appends batch to entries in place when capacity allows, keeping
// at most the newest limit lines. The backing array of entries may be reused.
func AppendLogs(entries []model.LogEntry, batch []model.LogEntry, limit int) []model.LogEntry {
	if limit <= 0 {
		return nil
	}
	if len(batch) == 0 {
		if len(entries) > limit {
			n := copy(entries, entries[len(entries)-limit:])
			clear(entries[n:])
			return entries[:n]
		}
		return entries
	}
	if len(batch) >= limit {
		tail := batch[len(batch)-limit:]
		if cap(entries) < limit {
			out := make([]model.LogEntry, limit)
			copy(out, tail)
			return out
		}
		entries = entries[:limit]
		copy(entries, tail)
		return entries
	}
	total := len(entries) + len(batch)
	if total <= limit {
		return append(entries, batch...)
	}
	drop := total - limit
	if cap(entries) >= limit {
		kept := copy(entries, entries[drop:])
		entries = entries[:kept]
		return append(entries, batch...)
	}
	out := make([]model.LogEntry, 0, limit)
	out = append(out, entries[drop:]...)
	return append(out, batch...)
}

// WatchMemory calls handle with the memory of Hop and of its core whenever
// the core reports its own, about once a second, until ctx is done or the
// stream fails. Hop's is read at the same moment, so the two belong
// together.
func (s *MonitorService) WatchMemory(ctx context.Context, handle func(model.Memory)) error {
	var readErr error
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	err := s.core.StreamMemory(ctx, func(core uint64) {
		app, err := s.self.Resident()
		if err != nil {
			readErr = err
			cancel()
			return
		}
		sample := model.Memory{App: app, Core: core}
		s.latestMem.Store(&sample)
		handle(sample)
	})
	if readErr != nil {
		return readErr
	}
	return err
}
