//go:build !windows

package handler

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// flagText is flag as text alone shows it: the emoji, which macOS draws.
func flagText(flag string) string {
	return shownFlag(flag)
}

// shownName is a group's or node's name with every flag Hop shows
// differently replaced.
func shownName(name string) string {
	for flag, replacement := range flagReplacements {
		name = strings.ReplaceAll(name, flag, replacement)
	}
	return name
}

// flagImage draws a flag as the emoji it is: macOS has the glyph.
func flagImage(c *ui.Context, t *ui.Theme, flag string, size float32) ui.Element {
	return ui.Text(c, shownFlag(flag)).FontSize(size)
}
