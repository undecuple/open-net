package qr

// An independent reader for the symbols Encode writes. It is not a general QR decoder: it knows what this encoder
// promises (byte mode, one segment, level L or M, versions 1 to 7). It uses only Code's public surface (Size, Dark,
// Version, Level, Mask), its own bitwise field arithmetic, its own published tables and its own list of format and
// version information positions, so a mistake in the encoder's placement, tables or arithmetic shows up as a disagreement.
// It checks:
//   - the finder, separator, timing, alignment and dark modules, and the quiet-free size
//   - both copies of the format information: equal, BCH(15,5) valid, and equal to the published value for the level and mask
//   - the version information of version 7 (both copies)
//   - the data modules: counted, read in the zigzag order, unmasked, split into blocks, and every block a Reed-Solomon
//     codeword (zero syndromes)
//   - the bit stream: mode, length, data equal to the input, terminator and pad bytes
//   - that the mask has the lowest penalty of the eight (the lowest number on a tie), scored by a second implementation.

import (
	"math/rand"
	"strconv"
	"strings"
	"testing"
)

// Published values, typed again here rather than imported from the encoder.
var (
	publishedAlignment = map[int][]int{1: nil, 2: {6, 18}, 3: {6, 22}, 4: {6, 26}, 5: {6, 30}, 6: {6, 34}, 7: {6, 22, 38}}
	// Modules of the whole symbol that are not function patterns, in bits: the codeword bits and the remainder bits.
	publishedDataModules = map[int]int{1: 208, 2: 359, 3: 567, 4: 807, 5: 1079, 6: 1383, 7: 1568}
	// ec codewords per block, blocks, data codewords per block, indexed [version][level L=0, M=1].
	publishedBlocks = map[int][2][3]int{
		1: {{7, 1, 19}, {10, 1, 16}},
		2: {{10, 1, 34}, {16, 1, 28}},
		3: {{15, 1, 55}, {26, 1, 44}},
		4: {{20, 1, 80}, {18, 2, 32}},
		5: {{26, 1, 108}, {24, 2, 43}},
		6: {{18, 2, 68}, {16, 4, 27}},
		7: {{20, 2, 78}, {18, 4, 31}},
	}
	publishedFormat = map[Level][8]int{
		L: {0b111011111000100, 0b111001011110011, 0b111110110101010, 0b111100010011101, 0b110011000101111, 0b110001100011000, 0b110110001000001, 0b110100101110110},
		M: {0b101010000010010, 0b101000100100101, 0b101111001111100, 0b101101101001011, 0b100010111111001, 0b100000011001110, 0b100111110010111, 0b100101010100000},
	}
)

const finderArt = "1111111/1000001/1011101/1011101/1011101/1000001/1111111"

type reader struct {
	t       *testing.T
	c       *Code
	n       int
	version int
}

// isFunction says whether a module belongs to a function pattern, from the layout rules alone.
func (r *reader) isFunction(row, col int) bool {
	n := r.n
	if row < 9 && col < 9 || row < 9 && col >= n-8 || row >= n-8 && col < 9 { // finders, separators and format strips
		return true
	}
	if row == 6 || col == 6 {
		return true
	}
	if r.version >= 7 && (row < 6 && col >= n-11 || col < 6 && row >= n-11) {
		return true
	}
	pos := publishedAlignment[r.version]
	for i, cy := range pos {
		for j, cx := range pos {
			if i == 0 && j == 0 || i == 0 && j == len(pos)-1 || i == len(pos)-1 && j == 0 {
				continue
			}
			if abs(row-cy) <= 2 && abs(col-cx) <= 2 {
				return true
			}
		}
	}
	return false
}

func (r *reader) fail(format string, args ...any) {
	r.t.Helper()
	r.t.Errorf(format, args...)
}

