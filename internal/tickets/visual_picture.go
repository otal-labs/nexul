package tickets

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"slices"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// maxVisualPixels bounds what a picture decodes to, 32 MiB, since a small file can claim any size.
const maxVisualPixels = 8 << 20

// visualTurn lets one picture be decoded at a time.
var visualTurn = make(chan struct{}, 1)

// shownChunks are the parts of a PNG that Go decodes. A browser also reads animation frames, colour profiles and the like, so
// a picture is stored without them: what is compared is what is shown.
var shownChunks = []string{"IHDR", "PLTE", "tRNS", "IDAT", "IEND"}

const pngSignature = "\x89PNG\r\n\x1a\n"

// stillOnly drops every other chunk, and whatever follows the end.
func stillOnly(data []byte) ([]byte, error) {
	rest, ok := bytes.CutPrefix(data, []byte(pngSignature))
	if !ok {
		return nil, errNotPNG
	}
	out := []byte(pngSignature)
	for len(rest) >= 12 {
		// A chunk is its body's length, a four-letter name, the body and a checksum.
		size := uint64(binary.BigEndian.Uint32(rest)) + 12
		if size > uint64(len(rest)) {
			return nil, errDamagedPNG
		}
		name := string(rest[4:8])
		if slices.Contains(shownChunks, name) {
			out = append(out, rest[:size]...)
		}
		if name == "IEND" {
			return out, nil
		}
		rest = rest[size:]
	}
	return nil, errDamagedPNG
}

var (
	errNotPNG     = fmt.Errorf("%w: the picture is not a PNG", apperrs.ErrInvalid)
	errDamagedPNG = fmt.Errorf("%w: the PNG is damaged", apperrs.ErrInvalid)
)

// readPicture decodes a stranger's PNG once its header says it is small enough to hold, and returns the file to store: the
// one it decoded, with nothing in it that a browser would show differently.
func readPicture(data []byte) (*image.RGBA, []byte, error) {
	if len(data) > MaxVisualPicture {
		return nil, nil, fmt.Errorf("%w: a picture is at most %d MiB", apperrs.ErrInvalid, MaxVisualPicture>>20)
	}
	data, err := stillOnly(data)
	if err != nil {
		return nil, nil, err
	}
	head, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, nil, errNotPNG
	}
	if head.Width <= 0 || head.Height <= 0 || head.Width > maxVisualPixels/head.Height {
		return nil, nil, fmt.Errorf("%w: the picture is %d by %d; at most %d million pixels are compared, so picture the window, not the whole page, or at a lower screen density", apperrs.ErrInvalid, head.Width, head.Height, maxVisualPixels/1_000_000)
	}
	switch head.ColorModel {
	case color.RGBA64Model, color.NRGBA64Model, color.Gray16Model:
		return nil, nil, fmt.Errorf("%w: the picture has 16 bits per channel; save it with 8, as a browser does", apperrs.ErrInvalid)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, nil, errDamagedPNG
	}
	if rgba, ok := img.(*image.RGBA); ok {
		return rgba, data, nil
	}
	out := image.NewRGBA(img.Bounds())
	draw.Draw(out, out.Bounds(), img, img.Bounds().Min, draw.Src)
	return out, data, nil
}

// pixelHash is the same for two files that show the same picture, however each was compressed.
func pixelHash(img *image.RGBA) string {
	h := sha256.New()
	size := binary.BigEndian.AppendUint64(nil, uint64(img.Rect.Dx())) //nolint:gosec // a decoded picture's side is positive and small
	h.Write(size)
	h.Write(img.Pix)
	return hex.EncodeToString(h.Sum(nil))
}

// changedPixels counts the pixels that differ; one only the larger picture has counts too.
func changedPixels(a, b *image.RGBA) int {
	as, bs := a.Rect.Size(), b.Rect.Size()
	w, h := min(as.X, bs.X), min(as.Y, bs.Y)
	changed := max(as.X, bs.X)*max(as.Y, bs.Y) - w*h
	for y := range h {
		ra, rb := a.Pix[y*a.Stride:][:w*4], b.Pix[y*b.Stride:][:w*4]
		if bytes.Equal(ra, rb) {
			continue
		}
		for x := 0; x < len(ra); x += 4 {
			if !bytes.Equal(ra[x:x+4], rb[x:x+4]) {
				changed++
			}
		}
	}
	return changed
}
