package record

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"image"
	"image/png"
	"math/bits"
)

const hashSide = 16

// HashPNG is a 256-bit difference hash: shrink to 17x16 grey cells, then store whether each cell is
// brighter than its right neighbour. Similar screens give hashes that differ in few bits, so a blinking
// cursor doesn't count as a different screen (an exact checksum would).
func HashPNG(data []byte) (string, error) {
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return "", fmt.Errorf("hash screenshot: %w", err)
	}
	var out [hashSide * hashSide / 8]byte
	for y := 0; y < hashSide; y++ {
		left := cell(img, 0, y)
		for x := 0; x < hashSide; x++ {
			right := cell(img, x+1, y)
			if left > right {
				i := y*hashSide + x
				out[i/8] |= 1 << (i % 8)
			}
			left = right
		}
	}
	return hex.EncodeToString(out[:]), nil
}

func cell(img image.Image, cx, cy int) uint64 {
	b := img.Bounds()
	x0, x1 := b.Min.X+cx*b.Dx()/(hashSide+1), b.Min.X+(cx+1)*b.Dx()/(hashSide+1)
	y0, y1 := b.Min.Y+cy*b.Dy()/hashSide, b.Min.Y+(cy+1)*b.Dy()/hashSide
	// The driver sees a downscaled screenshot, so sample evenly and quantise to survive resizing.
	var sum, n uint64
	stepX, stepY := max(1, (x1-x0)/24), max(1, (y1-y0)/24)
	for y := y0; y < y1; y += stepY {
		for x := x0; x < x1; x += stepX {
			r, g, bl, _ := img.At(x, y).RGBA()
			sum += uint64(299*r+587*g+114*bl) / 1000 >> 8
			n++
		}
	}
	if n == 0 {
		return 0
	}
	return sum / n / 4
}

// HashDistance is the fraction of differing bits: 0 is the same screen, about 0.5 is unrelated.
func HashDistance(a, b string) float64 {
	x, errA := hex.DecodeString(a)
	y, errB := hex.DecodeString(b)
	if errA != nil || errB != nil || len(x) != len(y) || len(x) == 0 {
		return 1
	}
	diff := 0
	for i := range x {
		diff += bits.OnesCount8(x[i] ^ y[i])
	}
	return float64(diff) / float64(len(x)*8)
}
