// Package qr is a small QR code encoder that uses only the standard library. It writes byte-mode symbols at error
// correction level L or M for versions 1 to 7 (up to 154 bytes at L and 122 at M), picks the mask by the standard four-rule
// penalty score, and draws the symbol as an SVG string or as terminal text. Longer input is refused with an error, not
// shortened. Nothing here reads a QR code. The tests check every symbol with an independent reader written in the test
// file; another decoder has read invite links from it, but no phone camera has been tried (see docs/testing.md).
package qr

import (
	"errors"
	"fmt"
)

// Level is the error correction level.
type Level int

const (
	// L recovers about 7 percent damage.
	L Level = iota
	// M recovers about 15 percent damage.
	M
)

// String returns "L" or "M".
func (l Level) String() string {
	if l == M {
		return "M"
	}
	return "L"
}

// formatBits is the two-bit level indicator in the format information: L is 01 and M is 00.
func (l Level) formatBits() int {
	if l == M {
		return 0
	}
	return 1
}

// MaxVersion is the largest version this encoder writes.
const MaxVersion = 7

// ErrTooLong is returned (wrapped) for input that does not fit version MaxVersion at the chosen level.
var ErrTooLong = errors.New("qr: too much data for a QR code of this encoder")

// blocks describes how a version's codewords split: every block holds dataPer data codewords and ecPer error correction
// codewords. For versions 1 to 7 at levels L and M all blocks are the same size (the unequal-block versions start at 5-Q).
type blocks struct{ ecPer, count, dataPer int }

// blockTable is indexed by version-1 and level.
var blockTable = [MaxVersion][2]blocks{
	{{7, 1, 19}, {10, 1, 16}},
	{{10, 1, 34}, {16, 1, 28}},
	{{15, 1, 55}, {26, 1, 44}},
	{{20, 1, 80}, {18, 2, 32}},
	{{26, 1, 108}, {24, 2, 43}},
	{{18, 2, 68}, {16, 4, 27}},
	{{20, 2, 78}, {18, 4, 31}},
}

// alignment holds the alignment pattern centre coordinates, indexed by version-1.
var alignment = [MaxVersion][]int{{}, {6, 18}, {6, 22}, {6, 26}, {6, 30}, {6, 34}, {6, 22, 38}}

func (b blocks) dataCodewords() int  { return b.count * b.dataPer }
func (b blocks) totalCodewords() int { return b.count * (b.dataPer + b.ecPer) }

// byteCapacity is how many bytes a symbol of that version and level holds in byte mode: the data bits less the 4-bit
// mode and 8-bit length, in whole bytes.
func byteCapacity(version int, l Level) int {
	return (blockTable[version-1][l].dataCodewords()*8 - 12) / 8
}

// Capacity is the most bytes Encode accepts at a level.
func Capacity(l Level) int { return byteCapacity(MaxVersion, l) }

// Code is a finished symbol. Dark reports its modules; the quiet zone is not part of it.
type Code struct {
	Version int
	Level   Level
	Mask    int
	size    int
	mod     [][]bool
}

// Size is the number of modules on a side, 4*Version+17.
func (c *Code) Size() int { return c.size }

// Dark reports whether the module at row, col is dark. Positions outside the symbol are light.
func (c *Code) Dark(row, col int) bool {
	return row >= 0 && col >= 0 && row < c.size && col < c.size && c.mod[row][col]
}

// EncodeBest makes a code at level M, or at level L when data is too long for M. ErrTooLong means it fits neither.
func EncodeBest(data []byte) (*Code, error) {
	c, err := Encode(data, M)
	if errors.Is(err, ErrTooLong) {
		return Encode(data, L)
	}
	return c, err
}

// Encode writes data as one byte-mode symbol at the given level, in the smallest version that holds it.
func Encode(data []byte, l Level) (*Code, error) {
	if l != L && l != M {
		return nil, errors.New("qr: unknown error correction level")
	}
	if len(data) == 0 {
		return nil, errors.New("qr: nothing to encode")
	}
	version := 0
	for v := 1; v <= MaxVersion; v++ {
		if len(data) <= byteCapacity(v, l) {
			version = v
			break
		}
	}
	if version == 0 {
		return nil, fmt.Errorf("%w: %d bytes, and level %s holds at most %d", ErrTooLong, len(data), l, Capacity(l))
	}
	b := blockTable[version-1][l]
	codewords := interleave(dataCodewords(data, b.dataCodewords()), b)
	size := 4*version + 17
	g := newGrid(size, version)
	g.place(codewords)
	best, bestScore := 0, -1
	for mask := 0; mask < 8; mask++ {
		trial := g.masked(mask, l)
		if s := penalty(trial); bestScore < 0 || s < bestScore {
			best, bestScore = mask, s
		}
	}
	return &Code{Version: version, Level: l, Mask: best, size: size, mod: g.masked(best, l)}, nil
}

