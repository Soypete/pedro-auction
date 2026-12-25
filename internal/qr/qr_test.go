package qr

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"
)

// From the worked example in the QR literature: HELLO WORLD, version 1-M.
func TestErrorCorrectionVector(t *testing.T) {
	data := []byte{32, 91, 11, 120, 209, 114, 220, 77, 67, 64, 236, 17, 236, 17, 236, 17}
	want := []byte{196, 35, 39, 119, 235, 215, 231, 226, 93, 23}
	if got := errorCorrection(data, 10); !bytes.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// The format strings for level L in the standard's table.
func TestFormatVectors(t *testing.T) {
	for mask, want := range []int{
		0b111011111000100, 0b111001011110011, 0b111110110101010, 0b111100010011101,
		0b110011000101111, 0b110001100011000, 0b110110001000001, 0b110100101110110,
	} {
		if got := formatBits(mask); got != want {
			t.Errorf("mask %d: got %015b, want %015b", mask, got, want)
		}
	}
}

// testdata/vN.txt holds a text and its version N code at level L, as made by
// Apple's CoreImage generator. The texts are lower case, because it packs digits
// and capitals in other modes. Every module must match, whichever mask it chose.
func TestAgainstCoreImage(t *testing.T) {
	for version := 1; version <= 5; version++ {
		name := "testdata/v" + string(rune('0'+version)) + ".txt"
		file, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		text, want, _ := strings.Cut(string(file), "\n")
		size := sizes[version-1]
		data := dataCodewords(text, size.data)
		words := append(data, errorCorrection(data, size.ec)...)
		found := false
		for mask := range 8 {
			found = found || picture(draw(version, words, mask)) == want
		}
		if !found {
			t.Errorf("%s: no mask gives the reference code", name)
		}
		c, err := Encode(text)
		if err != nil || len(c) != 17+4*version {
			t.Errorf("%s: Encode gave size %d, %v", name, len(c), err)
		}
	}
}

func picture(c Code) string {
	var b strings.Builder
	for _, row := range c {
		for _, dark := range row {
			if dark {
				b.WriteByte('#')
			} else {
				b.WriteByte('.')
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func TestLengthLimit(t *testing.T) {
	if _, err := Encode(strings.Repeat("x", 106)); err != nil {
		t.Error(err)
	}
	if _, err := Encode(strings.Repeat("x", 107)); !errors.Is(err, ErrTooLong) {
		t.Errorf("err = %v, want ErrTooLong", err)
	}
}

func TestTerminal(t *testing.T) {
	c, err := Encode("candy")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(c.Terminal(), "\n"), "\n")
	if len(lines) != (21+2*quiet+1)/2 {
		t.Errorf("%d lines", len(lines))
	}
	for _, l := range lines {
		l = strings.TrimSuffix(strings.TrimPrefix(l, "\x1b[30;107m"), "\x1b[0m")
		if n := len([]rune(l)); n != 21+2*quiet {
			t.Errorf("line is %d wide: %q", n, l)
		}
	}
}
