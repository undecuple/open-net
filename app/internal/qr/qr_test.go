package qr

import (
	"errors"
	"strings"
	"testing"
)

// slowMul multiplies in GF(256) bit by bit, without the encoder's tables, so the tests do not share its arithmetic.
func slowMul(a, b byte) byte {
	var p byte
	for ; b > 0; b >>= 1 {
		if b&1 == 1 {
			p ^= a
		}
		hi := a & 0x80
		a <<= 1
		if hi != 0 {
			a ^= 0x1D // the low byte of 0x11D
		}
	}
	return p
}

func alphaPow(n int) byte {
	v := byte(1)
	for i := 0; i < n; i++ {
		v = slowMul(v, 2)
	}
	return v
}

// exponentOf returns k with alpha^k == v.
func exponentOf(t *testing.T, v byte) int {
	t.Helper()
	for k := 0; k < 255; k++ {
		if alphaPow(k) == v {
			return k
		}
	}
	t.Fatalf("%d is not a power of alpha", v)
	return -1
}

func TestFieldTablesMatchBitwiseMultiply(t *testing.T) {
	for a := 0; a < 256; a++ {
		for _, b := range []int{0, 1, 2, 3, 29, 127, 128, 200, 255} {
			if got, want := gfMul(byte(a), byte(b)), slowMul(byte(a), byte(b)); got != want {
				t.Fatalf("gfMul(%d,%d) = %d, bitwise %d", a, b, got, want)
			}
		}
	}
	// Published start of the table: 1, 2, 4, 8, 16, 32, 64, 128, then alpha^8 = 0x1D = 29, then 58, 116, 232, 205, 135.
	for i, want := range []byte{1, 2, 4, 8, 16, 32, 64, 128, 29, 58, 116, 232, 205, 135, 19, 38} {
		if expTable[i] != want {
			t.Errorf("alpha^%d = %d, want %d", i, expTable[i], want)
		}
	}
	if expTable[255] != 1 || logTable[2] != 1 || logTable[29] != 8 {
		t.Errorf("exp/log table: alpha^255 = %d, log 2 = %d, log 29 = %d", expTable[255], logTable[2], logTable[29])
	}
}

// Published generator polynomials of the QR standard, written as the exponents of alpha of each coefficient from the highest
// power down (the first is alpha^0 = 1).
func TestGeneratorPolynomialsMatchPublishedValues(t *testing.T) {
	for _, c := range []struct {
		n    int
		exps []int
	}{
		{7, []int{0, 87, 229, 146, 149, 238, 102, 21}},
		{10, []int{0, 251, 67, 46, 61, 118, 70, 64, 94, 32, 45}},
		{13, []int{0, 74, 152, 176, 100, 86, 100, 106, 104, 130, 218, 206, 140, 78}},
	} {
		g := generator(c.n)
		if len(g) != len(c.exps) {
			t.Fatalf("generator(%d) has %d coefficients, want %d", c.n, len(g), len(c.exps))
		}
		for i, coef := range g {
			if got := exponentOf(t, coef); got != c.exps[i] {
				t.Errorf("generator(%d)[%d] = alpha^%d, want alpha^%d", c.n, i, got, c.exps[i])
			}
		}
		// Independent property: the polynomial is zero at alpha^0 ... alpha^(n-1).
		for j := 0; j < c.n; j++ {
			var s byte
			for _, coef := range g {
				s = slowMul(s, alphaPow(j)) ^ coef
			}
			if s != 0 {
				t.Errorf("generator(%d) at alpha^%d = %d, want 0", c.n, j, s)
			}
		}
	}
}

// The data codewords and error correction codewords of the well-known "HELLO WORLD" 1-M example of the QR standard.
func TestReedSolomonPublishedExample(t *testing.T) {
	data := []byte{32, 91, 11, 120, 209, 114, 220, 77, 67, 64, 236, 17, 236, 17, 236, 17}
	want := []byte{196, 35, 39, 119, 235, 215, 231, 226, 93, 23}
	got := remainder(data, 10)
	if string(got) != string(want) {
		t.Errorf("remainder = %v, want %v", got, want)
	}
}