// dataCodewords is the bit stream of one byte-mode segment, padded to n codewords.
func dataCodewords(data []byte, n int) []byte {
	var bits []bool
	put := func(v, count int) {
		for i := count - 1; i >= 0; i-- {
			bits = append(bits, v>>i&1 == 1)
		}
	}
	put(0b0100, 4)
	put(len(data), 8)
	for _, c := range data {
		put(int(c), 8)
	}
	if room := n*8 - len(bits); room < 4 {
		put(0, room)
	} else {
		put(0, 4)
	}
	for len(bits)%8 != 0 {
		bits = append(bits, false)
	}
	out := make([]byte, 0, n)
	for i := 0; i < len(bits); i += 8 {
		var c byte
		for j := 0; j < 8; j++ {
			c <<= 1
			if bits[i+j] {
				c |= 1
			}
		}
		out = append(out, c)
	}
	for pad := byte(0xEC); len(out) < n; pad ^= 0xEC ^ 0x11 {
		out = append(out, pad)
	}
	return out
}

// interleave splits the data codewords into blocks, appends each block's error correction, and interleaves them: the
// first data codeword of every block, the second of every block, and so on, then the error correction the same way.
func interleave(data []byte, b blocks) []byte {
	var dataBlocks, ecBlocks [][]byte
	for i := 0; i < b.count; i++ {
		d := data[i*b.dataPer : (i+1)*b.dataPer]
		dataBlocks = append(dataBlocks, d)
		ecBlocks = append(ecBlocks, remainder(d, b.ecPer))
	}
	out := make([]byte, 0, b.totalCodewords())
	for i := 0; i < b.dataPer; i++ {
		for _, d := range dataBlocks {
			out = append(out, d[i])
		}
	}
	for i := 0; i < b.ecPer; i++ {
		for _, e := range ecBlocks {
			out = append(out, e[i])
		}
	}
	return out
}

// formatInfo is the 15-bit format information for a level and mask: five data bits, ten BCH(15,5) check bits with the
// generator 0x537, XORed with 0x5412.
func formatInfo(l Level, mask int) int {
	data := l.formatBits()<<3 | mask
	rem := data
	for i := 0; i < 10; i++ {
		rem = rem<<1 ^ (rem>>9)*0x537
	}
	return (data<<10 | rem) ^ 0x5412
}

// versionInfo is the 18-bit version information (versions 7 and up): six data bits and twelve BCH(18,6) check bits with the
// generator 0x1F25.
func versionInfo(version int) int {
	rem := version
	for i := 0; i < 12; i++ {
		rem = rem<<1 ^ (rem>>11)*0x1F25
	}
	return version<<12 | rem
}

// grid is a symbol under construction: modules, and which of them belong to a function pattern (so carry no data).
type grid struct {
	size, version int
	mod           [][]bool
	fn            [][]bool
}

func newGrid(size, version int) *grid {
	g := &grid{size: size, version: version}
	g.mod = make([][]bool, size)
	g.fn = make([][]bool, size)
	for i := range g.mod {
		g.mod[i] = make([]bool, size)
		g.fn[i] = make([]bool, size)
	}
	g.drawFunctionPatterns()
	return g
}

func (g *grid) set(row, col int, dark bool) {
	g.mod[row][col] = dark
	g.fn[row][col] = true
}

func (g *grid) drawFunctionPatterns() {
	for i := 0; i < g.size; i++ {
		g.set(6, i, i%2 == 0)
		g.set(i, 6, i%2 == 0)
	}
	for _, origin := range [][2]int{{0, 0}, {0, g.size - 7}, {g.size - 7, 0}} {
		for dy := -1; dy <= 7; dy++ {
			for dx := -1; dx <= 7; dx++ {
				r, c := origin[0]+dy, origin[1]+dx
				if r < 0 || c < 0 || r >= g.size || c >= g.size {
					continue
				}
				ring := max(abs(dx-3), abs(dy-3))
				g.set(r, c, ring != 2 && ring != 4)
			}
		}
	}
	pos := alignment[g.version-1]
	for i, cy := range pos {
		for j, cx := range pos {
			if i == 0 && j == 0 || i == 0 && j == len(pos)-1 || i == len(pos)-1 && j == 0 {
				continue
			}
			for dy := -2; dy <= 2; dy++ {
				for dx := -2; dx <= 2; dx++ {
					g.set(cy+dy, cx+dx, max(abs(dx), abs(dy)) != 1)
				}
			}
		}
	}
	g.drawFormat(L, 0) // reserves the format modules; Encode draws the real bits for each mask
	if g.version >= 7 {
		bits := versionInfo(g.version)
		for i := 0; i < 18; i++ {
			a, b := g.size-11+i%3, i/3
			dark := bits>>i&1 == 1
			g.set(b, a, dark)
			g.set(a, b, dark)
		}
	}
}

