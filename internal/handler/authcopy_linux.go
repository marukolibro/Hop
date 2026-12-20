//go:build linux

package handler

import "hop/locales"

// tunPrivilegePrompt is how enabling TUN describes the one-time elevation
// Linux asks for.
func tunPrivilegePrompt() string { return locales.TunPromptLinux() }