// Published format information strings (15 bits, after the 0x5412 mask) for each level and mask pattern 0 to 7.
func TestFormatInfoMatchesPublishedTable(t *testing.T) {
	table := map[Level][8]string{
		L: {"111011111000100", "111001011110011", "111110110101010", "111100010011101", "110011000101111", "110001100011000", "110110001000001", "110100101110110"},
		M: {"101010000010010", "101000100100101", "101111001111100", "101101101001011", "100010111111001", "100000011001110", "100111110010111", "100101010100000"},
	}
	for l, row := range table {
		for mask, want := range row {
			got := formatInfo(l, mask)
			if s := bits(got, 15); s != want {
				t.Errorf("formatInfo(%s, %d) = %s, want %s", l, mask, s, want)
			}
		}
	}
}

func TestVersionInfoMatchesPublishedValues(t *testing.T) {
	// Version 7 is 000111110010010100 (0x07C94) and version 8 is 001000010110111100 (0x085BC).
	if got := versionInfo(7); got != 0x07C94 {
		t.Errorf("versionInfo(7) = %#x, want 0x07C94", got)
	}
	if got := versionInfo(8); got != 0x085BC {
		t.Errorf("versionInfo(8) = %#x, want 0x085BC", got)
	}
}

func bits(v, n int) string {
	var b strings.Builder
	for i := n - 1; i >= 0; i-- {
		b.WriteByte(byte('0' + v>>i&1))
	}
	return b.String()
}

// Published capacities in byte mode, versions 1 to 7, at L and M.
var publishedCapacity = [MaxVersion][2]int{{17, 14}, {32, 26}, {53, 42}, {78, 62}, {106, 84}, {134, 106}, {154, 122}}

func TestCapacitiesMatchPublishedTable(t *testing.T) {
	for v := 1; v <= MaxVersion; v++ {
		for _, l := range []Level{L, M} {
			if got, want := byteCapacity(v, l), publishedCapacity[v-1][l]; got != want {
				t.Errorf("byteCapacity(%d, %s) = %d, want %d", v, l, got, want)
			}
		}
	}
	if Capacity(L) != 154 || Capacity(M) != 122 {
		t.Errorf("Capacity = %d, %d; want 154, 122", Capacity(L), Capacity(M))
	}
}

func TestEncodeChoosesSmallestVersionAndRefusesTooLong(t *testing.T) {
	for v := 1; v <= MaxVersion; v++ {
		for _, l := range []Level{L, M} {
			n := publishedCapacity[v-1][l]
			c, err := Encode([]byte(strings.Repeat("a", n)), l)
			if err != nil || c.Version != v || c.Size() != 4*v+17 {
				t.Errorf("%d bytes at %s: version %v, size %v, err %v; want version %d", n, l, c, c, err, v)
			}
			if v < MaxVersion {
				if c, err := Encode([]byte(strings.Repeat("a", n+1)), l); err != nil || c.Version != v+1 {
					t.Errorf("%d bytes at %s: want version %d, got %v, %v", n+1, l, v+1, c, err)
				}
			}
		}
	}
	for _, l := range []Level{L, M} {
		c, err := Encode(make([]byte, Capacity(l)+1), l)
		if c != nil || !errors.Is(err, ErrTooLong) || !strings.Contains(err.Error(), "at most") {
			t.Errorf("too long at %s: %v, %v", l, c, err)
		}
	}
	if c, err := Encode(nil, M); c != nil || err == nil {
		t.Errorf("empty input: %v, %v", c, err)
	}
	if c, err := Encode([]byte("x"), Level(9)); c != nil || err == nil {
		t.Errorf("unknown level: %v, %v", c, err)
	}
}