func (r *reader) checkFunctionPatterns() {
	r.t.Helper()
	art := strings.Split(finderArt, "/")
	for _, o := range [][2]int{{0, 0}, {0, r.n - 7}, {r.n - 7, 0}} {
		for dy := 0; dy < 7; dy++ {
			for dx := 0; dx < 7; dx++ {
				if got, want := r.c.Dark(o[0]+dy, o[1]+dx), art[dy][dx] == '1'; got != want {
					r.fail("finder at %v: module (%d,%d) = %v, want %v", o, dy, dx, got, want)
					return
				}
			}
		}
	}
	for i := 0; i < 8; i++ { // separators: the light line beside each finder
		for _, p := range [][2]int{{7, i}, {i, 7}, {7, r.n - 8 + i}, {i, r.n - 8}, {r.n - 8, i}, {r.n - 8 + i, 7}} {
			if r.c.Dark(p[0], p[1]) {
				r.fail("separator module %v is dark", p)
			}
		}
	}
	for i := 8; i < r.n-8; i++ {
		if r.c.Dark(6, i) != (i%2 == 0) || r.c.Dark(i, 6) != (i%2 == 0) {
			r.fail("timing pattern wrong at %d", i)
		}
	}
	if !r.c.Dark(r.n-8, 8) {
		r.fail("the dark module at (%d,8) is light", r.n-8)
	}
	pos := publishedAlignment[r.version]
	for i, cy := range pos {
		for j, cx := range pos {
			if i == 0 && j == 0 || i == 0 && j == len(pos)-1 || i == len(pos)-1 && j == 0 {
				continue
			}
			for dy := -2; dy <= 2; dy++ {
				for dx := -2; dx <= 2; dx++ {
					want := abs(dy) == 2 || abs(dx) == 2 || dy == 0 && dx == 0
					if got := r.c.Dark(cy+dy, cx+dx); got != want {
						r.fail("alignment pattern at (%d,%d): module (%d,%d) = %v, want %v", cy, cx, dy, dx, got, want)
						return
					}
				}
			}
		}
	}
}

// formatCells lists the cells of the two copies of the 15-bit format information, most significant bit first.
func (r *reader) formatCells() (first, second [][2]int) {
	n := r.n
	for col := 0; col <= 5; col++ {
		first = append(first, [2]int{8, col})
	}
	first = append(first, [2]int{8, 7}, [2]int{8, 8}, [2]int{7, 8})
	for row := 5; row >= 0; row-- {
		first = append(first, [2]int{row, 8})
	}
	for row := n - 1; row >= n-7; row-- {
		second = append(second, [2]int{row, 8})
	}
	for col := n - 8; col <= n-1; col++ {
		second = append(second, [2]int{8, col})
	}
	return
}

func (r *reader) read(cells [][2]int) int {
	v := 0
	for _, p := range cells {
		v <<= 1
		if r.c.Dark(p[0], p[1]) {
			v |= 1
		}
	}
	return v
}

// bchRemainder divides v (shifted up by the check width) by the generator, bit by bit.
func bchRemainder(data, dataBits, gen, genBits int) int {
	v := data << (genBits - 1)
	for i := dataBits + genBits - 2; i >= genBits-1; i-- {
		if v>>i&1 == 1 {
			v ^= gen << (i - (genBits - 1))
		}
	}
	return v
}

func (r *reader) checkFormat() (level Level, mask int) {
	r.t.Helper()
	first, second := r.formatCells()
	a, b := r.read(first), r.read(second)
	if a != b {
		r.fail("the two format information copies differ: %015b and %015b", a, b)
	}
	data := a ^ 0x5412
	if rem := bchRemainder(data>>10, 5, 0x537, 11); rem != data&0x3FF {
		r.fail("format information %015b fails its BCH(15,5) check", a)
	}
	level, mask = Level(data>>13&3), data>>10&7
	switch data >> 13 & 3 {
	case 1:
		level = L
	case 0:
		level = M
	default:
		r.fail("format information names level bits %d, which this encoder never writes", data>>13&3)
	}
	if a != publishedFormat[level][mask] {
		r.fail("format information %015b is not the published value %015b for %s mask %d", a, publishedFormat[level][mask], level, mask)
	}
	if level != r.c.Level || mask != r.c.Mask {
		r.fail("format information says %s mask %d, the Code says %s mask %d", level, mask, r.c.Level, r.c.Mask)
	}
	return
}

