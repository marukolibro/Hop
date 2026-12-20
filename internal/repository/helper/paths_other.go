//go:build !darwin && !windows

package helper

// Production paths a privileged helper would use on this platform. TUN is
// not installed here yet; the release instance still compiles against these
// names, and the installer stub refuses every call.
const (
	// SocketPath is the unix socket Hop would talk to the helper on.
	SocketPath = "/run/io.github.marukolibro.hop.helper.sock"
	// HomeDir would hold the helper's own files.
	HomeDir = "/var/lib/io.github.marukolibro.hop.helper"
	// CorePath would be the mihomo binary the helper starts.
	CorePath = HomeDir + "/mihomo"
	// ToolPath would be where the helper binary itself is installed.
	ToolPath = "/usr/lib/hop/hop-helper"
)
