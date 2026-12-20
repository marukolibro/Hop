//go:build linux

package helper

import (
	"strings"
	"testing"
)

func TestUnitFileRunsTheHelperForTheInstallingUser(t *testing.T) {
	unit := UnitFile(1000)
	for _, want := range []string{
		ToolPath, SocketPath, HomeDir, CorePath, "-allow-uid 1000", "-manage-dns",
	} {
		if !strings.Contains(unit, want) {
			t.Errorf("unit file missing %q:\n%s", want, unit)
		}
	}
}
