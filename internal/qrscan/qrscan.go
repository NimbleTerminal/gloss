// Package qrscan finds and reads the QR codes in a picture, for a reader
// who cannot point a phone at the screen. It uses gozxing, a pure-Go port
// of ZXing, so it works the same natively and in the browser.
//
// What a code says is untrusted: it came from a picture anyone could have
// made. Callers make it safe before writing it to a terminal and never act
// on it unless the reader asks.
package qrscan

import (
	"fmt"
	"image"
	"image/draw"
	"math"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/multi/qrcode"
	xdraw "golang.org/x/image/draw"
)

// Limits on a look, so a large picture costs a bounded time (about a
// second at most) and an odd one a bounded answer.
const (
	// MaxPixels is the most of a picture looked at: a larger one is scaled
	// down to it first. A code a twentieth of a 12 MP picture across is
	// still some 150 pixels wide, which reads.
	MaxPixels = 12_000_000
	// MaxCodes is the most codes answered, in the order found.
	MaxCodes = 16
)

// Code is one QR code found: what it says, and where it is in the picture
// looked at, in that picture's coordinates.
type Code struct {
	Text   string
	Bounds image.Rectangle
}

// Find reads the QR codes in img. None found is no error. A picture is
// looked at as it is, then harder, then with its light and dark swapped,
// for a light code on a dark ground; the first look that finds any
// answers. Codes saying the same thing are answered once.
func Find(img image.Image) (codes []Code, err error) {
	if img == nil || img.Bounds().Empty() {
		return nil, nil
	}
	defer func() {
		// A decoder is a parser of what anyone could draw: it does not get
		// to take the viewer down with it.
		if r := recover(); r != nil {
			codes, err = nil, fmt.Errorf("qrscan: %v", r)
		}
	}()
	gray, scale := grayOf(img)
	source := gozxing.NewLuminanceSourceFromImage(gray)
	hard := map[gozxing.DecodeHintType]any{gozxing.DecodeHintType_TRY_HARDER: true}
	looks := []struct {
		source gozxing.LuminanceSource
		hints  map[gozxing.DecodeHintType]any
	}{
		{source, nil},
		{source, hard},
		{source.Invert(), hard},
	}
	for _, look := range looks {
		bitmap, err := gozxing.NewBinaryBitmap(gozxing.NewHybridBinarizer(look.source))
		if err != nil {
			return nil, err
		}
		results, err := qrcode.NewQRCodeMultiReader().DecodeMultiple(bitmap, look.hints)
		if err != nil || len(results) == 0 {
			continue // gozxing says "none found" as an error.
		}
		return answer(results, img.Bounds().Min, scale), nil
	}
	return nil, nil
}

// grayOf is img as gray on white, scaled to at most MaxPixels, and how many
// of img's pixels one of its pixels is across.
func grayOf(img image.Image) (*image.Gray, float64) {
	b := img.Bounds()
	scale := 1.0
	if n := float64(b.Dx()) * float64(b.Dy()); n > MaxPixels {
		scale = math.Sqrt(n / MaxPixels)
	}
	w := max(1, int(float64(b.Dx())/scale))
	h := max(1, int(float64(b.Dy())/scale))
	gray := image.NewGray(image.Rect(0, 0, w, h))
	draw.Draw(gray, gray.Bounds(), image.White, image.Point{}, draw.Src)
	if scale == 1 {
		draw.Draw(gray, gray.Bounds(), img, b.Min, draw.Over)
	} else {
		xdraw.BiLinear.Scale(gray, gray.Bounds(), img, b, draw.Over, nil)
	}
	return gray, scale
}

// answer turns what gozxing found into codes in img's coordinates, each
// text once and at most MaxCodes of them.
func answer(results []*gozxing.Result, origin image.Point, scale float64) []Code {
	var codes []Code
	seen := map[string]bool{}
	for _, r := range results {
		text := r.GetText()
		if text == "" || seen[text] {
			continue
		}
		seen[text] = true
		codes = append(codes, Code{Text: text, Bounds: boundsOf(r.GetResultPoints(), origin, scale)})
		if len(codes) == MaxCodes {
			break
		}
	}
	return codes
}

// boundsOf is the box around a code's finder points, in img's coordinates.
func boundsOf(points []gozxing.ResultPoint, origin image.Point, scale float64) image.Rectangle {
	if len(points) == 0 {
		return image.Rectangle{}
	}
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for _, p := range points {
		minX, maxX = min(minX, p.GetX()), max(maxX, p.GetX())
		minY, maxY = min(minY, p.GetY()), max(maxY, p.GetY())
	}
	return image.Rect(
		origin.X+int(minX*scale), origin.Y+int(minY*scale),
		origin.X+int(math.Ceil(maxX*scale)), origin.Y+int(math.Ceil(maxY*scale)),
	)
}
