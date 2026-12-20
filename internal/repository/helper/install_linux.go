//go:build linux

package helper

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// Installer installs and removes the helper's systemd unit. Installing is
// the user's action: it runs the bundled helper elevated through pkexec, and
// that process copies itself and the core in, writes the unit and starts it.
// Nothing here runs elevated itself.
type Installer struct{}

// InstalledVersion returns the version of the helper answering on the
// production socket. A socket file alone, left by a helper that was killed,
// is not an install: the error says no helper answered.
func (Installer) InstalledVersion(ctx context.Context) (string, error) {
	return NewClient(SocketPath, versionProbeTimeout).Version(ctx)
}

// Install runs the bundled helper elevated: it copies itself and the core
// into the production paths, writes the systemd unit and starts it.
func (Installer) Install(ctx context.Context, toolSource string, coreSource string, geodataDir string, uid int) error {
	if toolSource == "" {
		return errors.New("the app ships no hop-helper; TUN cannot be installed (build it with scripts/build-helper.sh)")
	}
	args := []string{"install", "-core", coreSource, "-geodata", geodataDir, "-uid", strconv.Itoa(uid)}
	return runElevated(ctx, "install the helper", toolSource, args)
}

// Uninstall runs the installed helper elevated so it can stop the unit and
// remove the files it installed.
func (Installer) Uninstall(ctx context.Context) error {
	tool := ToolPath
	if _, err := os.Stat(tool); err != nil {
		return fmt.Errorf("the installed helper is not there (path=%q): %w", tool, err)
	}
	return runElevated(ctx, "uninstall the helper", tool, []string{"uninstall"})
}

// runElevated asks PolicyKit to run the helper as root. pkexec shows the
// desktop's authentication dialog; Hop never invokes sudo.
func runElevated(ctx context.Context, what string, exe string, args []string) error {
	pkexec, err := exec.LookPath("pkexec")
	if err != nil {
		return fmt.Errorf("%s needs pkexec (PolicyKit) to ask for administrator permission: %w", what, err)
	}
	cmd := exec.CommandContext(ctx, pkexec, append([]string{exe}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		detail := strings.TrimSpace(string(out))
		if log, readErr := os.ReadFile(InstallLogPath); readErr == nil && len(log) > 0 {
			detail = strings.TrimSpace(detail + "\n" + string(log))
		}
		return fmt.Errorf("%s with administrator privileges (output=%q): %w", what, detail, err)
	}
	return nil
}

// UnitFile is the systemd unit that runs the helper as root for uid.
func UnitFile(uid int) string {
	return fmt.Sprintf(`[Unit]
Description=Hop privileged helper
After=network.target

[Service]
Type=simple
ExecStart=%s -socket %s -home %s -core %s -allow-uid %d -manage-dns
Restart=on-failure
RestartSec=2

[Install]
WantedBy=multi-user.target
`, ToolPath, SocketPath, HomeDir, CorePath, uid)
}
