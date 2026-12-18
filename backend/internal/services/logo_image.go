package services

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	_ "image/jpeg" // registers the JPEG decoder
	"image/png"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // registers the WebP decoder
)

const (
	// LogoMaxUploadBytes caps a raw upload (DD-020 §4).
	LogoMaxUploadBytes = 2 << 20
	// LogoMaxRequestBytes caps a whole PUT /logos/{symbol} body: the image
	// plus room for the small text parts and multipart framing.
	LogoMaxRequestBytes = LogoMaxUploadBytes + 64<<10
	logoMaxSourceSide   = 4096
	logoTileSide        = 128
)

var (
	ErrLogoTooLarge    = errors.New("logo: image larger than 2 MB")
	ErrLogoUnsupported = errors.New("logo: image must be PNG, JPEG or WebP")
)

// NormalizedLogo is an upload ready to store.
type NormalizedLogo struct {
	PNG    []byte
	Width  int
	Height int
	Hash   string // sha256 hex of PNG
}

var logoFormats = map[string]bool{"png": true, "jpeg": true, "webp": true}

// NormalizeLogo turns an untrusted upload into the stored PNG: size-capped,
// decoded by content (never by file name), fitted into 128×128 with the
// aspect ratio kept (never upscaled), and re-encoded, which also drops
// metadata and any trailing payload.
func NormalizeLogo(raw []byte) (NormalizedLogo, error) {
	if len(raw) > LogoMaxUploadBytes {
		return NormalizedLogo{}, ErrLogoTooLarge
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || !logoFormats[format] {
		return NormalizedLogo{}, ErrLogoUnsupported
	}
	if config.Width < 1 || config.Height < 1 || config.Width > logoMaxSourceSide || config.Height > logoMaxSourceSide {
		return NormalizedLogo{}, ErrLogoUnsupported
	}
	source, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return NormalizedLogo{}, ErrLogoUnsupported
	}
	width, height := fitWithin(config.Width, config.Height, logoTileSide)
	target := image.NewNRGBA(image.Rect(0, 0, width, height))
	draw.CatmullRom.Scale(target, target.Bounds(), source, source.Bounds(), draw.Src, nil)
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, target); err != nil {
		return NormalizedLogo{}, err
	}
	sum := sha256.Sum256(encoded.Bytes())
	return NormalizedLogo{PNG: encoded.Bytes(), Width: width, Height: height, Hash: hex.EncodeToString(sum[:])}, nil
}

// fitWithin scales width×height down to fit a side×side box, keeping the
// aspect ratio. It never upscales.
func fitWithin(width, height, side int) (int, int) {
	if width <= side && height <= side {
		return width, height
	}
	if width >= height {
		return side, max(1, height*side/width)
	}
	return max(1, width*side/height), side
}
