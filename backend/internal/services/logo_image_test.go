package services

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func encodedPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	canvas := image.NewNRGBA(image.Rect(0, 0, width, height))
	for column := range width {
		canvas.Set(column, 0, color.NRGBA{R: 200, A: 255})
	}
	var out bytes.Buffer
	if err := png.Encode(&out, canvas); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestNormalizeLogo_FitsInto128KeepingAspect(t *testing.T) {
	got, err := NormalizeLogo(encodedPNG(t, 400, 200))
	if err != nil {
		t.Fatalf("NormalizeLogo: %v", err)
	}
	if got.Width != 128 || got.Height != 64 {
		t.Errorf("size = %d×%d, want 128×64", got.Width, got.Height)
	}
	decoded, format, err := image.Decode(bytes.NewReader(got.PNG))
	if err != nil || format != "png" || decoded.Bounds().Dx() != 128 {
		t.Errorf("output does not decode as a 128-wide PNG: format=%q err=%v", format, err)
	}
}

func TestNormalizeLogo_NeverUpscales(t *testing.T) {
	got, err := NormalizeLogo(encodedPNG(t, 32, 32))
	if err != nil || got.Width != 32 || got.Height != 32 {
		t.Errorf("got %d×%d err=%v, want 32×32", got.Width, got.Height, err)
	}
}

func TestNormalizeLogo_AcceptsJPEGAndWebP(t *testing.T) {
	var jpegBytes bytes.Buffer
	if err := jpeg.Encode(&jpegBytes, image.NewRGBA(image.Rect(0, 0, 10, 10)), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := NormalizeLogo(jpegBytes.Bytes()); err != nil {
		t.Errorf("JPEG rejected: %v", err)
	}
	// A 1×1 lossless WebP; Go has no WebP encoder to build one.
	webp, err := base64.StdEncoding.DecodeString("UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA==")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NormalizeLogo(webp); err != nil {
		t.Errorf("WebP rejected: %v", err)
	}
}

func TestNormalizeLogo_Rejects(t *testing.T) {
	cases := map[string]struct {
		raw  []byte
		want error
	}{
		"svg":             {[]byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`), ErrLogoUnsupported},
		"text":            {[]byte("not an image"), ErrLogoUnsupported},
		"over 2 MB":       {make([]byte, LogoMaxUploadBytes+1), ErrLogoTooLarge},
		"huge pixel dims": {encodedPNG(t, 5000, 1), ErrLogoUnsupported},
	}
	for name, tc := range cases {
		if _, err := NormalizeLogo(tc.raw); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", name, err, tc.want)
		}
	}
}

func TestNormalizeLogo_SameInputSameHash(t *testing.T) {
	raw := encodedPNG(t, 300, 300)
	first, err := NormalizeLogo(raw)
	if err != nil {
		t.Fatal(err)
	}
	second, err := NormalizeLogo(raw)
	if err != nil {
		t.Fatal(err)
	}
	if first.Hash == "" || first.Hash != second.Hash {
		t.Errorf("hashes %q / %q, want equal and non-empty", first.Hash, second.Hash)
	}
}