// drawFormat writes both copies of the format information and the always-dark module.
func (g *grid) drawFormat(l Level, mask int) {
	bits := formatInfo(l, mask)
	bit := func(i int) bool { return bits>>i&1 == 1 }
	for i := 0; i <= 5; i++ {
		g.set(i, 8, bit(i))
	}
	g.set(7, 8, bit(6))
	g.set(8, 8, bit(7))
	g.set(8, 7, bit(8))
	for i := 9; i < 15; i++ {
		g.set(8, 14-i, bit(i))
	}
	for i := 0; i < 8; i++ {
		g.set(8, g.size-1-i, bit(i))
	}
	for i := 8; i < 15; i++ {
		g.set(g.size-15+i, 8, bit(i))
	}
	g.set(g.size-8, 8, true)
}

// place puts the codeword bits in the data modules: two-module-wide columns from the right edge, alternately upward and
// downward, skipping function modules and the vertical timing column.
func (g *grid) place(codewords []byte) {
	i := 0
	for right := g.size - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5
		}
		for vert := 0; vert < g.size; vert++ {
			for j := 0; j < 2; j++ {
				col := right - j
				row := vert
				if (right+1)&2 == 0 {
					row = g.size - 1 - vert
				}
				if !g.fn[row][col] && i < len(codewords)*8 {
					g.mod[row][col] = codewords[i/8]>>(7-i%8)&1 == 1
					i++
				}
			}
		}
	}
}

// maskFlips reports whether mask pattern m inverts the module at row, col.
func maskFlips(m, row, col int) bool {
	switch m {
	case 0:
		return (row+col)%2 == 0
	case 1:
		return row%2 == 0
	case 2:
		return col%3 == 0
	case 3:
		return (row+col)%3 == 0
	case 4:
		return (row/2+col/3)%2 == 0
	case 5:
		return row*col%2+row*col%3 == 0
	case 6:
		return (row*col%2+row*col%3)%2 == 0
	}
	return ((row+col)%2+row*col%3)%2 == 0
}

// masked returns a copy of the modules with mask applied to the data modules and the format information for the mask
// drawn in.
func (g *grid) masked(mask int, l Level) [][]bool {
	c := &grid{size: g.size, version: g.version, fn: g.fn, mod: make([][]bool, g.size)}
	for r := range g.mod {
		c.mod[r] = append([]bool(nil), g.mod[r]...)
		for col := range c.mod[r] {
			if !g.fn[r][col] && maskFlips(mask, r, col) {
				c.mod[r][col] = !c.mod[r][col]
			}
		}
	}
	c.drawFormat(l, mask)
	return c.mod
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// penalty is the standard mask score, the sum of four rules; lower is better.
func penalty(m [][]bool) int {
	return penaltyRuns(m) + penaltyBlocks(m) + penaltyFinderLike(m) + penaltyBalance(m)
}

// penaltyRuns: 3 points for each run of five or more same-coloured modules in a row or column, plus 1 for each module
// beyond five.
func penaltyRuns(m [][]bool) int {
	n, total := len(m), 0
	for a := 0; a < n; a++ {
		for _, byRow := range []bool{true, false} {
			run := 1
			at := func(i int) bool {
				if byRow {
					return m[a][i]
				}
				return m[i][a]
			}
			for i := 1; i <= n; i++ {
				if i < n && at(i) == at(i-1) {
					run++
					continue
				}
				if run >= 5 {
					total += run - 2
				}
				run = 1
			}
		}
	}
	return total
}

// penaltyBlocks: 3 points for each 2 by 2 block of one colour.
func penaltyBlocks(m [][]bool) int {
	total := 0
	for r := 0; r+1 < len(m); r++ {
		for c := 0; c+1 < len(m); c++ {
			if v := m[r][c]; m[r][c+1] == v && m[r+1][c] == v && m[r+1][c+1] == v {
				total += 3
			}
		}
	}
	return total
}

// penaltyFinderLike: 40 points for each place in a row or column that reads dark-light-dark-dark-dark-light-dark with four
// light modules before or after (the pattern of a finder, which a scanner could mistake for one).
func penaltyFinderLike(m [][]bool) int {
	patterns := [2][11]bool{
		{true, false, true, true, true, false, true, false, false, false, false},
		{false, false, false, false, true, false, true, true, true, false, true},
	}
	n, total := len(m), 0
	for a := 0; a < n; a++ {
		for start := 0; start+11 <= n; start++ {
			for _, p := range patterns {
				row, col := true, true
				for k := 0; k < 11; k++ {
					row = row && m[a][start+k] == p[k]
					col = col && m[start+k][a] == p[k]
				}
				if row {
					total += 40
				}
				if col {
					total += 40
				}
			}
		}
	}
	return total
}

// penaltyBalance: 10 points for each full 5 percent the share of dark modules is away from 50 percent.
func penaltyBalance(m [][]bool) int {
	dark, total := 0, len(m)*len(m)
	for _, row := range m {
		for _, v := range row {
			if v {
				dark++
			}
		}
	}
	return abs(dark*100-total*50) / total / 5 * 10
}
