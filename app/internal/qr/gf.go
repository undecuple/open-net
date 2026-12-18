package qr

// Arithmetic in GF(256) with the QR polynomial x^8 + x^4 + x^3 + x^2 + 1 (0x11D), and the Reed-Solomon code over it.

var (
	expTable [512]byte
	logTable [256]int
)

func init() {
	x := 1
	for i := 0; i < 255; i++ {
		expTable[i] = byte(x)
		logTable[x] = i
		x <<= 1
		if x >= 256 {
			x ^= 0x11D
		}
	}
	for i := 255; i < 512; i++ {
		expTable[i] = expTable[i-255]
	}
}

// gfMul multiplies two field elements.
func gfMul(a, b byte) byte {
	if a == 0 || b == 0 {
		return 0
	}
	return expTable[logTable[a]+logTable[b]]
}

// generator returns the coefficients of the Reed-Solomon generator polynomial (x-a^0)(x-a^1)...(x-a^(n-1)), highest power
// first. The first coefficient is 1, so the slice has n+1 elements.
func generator(n int) []byte {
	g := []byte{1}
	for i := 0; i < n; i++ {
		next := make([]byte, len(g)+1)
		for j, c := range g {
			next[j] ^= c
			next[j+1] ^= gfMul(c, expTable[i])
		}
		g = next
	}
	return g
}

// remainder returns the n Reed-Solomon error-correction codewords for data: the remainder of data(x)*x^n divided by the
// generator polynomial.
func remainder(data []byte, n int) []byte {
	g := generator(n)
	rem := make([]byte, n)
	for _, b := range data {
		factor := b ^ rem[0]
		copy(rem, rem[1:])
		rem[n-1] = 0
		for i := range rem {
			rem[i] ^= gfMul(g[i+1], factor)
		}
	}
	return rem
}
