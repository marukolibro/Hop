//go:build windows || linux

package handler

import (
	"bytes"
	"embed"
	"image"
	"image/draw"
	"image/png"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"

	"hop/internal/service"
)

// flagAssets holds the flags Hop draws: the Twemoji pictures of the regional
// indicator pairs, one file a flag, named by their lowercased code points.
//
//go:embed flags/*.png
var flagAssets embed.FS

// flagAssetsVersion is the Twemoji release the pictures in flags come from:
// jdecked/twemoji v17.0.3. Its graphics are CC BY 4.0, as flags/LICENSE-GRAPHICS
// says, and its subdivision tag flags are left out: only the two letters of a
// country's code are here. Windows and Linux draw no flag glyph, so Hop draws
// these pictures and, where one is missing, the country's code.
const flagAssetsVersion = "v17.0.3"

// flagTextScale is how much wider a flag picture stands than the size of the
// text it leads.
const flagTextScale float32 = 1.15

// flagBadgeScale is how much of a flag's box the code badge fills when the
// picture is missing.
const flagBadgeScale float32 = 0.42

var (
	flagCacheMu sync.Mutex
	flagBitmaps = map[string]*ui.Bitmap{}
	// flagPictures keep the pixels a bitmap was made of, so that one whose
	// pixels a renderer released can convert them again.
	flagPictures = map[string]image.Image{}
	flagMissing  = map[string]bool{}
)

// flagText is flag as text alone shows it, the code rather than the emoji,
// which Windows draws as its letters: "HK" for the flag of Hong Kong; "" when
// it names no country.
func flagText(flag string) string {
	return flagCode(flag)
}

// shownName is a group's or node's name as a text line shows it: every flag
// Hop shows differently replaced, and a leading flag written as its code,
// which is all Windows can draw in text.
func shownName(name string) string {
	for flag, replacement := range flagReplacements {
		name = strings.ReplaceAll(name, flag, replacement)
	}
	flag, ok := service.LeadingFlag(name)
	if !ok {
		return name
	}
	code := flagCode(flag)
	rest := strings.TrimSpace(strings.TrimPrefix(name, flag))
	if code == "" {
		return rest
	}
	return strings.TrimSpace(code + " " + rest)
}

// flagPath is where the picture of code is, "" for anything but two letters.
func flagPath(code string) string {
	if len(code) != 2 || code[0] < 'A' || code[0] > 'Z' || code[1] < 'A' || code[1] > 'Z' {
		return ""
	}
	return "flags/" + regionalIndicatorHex(code[0]) + "-" + regionalIndicatorHex(code[1]) + ".png"
}

// regionalIndicatorHex is the code point of a letter's regional indicator,
// in the hexadecimal Twemoji names its files by.
func regionalIndicatorHex(letter byte) string {
	return strconv.FormatInt(int64(0x1F1E6+rune(letter)-'A'), 16)
}

// flagBitmap is the picture of code, decoded once and kept: converting an
// image is not free, and a build may ask for the same flag many times. nil
// when there is no picture of it.
func flagBitmap(code string) *ui.Bitmap {
	path := flagPath(code)
	if path == "" {
		return nil
	}
	flagCacheMu.Lock()
	defer flagCacheMu.Unlock()
	if bitmap, ok := flagBitmaps[code]; ok {
		return bitmap
	}
	if flagMissing[code] {
		return nil
	}
	data, err := flagAssets.ReadFile(path)
	if err != nil {
		flagMissing[code] = true
		return nil
	}
	picture, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		flagMissing[code] = true
		return nil
	}
	flagPictures[code] = trimTransparent(picture)
	flagBitmaps[code] = ui.NewBitmap(flagPictures[code])
	return flagBitmaps[code]
}

// trimTransparent is picture without its transparent borders: Twemoji draws
// every flag on a square canvas, the flag a wide band in the middle of it.
func trimTransparent(picture image.Image) image.Image {
	box := opaqueBounds(picture)
	if box == picture.Bounds() {
		return picture
	}
	trimmed := image.NewNRGBA(image.Rect(0, 0, box.Dx(), box.Dy()))
	draw.Draw(trimmed, trimmed.Bounds(), picture, box.Min, draw.Src)
	return trimmed
}

// opaqueBounds is the area of picture that shows something.
func opaqueBounds(picture image.Image) image.Rectangle {
	bounds := picture.Bounds()
	box := image.Rectangle{}
	found := false
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			if _, _, _, alpha := picture.At(x, y).RGBA(); alpha <= 0x1000 {
				continue
			}
			pixel := image.Rect(x, y, x+1, y+1)
			if !found {
				box, found = pixel, true
				continue
			}
			box = box.Union(pixel)
		}
	}
	if !found {
		return bounds
	}
	return box
}

// flagImage is flag as a picture in a box sized for text of size, drawn from
// the Twemoji assets, or its code when no picture of it is there: never the
// emoji, which Windows draws as two letters of its own.
func flagImage(c *ui.Context, t *ui.Theme, flag string, size float32) ui.Element {
	code := flagCode(flag)
	side := size * flagTextScale
	box := ui.Box(c).Width(side).Height(side).Center()
	if bitmap := flagBitmap(code); bitmap != nil {
		box.Children(func() {
			ui.Image(c, bitmap).Width(side)
		})
		return box
	}
	if code == "" {
		box.Children(func() {})
		return box
	}
	box.Children(func() {
		ui.Text(c, code).FontSize(side * flagBadgeScale).FontWeight(weightSemibold).TextColor(t.TextMuted).NoWrap()
	})
	return box
}
