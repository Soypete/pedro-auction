// Package qr makes small QR codes: up to 106 bytes, in byte mode, at error
// correction level L. Versions 1 to 5 at that level hold a single block, which
// keeps the encoder short.
package qr

import (
	"errors"
	"strings"
)

// Code is a finished QR code. Code[y][x] is true for a dark module.
type Code [][]bool

// sizes lists the data and error correction codewords of versions 1 to 5 at L.
var sizes = []struct{ data, ec int }{{19, 7}, {34, 10}, {55, 15}, {80, 20}, {108, 26}}

// ErrTooLong means the text does not fit in the largest version supported.
var ErrTooLong = errors.New("qr: text is longer than 106 bytes")

// Encode returns the smallest QR code for text.
func Encode(text string) (Code, error) {
	for i, size := range sizes {
		if len(text)+2 <= size.data { // 4 bits mode, 8 bits length, 4 bits end
			data := dataCodewords(text, size.data)
			return build(i+1, append(data, errorCorrection(data, size.ec)...)), nil
		}
	}
	return nil, ErrTooLong
}

func dataCodewords(text string, size int) []byte {
	out := make([]byte, 0, size)
	carry := byte(0b0100) // byte mode; every later byte straddles two codewords
	for _, b := range append([]byte{byte(len(text))}, text...) {
		out = append(out, carry<<4|b>>4)
		carry = b & 15
	}
	out = append(out, carry<<4)
	for pad := byte(0xEC); len(out) < size; pad ^= 0xEC ^ 0x11 {
		out = append(out, pad)
	}
	return out
}

// errorCorrection returns the n Reed-Solomon codewords for data.
func errorCorrection(data []byte, n int) []byte {
	// The generator is the product of (x - 2^i), without its leading 1.
	gen := make([]byte, n)
	gen[n-1] = 1
	root := byte(1)
	for range n {
		for j := range gen {
			gen[j] = multiply(gen[j], root)
			if j+1 < n {
				gen[j] ^= gen[j+1]
			}
		}
		root = multiply(root, 2)
	}
	rem := make([]byte, n)
	for _, b := range data {
		factor := b ^ rem[0]
		copy(rem, rem[1:])
		rem[n-1] = 0
		for j := range rem {
			rem[j] ^= multiply(gen[j], factor)
		}
	}
	return rem
}

// multiply is the product in GF(256) modulo x^8+x^4+x^3+x^2+1.
func multiply(a, b byte) byte {
	var p byte
	for ; b > 0; b >>= 1 {
		if b&1 == 1 {
			p ^= a
		}
		high := a >> 7
		a = a<<1 ^ high*0x1D
	}
	return p
}

// build draws the code with each of the 8 masks and keeps the best one.
func build(version int, codewords []byte) Code {
	var best Code
	lowest := 0
	for mask := range 8 {
		c := draw(version, codewords, mask)
		if p := penalty(c); best == nil || p < lowest {
			best, lowest = c, p
		}
	}
	return best
}

func newGrid(n int) Code {
	c := make(Code, n)
	for y := range c {
		c[y] = make([]bool, n)
	}
	return c
}

func draw(version int, codewords []byte, mask int) Code {
	n := 17 + 4*version
	c, fixed := newGrid(n), newGrid(n)
	set := func(x, y int, dark bool) { c[y][x], fixed[y][x] = dark, true }

	for i := range n { // timing
		set(i, 6, i%2 == 0)
		set(6, i, i%2 == 0)
	}
	square := func(cx, cy, reach int, light int) { // rings around a dark centre
		for dy := -reach; dy <= reach; dy++ {
			for dx := -reach; dx <= reach; dx++ {
				if x, y := cx+dx, cy+dy; x >= 0 && x < n && y >= 0 && y < n {
					ring := max(dx, -dx, dy, -dy)
					set(x, y, ring != light && ring != 4)
				}
			}
		}
	}
	square(3, 3, 4, 2)
	square(n-4, 3, 4, 2)
	square(3, n-4, 4, 2)
	if version > 1 {
		square(n-7, n-7, 2, 1)
	}
	drawFormat(set, n, mask)

	// The codewords snake up and down in pairs of columns from the right.
	bit := 0
	for right := n - 1; right > 0; right -= 2 {
		if right == 6 {
			right-- // the timing column is not part of any pair
		}
		for i := range n {
			y := i
			if (right+1)&2 == 0 {
				y = n - 1 - i
			}
			for _, x := range []int{right, right - 1} {
				if fixed[y][x] {
					continue
				}
				dark := bit < 8*len(codewords) && codewords[bit/8]>>(7-bit%8)&1 == 1
				bit++
				c[y][x] = dark != masked(mask, x, y)
			}
		}
	}
	return c
}

