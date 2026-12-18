package qr

import (
	"strconv"
	"strings"
)

// QuietZone is the light border, in modules, that a scanner needs around the symbol.
const QuietZone = 4

// SVG draws the symbol, with its quiet zone, as a standalone SVG document: dark modules on a white square, one path, no
// script and no external reference. label is the accessible name; it must be plain text without markup characters, and
// anything else is replaced by "QR code".
func (c *Code) SVG(label string) string {
	if label == "" || strings.ContainsAny(label, "<>&\"'\x00\n\r") {
		label = "QR code"
	}
	total := strconv.Itoa(c.size + 2*QuietZone)
	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ` + total + " " + total + `" width="` + strconv.Itoa((c.size+2*QuietZone)*8) + `" height="` + strconv.Itoa((c.size+2*QuietZone)*8) + `" shape-rendering="crispEdges" role="img" aria-label="` + label + `">`)
	b.WriteString(`<rect width="` + total + `" height="` + total + `" fill="#fff"/><path fill="#000" d="`)
	for r := 0; r < c.size; r++ {
		for col := 0; col < c.size; {
			if !c.mod[r][col] {
				col++
				continue
			}
			end := col
			for end < c.size && c.mod[r][end] {
				end++
			}
			w := strconv.Itoa(end - col)
			b.WriteString("M" + strconv.Itoa(col+QuietZone) + " " + strconv.Itoa(r+QuietZone) + "h" + w + "v1h-" + w + "z")
			col = end
		}
	}
	b.WriteString(`"/></svg>`)
	return b.String()
}

// Text draws the symbol, with its quiet zone, as lines of half-block characters, two module rows to a text row. Each line
// is wrapped in colour codes (black on white) so the code is dark on light on any terminal, and ends with a newline.
func (c *Code) Text() string {
	const on, off = "\x1b[30;47m", "\x1b[0m"
	var b strings.Builder
	for r := -QuietZone; r < c.size+QuietZone; r += 2 {
		b.WriteString(on)
		for col := -QuietZone; col < c.size+QuietZone; col++ {
			top, bottom := c.Dark(r, col), c.Dark(r+1, col)
			switch {
			case top && bottom:
				b.WriteString("█")
			case top:
				b.WriteString("▀")
			case bottom:
				b.WriteString("▄")
			default:
				b.WriteString(" ")
			}
		}
		b.WriteString(off + "\n")
	}
	return b.String()
}
