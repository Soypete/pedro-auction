package main

import (
	"encoding/binary"
	"math"
	"math/rand"
	"os"
)

var le = binary.LittleEndian

// readPCM takes a WAV already validated by voice.Cache.Path. Downmix the
// cache's PCM or float samples and interpolate to the bridge's 16 kHz.
func readPCM(path string) ([]float64, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var rate, channels, width int
	var floating bool
	for pos := 12; pos+8 <= len(b); {
		n := int(le.Uint32(b[pos+4:]))
		end := pos + 8 + n
		if end > len(b) {
			break
		}
		data := b[pos+8 : end]
		switch string(b[pos : pos+4]) {
		case "fmt ":
			if n < 16 {
				return nil, os.ErrInvalid
			}
			floating = le.Uint16(data) == 3
			channels = int(le.Uint16(data[2:]))
			rate = int(le.Uint32(data[4:]))
			width = int(le.Uint16(data[14:])) / 8
		case "data":
			stride := width * channels
			if stride == 0 || rate == 0 || n < stride {
				return nil, os.ErrInvalid
			}
			frames := n / stride
			mono := make([]float64, frames)
			for i := range mono {
				for j := range channels {
					p := data[i*stride+j*width:]
					var v float64
					switch {
					case floating:
						v = float64(math.Float32frombits(le.Uint32(p)))
					case width == 1:
						v = float64(int(p[0])-128) / 128
					case width == 2:
						v = float64(int16(le.Uint16(p))) / 32768
					case width == 3:
						v = float64(int32(p[0])<<8|int32(p[1])<<16|int32(p[2])<<24) / (1 << 31)
					case width == 4:
						v = float64(int32(le.Uint32(p))) / (1 << 31)
					}
					mono[i] += v / float64(channels)
				}
			}
			out := make([]float64, frames*16000/rate)
			for i := range out {
				x := float64(i*rate) / 16000
				k := int(x)
				out[i] = mono[k] + (x-float64(k))*(mono[min(k+1, frames-1)]-mono[k])
			}
			return out, nil
		}
		pos = end + n%2
	}
	return nil, os.ErrInvalid
}

// Reuse the same interference at both levels for a paired comparison.
func mix(samples, other []float64, seed int64, level float64) []byte {
	rng := rand.New(rand.NewSource(seed))
	n := len(samples) * 2
	b := make([]byte, 44+n)
	copy(b, "RIFF")
	le.PutUint32(b[4:], uint32(36+n))
	copy(b[8:], "WAVEfmt ")
	le.PutUint32(b[16:], 16)
	le.PutUint16(b[20:], 1)
	le.PutUint16(b[22:], 1)
	le.PutUint32(b[24:], 16000)
	le.PutUint32(b[28:], 32000)
	le.PutUint16(b[32:], 2)
	le.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	le.PutUint32(b[40:], uint32(n))
	for i, v := range samples {
		if level != 0 {
			v += level * (other[i%len(other)] + 0.08*(2*rng.Float64()-1))
		}
		sample := int16(math.Round(max(-32768, min(32767, v*32768))))
		le.PutUint16(b[44+i*2:], uint16(sample))
	}
	return b
}