// formatBits is level L and the mask number with their check bits.
func formatBits(mask int) int {
	data := 0b01<<3 | mask
	rem := data << 10
	for i := 14; i >= 10; i-- {
		if rem>>i&1 == 1 {
			rem ^= 0x537 << (i - 10)
		}
	}
	return (data<<10 | rem) ^ 0x5412
}

func drawFormat(set func(x, y int, dark bool), n, mask int) {
	bits := formatBits(mask)
	at := func(i int) bool { return bits>>i&1 == 1 }
	for i := range 15 {
		// One copy bends around the top left corner, skipping the timing lines.
		switch {
		case i < 6:
			set(8, i, at(i))
		case i < 8:
			set(8, i+1, at(i))
		case i == 8:
			set(7, 8, at(i))
		default:
			set(14-i, 8, at(i))
		}
		// The other is split between the other two corners.
		if i < 8 {
			set(n-1-i, 8, at(i))
		} else {
			set(8, n-15+i, at(i))
		}
	}
	set(8, n-8, true)
}

func masked(mask, x, y int) bool {
	switch mask {
	case 0:
		return (x+y)%2 == 0
	case 1:
		return y%2 == 0
	case 2:
		return x%3 == 0
	case 3:
		return (x+y)%3 == 0
	case 4:
		return (x/3+y/2)%2 == 0
	case 5:
		return x*y%2+x*y%3 == 0
	case 6:
		return (x*y%2+x*y%3)%2 == 0
	default:
		return ((x+y)%2+x*y%3)%2 == 0
	}
}

// penalty scores how hard a code is to scan, by the four rules of the standard.
func penalty(c Code) int {
	n, score, dark := len(c), 0, 0
	for _, at := range []func(line, i int) bool{
		func(y, x int) bool { return c[y][x] },
		func(x, y int) bool { return c[y][x] },
	} {
		for line := range n {
			run, history := 0, 0
			for i := range n {
				if i > 0 && at(line, i) == at(line, i-1) {
					run++
				} else {
					run = 1
				}
				if run == 5 {
					score += 3
				} else if run > 5 {
					score++
				}
				history = history << 1 & 0x7FF
				if at(line, i) {
					history |= 1
				}
				if i >= 10 && (history == 0b10111010000 || history == 0b00001011101) {
					score += 40
				}
			}
		}
	}
	for y := range n {
		for x := range n {
			if c[y][x] {
				dark++
			}
			if x > 0 && y > 0 && c[y][x] == c[y-1][x] && c[y][x] == c[y][x-1] && c[y][x] == c[y-1][x-1] {
				score += 3
			}
		}
	}
	off := 20*dark - 10*n*n // twentieths away from half dark
	return score + max(off, -off)/(n*n)*10
}

// quiet is the light border a scanner needs.
const quiet = 4

// Terminal draws the code two rows to a line, black on white whatever the
// terminal's own colours are.
func (c Code) Terminal() string {
	dark := func(x, y int) bool {
		return y >= 0 && y < len(c) && x >= 0 && x < len(c) && c[y][x]
	}
	var b strings.Builder
	for y := -quiet; y < len(c)+quiet; y += 2 {
		b.WriteString("\x1b[30;107m")
		for x := -quiet; x < len(c)+quiet; x++ {
			switch top, bottom := dark(x, y), dark(x, y+1); {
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
		b.WriteString("\x1b[0m\n")
	}
	return b.String()
}
