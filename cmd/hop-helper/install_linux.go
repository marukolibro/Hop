//go:build linux

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"

	"hop/internal/repository/helper"
)

// runPlatformCommand handles the elevated commands Hop runs through pkexec:
// install and uninstall. They run before the serving flags apply.
func runPlatformCommand(_ context.Context, args []string) (bool, error) {
	if len(args) == 0 {
		return false, nil
	}
	switch args[0] {
	case "install":
		return true, runInstall(args[1:])
	case "uninstall":
		return true, runUninstall(args[1:])
	}
	return false, nil
}

func runInstall(args []string) error {
	flags := flag.NewFlagSet("install", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	core := flags.String("core", "", "mihomo binary to install")
	geodata := flags.String("geodata", "", "directory holding GeoSite.dat and geoip.metadb")
	uid := flags.Int("uid", -1, "uid of the user allowed to talk to the helper")
	if err := flags.Parse(args); err != nil {
		return fmt.Errorf("read the install arguments: %w", err)
	}
	if *core == "" {
		return errors.New("install: -core is required")
	}
	if *uid < 0 {
		return errors.New("install: -uid is required")
	}
	logFile, err := openInstallLog()
	if err != nil {
		return err
	}
	defer logFile.Close()
	slog.SetDefault(slog.New(slog.NewTextHandler(logFile, nil)))
	slog.Info("installing the helper", "core", *core, "geodata", *geodata, "uid", *uid)

	self, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locate the helper binary: %w", err)
	}
	if err := stopUnit(); err != nil {
		slog.Warn("could not stop a previous helper unit", "error", err)
	}
	for _, dir := range []string{filepath.Dir(helper.ToolPath), helper.HomeDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create the helper's directory (dir=%q): %w", dir, err)
		}
	}
	if err := os.Chmod(helper.HomeDir, 0o700); err != nil {
		return fmt.Errorf("guard the helper's home (dir=%q): %w", helper.HomeDir, err)
	}
	if err := copyFile(self, helper.ToolPath, 0o755); err != nil {
		return err
	}
	if err := copyFile(*core, helper.CorePath, 0o755); err != nil {
		return err
	}
	if err := seedGeodata(*geodata); err != nil {
		return err
	}
	if err := os.WriteFile(helper.UnitPath, []byte(helper.UnitFile(*uid)), 0o644); err != nil {
		return fmt.Errorf("write the helper's systemd unit (path=%q): %w", helper.UnitPath, err)
	}
	if err := systemctl("daemon-reload"); err != nil {
		return err
	}
	if err := systemctl("enable", "--now", helper.UnitName); err != nil {
		return err
	}
	slog.Info("the helper is installed", "unit", helper.UnitName, "uid", *uid)
	return nil
}

func runUninstall(args []string) error {
	flags := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	if err := flags.Parse(args); err != nil {
		return fmt.Errorf("read the uninstall arguments: %w", err)
	}
	logFile, err := openInstallLog()
	if err != nil {
		return err
	}
	defer logFile.Close()
	slog.SetDefault(slog.New(slog.NewTextHandler(logFile, nil)))
	slog.Info("uninstalling the helper")
	_ = systemctl("disable", "--now", helper.UnitName)
	_ = os.Remove(helper.UnitPath)
	_ = systemctl("daemon-reload")
	_ = os.Remove(helper.SocketPath)
	_ = os.Remove(helper.ToolPath)
	_ = os.RemoveAll(helper.HomeDir)
	_ = os.Remove(filepath.Dir(helper.ToolPath))
	slog.Info("the helper is uninstalled")
	return nil
}

func openInstallLog() (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(helper.InstallLogPath), 0o755); err != nil {
		return nil, err
	}
	return os.OpenFile(helper.InstallLogPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
}

func stopUnit() error {
	return systemctl("disable", "--now", helper.UnitName)
}

func systemctl(args ...string) error {
	cmd := exec.Command("/usr/bin/systemctl", args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("systemctl %s: %w (output=%q)", strconv.Quote(fmt.Sprint(args)), err, string(out))
	}
	return nil
}

func copyFile(src, dst string, perm os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("open %q: %w", src, err)
	}
	defer in.Close()
	tmp := dst + ".incoming"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return fmt.Errorf("stage %q: %w", dst, err)
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("copy %q to %q: %w", src, dst, errors.Join(copyErr, closeErr))
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("install %q: %w", dst, err)
	}
	return os.Chmod(dst, perm)
}

func seedGeodata(dir string) error {
	if dir == "" {
		return nil
	}
	for _, name := range []string{"GeoSite.dat", "geoip.metadb"} {
		src := filepath.Join(dir, name)
		if _, err := os.Stat(src); err != nil {
			continue
		}
		if err := copyFile(src, filepath.Join(helper.HomeDir, name), 0o644); err != nil {
			return err
		}
	}
	return nil
}
