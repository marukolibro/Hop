//go:build !windows

package lan

import (
	"context"

	"hop/internal/model"
)

// FirewallInspector is a no-op outside Windows.
type FirewallInspector struct{}

// Inspect returns no conflicts on non-Windows platforms.
func (FirewallInspector) Inspect(context.Context, []model.LANEndpoint, int, string) ([]model.LANFirewallConflict, error) {
	return nil, nil
}
