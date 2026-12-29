package mcp

import (
	"context"
	"fmt"
	"slices"
	"time"

	"hop/internal/model"
)

const auditLimit = 30

type auditRecord struct {
	entry model.MCPAuditEntry
	undo  func(context.Context) error
}

func (s *Server) recordAudit(
	kind model.MCPChangeKind,
	tool string,
	action model.MCPChangeAction,
	fields model.MCPChangeFields,
	duration time.Duration,
	undo func(context.Context) error,
) {
	id := fmt.Sprintf("mcp-%d", s.auditSeq.Add(1))
	rec := auditRecord{
		entry: model.MCPAuditEntry{
			ID:         id,
			Timestamp:  time.Now(),
			Tool:       tool,
			Kind:       kind,
			Action:     action,
			Fields:     fields,
			DurationMs: duration.Milliseconds(),
			Undoable:   undo != nil,
		},
		undo: undo,
	}
	s.auditMu.Lock()
	s.audit = slices.Insert(s.audit, 0, rec)
	if len(s.audit) > auditLimit {
		clear(s.audit[auditLimit:])
		s.audit = s.audit[:auditLimit]
	}
	s.auditMu.Unlock()
	s.notify(kind, tool, action, fields)
}

// AuditLog returns a snapshot of recent MCP write operations, newest first.
func (s *Server) AuditLog() []model.MCPAuditEntry {
	s.auditMu.Lock()
	defer s.auditMu.Unlock()
	out := make([]model.MCPAuditEntry, len(s.audit))
	for i, rec := range s.audit {
		out[i] = rec.entry
	}
	return out
}

// Undo reverts one recorded undoable MCP write operation by ID and notifies the
// native dashboard to refresh its state.
func (s *Server) Undo(ctx context.Context, id string) (model.MCPAuditEntry, error) {
	s.auditMu.Lock()
	idx := slices.IndexFunc(s.audit, func(rec auditRecord) bool { return rec.entry.ID == id })
	if idx < 0 {
		s.auditMu.Unlock()
		return model.MCPAuditEntry{}, fmt.Errorf("MCP audit entry %q not found", id)
	}
	rec := s.audit[idx]
	if !rec.entry.Undoable || rec.undo == nil {
		s.auditMu.Unlock()
		return model.MCPAuditEntry{}, fmt.Errorf("MCP change %q is not undoable", id)
	}
	if rec.entry.Undone {
		s.auditMu.Unlock()
		return rec.entry, nil
	}
	undoFn := rec.undo
	s.auditMu.Unlock()

	if err := undoFn(ctx); err != nil {
		return model.MCPAuditEntry{}, err
	}
	s.InvalidateCache()

	s.auditMu.Lock()
	var updated model.MCPAuditEntry
	if pos := slices.IndexFunc(s.audit, func(r auditRecord) bool { return r.entry.ID == id }); pos >= 0 {
		s.audit[pos].entry.Undone = true
		updated = s.audit[pos].entry
	} else {
		rec.entry.Undone = true
		updated = rec.entry
	}
	s.auditMu.Unlock()

	s.notify(rec.entry.Kind, "undo", model.MCPChangeUndo, model.MCPChangeFields{})
	return updated, nil
}