func (r *reader) checkVersionInfo() {
	r.t.Helper()
	if r.version < 7 {
		return
	}
	// Version 7 is 000111110010010100, least significant bit first in a 6 by 3 block.
	const want = 0x07C94
	var top, left int
	for i := 0; i < 18; i++ {
		if r.c.Dark(i/3, r.n-11+i%3) {
			top |= 1 << i
		}
		if r.c.Dark(r.n-11+i%3, i/3) {
			left |= 1 << i
		}
	}
	if top != want || left != want {
		r.fail("version information: top-right %018b, bottom-left %018b, want %018b", top, left, want)
	}
}

// dataBits reads every non-function module in the zigzag order, unmasked with mask.
func (r *reader) dataBits(mask int) []bool {
	var out []bool
	upward := true
	for right := r.n - 1; right > 0; right -= 2 {
		if right == 6 {
			right = 5
		}
		for step := 0; step < r.n; step++ {
			row := step
			if upward {
				row = r.n - 1 - step
			}
			for _, col := range []int{right, right - 1} {
				if r.isFunction(row, col) {
					continue
				}
				bit := r.c.Dark(row, col)
				if maskCondition(mask, row, col) {
					bit = !bit
				}
				out = append(out, bit)
			}
		}
		upward = !upward
	}
	return out
}

// maskCondition is written from the standard's text, separately from the encoder's switch.
func maskCondition(mask, i, j int) bool {
	switch mask {
	case 0:
		return (i+j)&1 == 0
	case 1:
		return i&1 == 0
	case 2:
		return j%3 == 0
	case 3:
		return (i+j)%3 == 0
	case 4:
		return (i/2+j/3)&1 == 0
	case 5:
		return (i*j)&1+(i*j)%3 == 0
	case 6:
		return ((i*j)&1+(i*j)%3)&1 == 0
	}
	return (((i+j)&1)+(i*j)%3)&1 == 0
}

func bitsToBytes(bits []bool) []byte {
	out := make([]byte, len(bits)/8)
	for i, b := range bits[:len(out)*8] {
		if b {
			out[i/8] |= 0x80 >> (i % 8)
		}
	}
	return out
}

// checkCodewords splits the stream into blocks, checks the syndromes of each, and returns the data codewords in order.
func (r *reader) checkCodewords(stream []byte, level Level) []byte {
	r.t.Helper()
	spec := publishedBlocks[r.version][level]
	ec, count, per := spec[0], spec[1], spec[2]
	if len(stream) != count*(per+ec) {
		r.fail("%d codewords, want %d", len(stream), count*(per+ec))
		return nil
	}
	blocks := make([][]byte, count)
	for i := 0; i < per; i++ {
		for b := 0; b < count; b++ {
			blocks[b] = append(blocks[b], stream[i*count+b])
		}
	}
	for i := 0; i < ec; i++ {
		for b := 0; b < count; b++ {
			blocks[b] = append(blocks[b], stream[per*count+i*count+b])
		}
	}
	var data []byte
	for b, block := range blocks {
		for j := 0; j < ec; j++ {
			var s byte
			x := alphaPow(j)
			for _, cw := range block {
				s = slowMul(s, x) ^ cw
			}
			if s != 0 {
				r.fail("block %d has syndrome %d at alpha^%d (not a Reed-Solomon codeword)", b, s, j)
				break
			}
		}
		data = append(data, block[:per]...)
	}
	return data
}

// checkStream parses mode, length, data, terminator and padding.
func (r *reader) checkStream(data []byte, want []byte) {
	r.t.Helper()
	pos := 0
	take := func(n int) int {
		v := 0
		for i := 0; i < n; i++ {
			v = v<<1 | int(data[(pos+i)/8]>>(7-(pos+i)%8)&1)
		}
		pos += n
		return v
	}
	if mode := take(4); mode != 0b0100 {
		r.fail("mode indicator %04b, want 0100 (byte mode)", mode)
		return
	}
	n := take(8)
	if n != len(want) {
		r.fail("length %d, want %d", n, len(want))
		return
	}
	got := make([]byte, n)
	for i := range got {
		got[i] = byte(take(8))
	}
	if string(got) != string(want) {
		r.fail("data %q, want %q", got, want)
	}
	total := len(data) * 8
	term := min(4, total-pos)
	if take(term) != 0 {
		r.fail("terminator is not zero")
	}
	for pos%8 != 0 {
		if take(1) != 0 {
			r.fail("bit padding is not zero")
		}
	}
	for pad := byte(0xEC); pos < total; pad ^= 0xEC ^ 0x11 {
		if b := byte(take(8)); b != pad {
			r.fail("pad byte %#x at bit %d, want %#x", b, pos-8, pad)
			return
		}
	}
}

