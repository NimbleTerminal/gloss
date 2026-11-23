package qrscan

import (
	"image"
	"image/color"
	"image/draw"
	"math/rand"
	"testing"

	xdraw "golang.org/x/image/draw"
	"nimbleterminal.dev/ntqrcode/qrcode"
)

func code(t *testing.T, text string, scale int) image.Image {
	t.Helper()
	c, err := qrcode.Encode(text, qrcode.Options{})
	if err != nil {
		t.Fatal(err)
	}
	img, err := c.Image(scale)
	if err != nil {
		t.Fatal(err)
	}
	return img
}

// scene is a noisy w×h picture, as a photo or a screenshot is behind a code.
func scene(w, h int) *image.RGBA {
	r := rand.New(rand.NewSource(1))
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{uint8(x/7 + r.Intn(40)), uint8(y/5 + r.Intn(40)), 120, 255})
		}
	}
	return img
}

func place(dst draw.Image, src image.Image, at image.Point, edge int) {
	xdraw.BiLinear.Scale(dst, image.Rect(at.X, at.Y, at.X+edge, at.Y+edge), src, src.Bounds(), draw.Over, nil)
}

func texts(codes []Code) map[string]bool {
	m := map[string]bool{}
	for _, c := range codes {
		m[c.Text] = true
	}
	return m
}

func TestFindsACodeByItself(t *testing.T) {
	codes, err := Find(code(t, "https://example.com/a?b=1", 8))
	if err != nil {
		t.Fatal(err)
	}
	if len(codes) != 1 || codes[0].Text != "https://example.com/a?b=1" {
		t.Fatalf("codes = %+v", codes)
	}
}

func TestFindsEveryCodeInABusyPicture(t *testing.T) {
	img := scene(1600, 1200)
	place(img, code(t, "first", 8), image.Pt(900, 500), 300)
	place(img, code(t, "second", 8), image.Pt(100, 100), 200)
	codes, err := Find(img)
	if err != nil {
		t.Fatal(err)
	}
	if got := texts(codes); len(got) != 2 || !got["first"] || !got["second"] {
		t.Fatalf("codes = %+v", codes)
	}
	for _, c := range codes {
		want := image.Rect(900, 500, 1200, 800)
		if c.Text == "second" {
			want = image.Rect(100, 100, 300, 300)
		}
		if !c.Bounds.Overlaps(want) {
			t.Errorf("%s at %v, want within %v", c.Text, c.Bounds, want)
		}
	}
}

func TestScalesALargePictureDown(t *testing.T) {
	img := scene(4800, 3200) // 15.4 MP: looked at as 12.
	place(img, code(t, "large", 8), image.Pt(3000, 2000), 600)
	codes, err := Find(img)
	if err != nil {
		t.Fatal(err)
	}
	if len(codes) != 1 || codes[0].Text != "large" {
		t.Fatalf("codes = %+v", codes)
	}
	if !codes[0].Bounds.Overlaps(image.Rect(3000, 2000, 3600, 2600)) {
		t.Errorf("bounds %v are not where the code is", codes[0].Bounds)
	}
}

func TestFindsALightCodeOnDark(t *testing.T) {
	src := code(t, "inverted", 8)
	b := src.Bounds()
	img := image.NewRGBA(b)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, _ := src.At(x, y).RGBA()
			img.Set(x, y, color.RGBA{255 - uint8(r>>8), 255 - uint8(g>>8), 255 - uint8(bl>>8), 255})
		}
	}
	codes, err := Find(img)
	if err != nil {
		t.Fatal(err)
	}
	if len(codes) != 1 || codes[0].Text != "inverted" {
		t.Fatalf("codes = %+v", codes)
	}
}

func TestReadsACodeOnATransparentGround(t *testing.T) {
	src := code(t, "clear", 8)
	b := src.Bounds()
	img := image.NewNRGBA(b)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if r, _, _, _ := src.At(x, y).RGBA(); r < 0x8000 {
				img.Set(x, y, color.NRGBA{0, 0, 0, 255}) // Dark modules only; the rest is clear.
			}
		}
	}
	codes, err := Find(img)
	if err != nil {
		t.Fatal(err)
	}
	if len(codes) != 1 || codes[0].Text != "clear" {
		t.Fatalf("codes = %+v", codes)
	}
}

func TestNothingFoundIsNoError(t *testing.T) {
	for name, img := range map[string]image.Image{
		"scene": scene(800, 600),
		"nil":   nil,
		"empty": image.NewRGBA(image.Rectangle{}),
		"pixel": image.NewRGBA(image.Rect(0, 0, 1, 1)),
	} {
		codes, err := Find(img)
		if err != nil || len(codes) != 0 {
			t.Errorf("%s: codes %+v, err %v", name, codes, err)
		}
	}
}

func TestTheSameCodeTwiceIsAnsweredOnce(t *testing.T) {
	img := scene(1600, 800)
	place(img, code(t, "twice", 8), image.Pt(100, 100), 300)
	place(img, code(t, "twice", 8), image.Pt(1000, 300), 300)
	codes, err := Find(img)
	if err != nil {
		t.Fatal(err)
	}
	if len(codes) != 1 || codes[0].Text != "twice" {
		t.Fatalf("codes = %+v", codes)
	}
}

func TestAnOffsetPictureAnswersInItsOwnCoordinates(t *testing.T) {
	src := code(t, "offset", 8)
	b := src.Bounds()
	img := image.NewRGBA(b.Add(image.Pt(1000, 2000)))
	draw.Draw(img, img.Bounds(), src, b.Min, draw.Src)
	codes, err := Find(img)
	if err != nil {
		t.Fatal(err)
	}
	if len(codes) != 1 || !codes[0].Bounds.In(img.Bounds()) {
		t.Fatalf("codes = %+v, picture %v", codes, img.Bounds())
	}
}
