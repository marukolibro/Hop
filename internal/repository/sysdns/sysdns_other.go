//go:build !darwin && !linux

package sysdns

import (
	"context"
	"errors"
)

// ErrUnsupported says the system DNS cannot be managed on this platform.
var ErrUnsupported = errors.New("managing the system DNS is not supported on this platform yet")

// Read is a stub everywhere but darwin.
func Read(context.Context, string) ([]string, error) { return nil, ErrUnsupported }

// Write is a stub everywhere but darwin.
func Write(context.Context, string, []string) error { return ErrUnsupported }

// FillBackup is a stub everywhere but darwin and Linux.
func FillBackup(context.Context, *Backup) error { return ErrUnsupported }

// Restore is a stub everywhere but darwin and Linux.
func Restore(context.Context, Backup, string) error { return ErrUnsupported }

// RestoreAbsent is a stub everywhere but darwin and Linux.
func RestoreAbsent(Backup, string) bool { return false }

// FlushCache is a stub everywhere but darwin.
func FlushCache(context.Context) error { return ErrUnsupported }

// Backup mirrors the darwin type so the helper compiles anywhere.
type Backup struct {
	Services map[string][]string `json:"services"`
}

// Encode is a stub everywhere but darwin.
func (b Backup) Encode() ([]byte, error) { return nil, ErrUnsupported }

// DecodeBackup is a stub everywhere but darwin.
func DecodeBackup([]byte) (Backup, error) { return Backup{}, ErrUnsupported }