// scorePenalty is a second implementation of the four rules, working on strings of 0 and 1.
func scorePenalty(rows []string) int {
	n := len(rows)
	cols := make([]string, n)
	for c := 0; c < n; c++ {
		var b strings.Builder
		for r := 0; r < n; r++ {
			b.WriteByte(rows[r][c])
		}
		cols[c] = b.String()
	}
	score := 0
	for _, line := range append(append([]string{}, rows...), cols...) {
		for i := 0; i < n; {
			j := i
			for j < n && line[j] == line[i] {
				j++
			}
			if j-i >= 5 {
				score += 3 + (j - i - 5)
			}
			i = j
		}
		for _, p := range []string{"10111010000", "00001011101"} {
			for i := 0; i+len(p) <= n; i++ {
				if line[i:i+len(p)] == p {
					score += 40
				}
			}
		}
	}
	dark := 0
	for r := 0; r+1 < n; r++ {
		for c := 0; c+1 < n; c++ {
			if rows[r][c] == rows[r][c+1] && rows[r][c] == rows[r+1][c] && rows[r][c] == rows[r+1][c+1] {
				score += 3
			}
		}
	}
	for _, line := range rows {
		dark += strings.Count(line, "1")
	}
	pct := dark * 100 / (n * n)
	dev := pct - 50
	if dev < 0 {
		dev = -dev
	}
	return score + 10*(dev/5)
}

// checkMaskChoice rebuilds the symbol under each of the eight masks from the unmasked data and checks the Code's mask is the
// first one with the lowest score.
func (r *reader) checkMaskChoice(level Level) {
	r.t.Helper()
	first, second := r.formatCells()
	scores := make([]int, 8)
	for m := 0; m < 8; m++ {
		rows := make([]string, r.n)
		fmtBits := publishedFormat[level][m]
		special := map[[2]int]bool{}
		for i, p := range first {
			special[p] = fmtBits>>(14-i)&1 == 1
		}
		for i, p := range second {
			special[p] = fmtBits>>(14-i)&1 == 1
		}
		for row := 0; row < r.n; row++ {
			var b strings.Builder
			for col := 0; col < r.n; col++ {
				dark := r.c.Dark(row, col)
				if v, ok := special[[2]int{row, col}]; ok {
					dark = v
				} else if !r.isFunction(row, col) {
					if maskCondition(r.c.Mask, row, col) {
						dark = !dark
					}
					if maskCondition(m, row, col) {
						dark = !dark
					}
				}
				b.WriteByte(byte('0' + b2i(dark)))
			}
			rows[row] = b.String()
		}
		scores[m] = scorePenalty(rows)
	}
	best := 0
	for m := range scores {
		if scores[m] < scores[best] {
			best = m
		}
	}
	if r.c.Mask != best {
		r.fail("mask %d chosen, but scores are %v (lowest is mask %d)", r.c.Mask, scores, best)
	}
}

// verify checks a symbol against the input it was made from.
func verify(t *testing.T, c *Code, input []byte) {
	t.Helper()
	r := &reader{t: t, c: c, n: c.Size()}
	if r.n < 21 || (r.n-17)%4 != 0 {
		t.Fatalf("size %d is not a QR symbol size", r.n)
	}
	r.version = (r.n - 17) / 4
	if r.version != c.Version || r.version > MaxVersion {
		t.Fatalf("size %d is version %d, Code says %d", r.n, r.version, c.Version)
	}
	r.checkFunctionPatterns()
	level, mask := r.checkFormat()
	r.checkVersionInfo()
	bits := r.dataBits(mask)
	spec := publishedBlocks[r.version][level]
	codewords := spec[1] * (spec[0] + spec[2])
	if len(bits) != publishedDataModules[r.version] {
		t.Fatalf("%d data modules, want %d", len(bits), publishedDataModules[r.version])
	}
	if remainder := len(bits) - codewords*8; remainder != map[int]int{1: 0, 2: 7, 3: 7, 4: 7, 5: 7, 6: 7, 7: 0}[r.version] {
		t.Errorf("%d remainder bits in version %d", remainder, r.version)
	}
	for _, b := range bits[codewords*8:] {
		if b {
			t.Errorf("a remainder bit is dark after unmasking")
		}
	}
	data := r.checkCodewords(bitsToBytes(bits[:codewords*8]), level)
	if data != nil {
		r.checkStream(data, input)
	}
	r.checkMaskChoice(level)
}

