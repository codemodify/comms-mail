package mailui

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"testing"
)

// WebP images in HTML mail decode through goframework's codecs-image-webp
// to the pixels golang.org/x/image/webp gave before it (the digests were
// taken from x/image's decoding through the same paint2d image, 2026-11-11).
func TestWebPImagesDecodeAsBefore(t *testing.T) {
	for name, want := range map[string]string{
		"testdata/lossy-strip.webp":    "4519373a4430bb6c1f7cc742a33449221fa99f261dcd8ef8c0d71cda7f424f6f",
		"testdata/lossless-strip.webp": "70e02ab3a95a056db5c0b31ea3cee3cae3ca131fb9f6d13ab949e227ba433454",
	} {
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		img := decodeImage(raw)
		if img == nil || img.Width != 17 || img.Height != 3 {
			t.Fatalf("%s: %v", name, img)
		}
		h := sha256.New()
		for y := 0; y < img.Height; y++ {
			for x := 0; x < img.Width; x++ {
				c := img.NRGBAAt(x, y)
				h.Write([]byte{c.R, c.G, c.B, c.A})
			}
		}
		if got := hex.EncodeToString(h.Sum(nil)); got != want {
			t.Errorf("%s: pixels %s, want %s", name, got, want)
		}
	}
}
