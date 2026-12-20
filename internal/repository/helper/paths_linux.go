//go:build linux

package helper

// Production paths, as the systemd unit runs the helper. Every one of them
// reaches the helper as a flag, so tests can run it unprivileged in temp
// dirs instead.
const (
	// SocketPath is the unix socket Hop talks to the helper on.
	SocketPath = "/run/io.github.marukolibro.hop.helper.sock"
	// HomeDir holds the helper's own files: the core's config, pid file and
	// geodata.
	HomeDir = "/var/lib/hop-helper"
	// CorePath is the mihomo binary the helper starts.
	CorePath = HomeDir + "/mihomo"
	// ToolPath is where the helper binary itself is installed.
	ToolPath = "/usr/lib/hop/hop-helper"
	// UnitName is the systemd unit that runs the helper.
	UnitName = "hop-helper.service"
	// UnitPath is the systemd unit's definition.
	UnitPath = "/etc/systemd/system/hop-helper.service"
	// InstallLogPath is the fixed record of an elevated install or uninstall.
	InstallLogPath = "/var/log/hop-helper-install.log"
)