func TestEveryLengthVerifiesAtBothLevels(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	for _, l := range []Level{L, M} {
		for n := 1; n <= Capacity(l); n++ {
			input := make([]byte, n)
			switch n % 3 {
			case 0:
				rng.Read(input)
			case 1:
				for i := range input {
					input[i] = "open-net://add?server=play.example.org&port=36100"[i%48]
				}
			}
			c, err := Encode(input, l)
			if err != nil {
				t.Fatalf("%d bytes at %s: %v", n, l, err)
			}
			verify(t, c, input)
			if t.Failed() {
				t.Fatalf("stopping after the first failing symbol: %d bytes at %s (version %d, mask %d)", n, l, c.Version, c.Mask)
			}
		}
	}
}

func TestInviteLinksVerify(t *testing.T) {
	for _, link := range []string{
		"open-net://add?server=play.example.org&port=36100",
		"open-net://add?server=192.0.2.10&port=36100&name=Friends",
		"open-net://add?server=2001%3Adb8%3A%3A1&port=36100&name=Caf%C3%A9+night",
		"open-net://add?server=a-very-long-host-name-for-a-friends-server.games.example.org&port=65535&name=Weekend+matches",
	} {
		for _, l := range []Level{L, M} {
			c, err := Encode([]byte(link), l)
			if err != nil {
				t.Fatalf("%q at %s: %v", link, l, err)
			}
			verify(t, c, []byte(link))
		}
	}
}

func TestAllByteValuesAndRepeatedPatternsVerify(t *testing.T) {
	all := make([]byte, 100)
	for i := range all {
		all[i] = byte(i * 5)
	}
	for name, input := range map[string][]byte{
		"zeros":     make([]byte, 60),
		"ones":      []byte(strings.Repeat("\xff", 60)),
		"all bytes": all,
		"one byte":  {0},
		"ascii":     []byte(strings.Repeat("0123456789", 12)),
	} {
		for _, l := range []Level{L, M} {
			c, err := Encode(input, l)
			if err != nil {
				t.Fatalf("%s at %s: %v", name, l, err)
			}
			verify(t, c, input)
		}
	}
}

func TestEncodeIsDeterministic(t *testing.T) {
	a, _ := Encode([]byte("open-net://add?server=play.example.org&port=36100"), M)
	b, _ := Encode([]byte("open-net://add?server=play.example.org&port=36100"), M)
	if a.SVG("x") != b.SVG("x") || a.Text() != b.Text() {
		t.Error("two encodings of the same input differ")
	}
}

