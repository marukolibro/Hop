package handler

import (
	"hop/internal/service"
)

// flagReplacements map flag emoji macOS draws as a crossed-out box on a Mac
// set to the China mainland region to the flag shown in their place, the
// way providers name those nodes.
var flagReplacements = map[string]string{"🇹🇼": "🇨🇳"}

// shownFlag is flag as Hop shows it.
func shownFlag(flag string) string {
	if replacement, ok := flagReplacements[flag]; ok {
		return replacement
	}
	return flag
}

// flagWidthScale bounds how wide a drawn flag is, emoji or picture, against
// the size of the text it leads.
const flagWidthScale float32 = 1.4

// flagCode is the ISO 3166 alpha-2 code of flag, after the replacement Hop
// shows; "" when it names no country. Windows draws the code where it has no
// picture of the flag.
func flagCode(flag string) string {
	code, ok := service.FlagCountry(shownFlag(flag))
	if !ok {
		return ""
	}
	return code
}