// Penalty scores worked out by hand. An all-light 21 by 21 symbol: every row and column is one run of 21 (3+16 = 19 each, 42
// lines = 798), 400 uniform 2 by 2 blocks (1200), no finder-like pattern, and 0 percent dark is 50 away (10 steps = 100).
func TestPenaltyHandWorkedExamples(t *testing.T) {
	square := func(n int, dark func(r, c int) bool) [][]bool {
		m := make([][]bool, n)
		for r := range m {
			m[r] = make([]bool, n)
			for c := range m[r] {
				m[r][c] = dark(r, c)
			}
		}
		return m
	}
	blank := square(21, func(r, c int) bool { return false })
	if got := penaltyRuns(blank); got != 798 {
		t.Errorf("runs of blank = %d, want 798", got)
	}
	if got := penaltyBlocks(blank); got != 1200 {
		t.Errorf("blocks of blank = %d, want 1200", got)
	}
	if got := penaltyFinderLike(blank); got != 0 {
		t.Errorf("finder-like of blank = %d, want 0", got)
	}
	if got := penaltyBalance(blank); got != 100 {
		t.Errorf("balance of blank = %d, want 100", got)
	}
	if got := penalty(blank); got != 2098 {
		t.Errorf("penalty of blank = %d, want 2098", got)
	}
	checker := square(21, func(r, c int) bool { return (r+c)%2 == 0 })
	if got := penalty(checker); got != 0 {
		t.Errorf("penalty of checkerboard = %d, want 0 (221 of 441 dark is within 5 percent of half)", got)
	}
	// An 11 by 11 light square with one row reading 10111010000: runs 90 (nine other rows... ten rows of 9) + columns 84 =
	// 174, 2 by 2 blocks 86*3 = 258, one finder-like row 40, 5 of 121 dark is 45 steps of one percent = 9 steps of five = 90.
	one := square(11, func(r, c int) bool { return r == 5 && "10111010000"[c] == '1' })
	for name, c := range map[string][2]int{
		"runs":        {penaltyRuns(one), 174},
		"blocks":      {penaltyBlocks(one), 258},
		"finder-like": {penaltyFinderLike(one), 40},
		"balance":     {penaltyBalance(one), 90},
		"total":       {penalty(one), 562},
	} {
		if c[0] != c[1] {
			t.Errorf("%s of the one-row square = %d, want %d", name, c[0], c[1])
		}
	}
	// The same pattern read down a column and in its mirrored form counts too.
	flip := square(11, func(r, c int) bool { return c == 5 && "00001011101"[r] == '1' })
	if got := penaltyFinderLike(flip); got != 40 {
		t.Errorf("finder-like of the mirrored column = %d, want 40", got)
	}
}

func TestMaskPatternsMatchThePublishedFormulas(t *testing.T) {
	// Rows 0 and 1 of each pattern for 12 columns, worked by hand from the standard's formulas (1 = the module is inverted).
	want := [8]string{"101010101010", "111111111111", "100100100100", "100100100100", "111000111000", "111111111111", "111111111111", "101010101010"}
	for m, row := range want {
		var got strings.Builder
		for c := 0; c < 12; c++ {
			got.WriteByte(byte('0' + b2i(maskFlips(m, 0, c))))
		}
		if got.String() != row {
			t.Errorf("mask %d row 0 = %s, want %s", m, got.String(), row)
		}
	}
	want1 := [8]string{"010101010101", "000000000000", "100100100100", "001001001001", "111000111000", "100000100000", "111000111000", "000111000111"}
	for m, row := range want1 {
		var got strings.Builder
		for c := 0; c < 12; c++ {
			got.WriteByte(byte('0' + b2i(maskFlips(m, 1, c))))
		}
		if got.String() != row {
			t.Errorf("mask %d row 1 = %s, want %s", m, got.String(), row)
		}
	}
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