// parseSVG reads the path the encoder writes back into a matrix, written independently of SVG.
func parseSVG(t *testing.T, svg string, size int) [][]bool {
	t.Helper()
	if QuietZone != 4 {
		t.Fatalf("QuietZone = %d; the standard asks for 4 modules", QuietZone)
	}
	total := size + 8 // four light modules on every side
	if !strings.HasPrefix(svg, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 `+strconv.Itoa(total)+" "+strconv.Itoa(total)+`"`) || !strings.HasSuffix(svg, `"/></svg>`) {
		t.Fatalf("unexpected SVG frame: %.120s", svg)
	}
	if strings.Contains(svg, "<script") || strings.Contains(svg, "href") || strings.Contains(svg, "<image") {
		t.Fatal("the SVG has script or a reference")
	}
	i := strings.Index(svg, ` d="`)
	d := svg[i+4 : strings.LastIndex(svg, `"/></svg>`)]
	m := make([][]bool, size)
	for r := range m {
		m[r] = make([]bool, size)
	}
	for _, seg := range strings.Split(d, "z") {
		if seg == "" {
			continue
		}
		var x, y, w, w2 int
		if _, err := readSegment(seg, &x, &y, &w, &w2); err != nil || w != w2 {
			t.Fatalf("bad path segment %q: %v", seg, err)
		}
		x, y = x-4, y-4
		for k := 0; k < w; k++ {
			if m[y][x+k] {
				t.Fatalf("module (%d,%d) drawn twice", y, x+k)
			}
			m[y][x+k] = true
		}
	}
	return m
}

// readSegment reads "M<x> <y>h<w>v1h-<w>".
func readSegment(seg string, x, y, w, w2 *int) (int, error) {
	rest := strings.TrimPrefix(seg, "M")
	f := strings.FieldsFunc(rest, func(r rune) bool { return r == ' ' || r == 'h' || r == 'v' })
	if len(f) != 5 || f[3] != "1" || !strings.HasPrefix(f[4], "-") {
		return 0, strconv.ErrSyntax
	}
	vals := []*int{x, y, w}
	for i, p := range vals {
		v, err := strconv.Atoi(f[i])
		if err != nil {
			return 0, err
		}
		*p = v
	}
	v, err := strconv.Atoi(f[4][1:])
	*w2 = v
	return 5, err
}

func TestSVGAndTextDrawTheSameModules(t *testing.T) {
	for _, l := range []Level{L, M} {
		for _, n := range []int{5, 40, 100, Capacity(l)} {
			input := []byte(strings.Repeat("open-net ", 20)[:n])
			c, err := Encode(input, l)
			if err != nil {
				t.Fatal(err)
			}
			m := parseSVG(t, c.SVG("Invite"), c.Size())
			for r := 0; r < c.Size(); r++ {
				for col := 0; col < c.Size(); col++ {
					if m[r][col] != c.Dark(r, col) {
						t.Fatalf("SVG module (%d,%d) = %v, Code says %v", r, col, m[r][col], c.Dark(r, col))
					}
				}
			}
			// Text: strip the colour codes, read two module rows per line.
			lines := strings.Split(strings.TrimSuffix(c.Text(), "\n"), "\n")
			wantLines := (c.Size() + 2*QuietZone + 1) / 2
			if len(lines) != wantLines {
				t.Fatalf("%d text lines, want %d", len(lines), wantLines)
			}
			for li, line := range lines {
				if !strings.HasPrefix(line, "\x1b[30;47m") || !strings.HasSuffix(line, "\x1b[0m") {
					t.Fatalf("line %d lacks the colour codes", li)
				}
				cells := []rune(strings.TrimSuffix(strings.TrimPrefix(line, "\x1b[30;47m"), "\x1b[0m"))
				if len(cells) != c.Size()+2*QuietZone {
					t.Fatalf("line %d has %d cells, want %d", li, len(cells), c.Size()+2*QuietZone)
				}
				for ci, cell := range cells {
					top, bottom := false, false
					switch cell {
					case '█':
						top, bottom = true, true
					case '▀':
						top = true
					case '▄':
						bottom = true
					case ' ':
					default:
						t.Fatalf("unexpected character %q", cell)
					}
					row, col := li*2-QuietZone, ci-QuietZone
					if c.Dark(row, col) != top || c.Dark(row+1, col) != bottom {
						t.Fatalf("text cell (%d,%d) = %v/%v, Code says %v/%v", li, ci, top, bottom, c.Dark(row, col), c.Dark(row+1, col))
					}
				}
			}
		}
	}
}

func TestSVGLabelIsPlainText(t *testing.T) {
	c, _ := Encode([]byte("x"), L)
	for _, bad := range []string{"", `a"><script>`, "a&b", "a<b", "a\nb"} {
		if s := c.SVG(bad); !strings.Contains(s, `aria-label="QR code"`) || strings.Contains(s, "<script") {
			t.Errorf("label %q leaked into the SVG", bad)
		}
	}
	if s := c.SVG("Invite link"); !strings.Contains(s, `aria-label="Invite link"`) {
		t.Error("a plain label was not kept")
	}
}
