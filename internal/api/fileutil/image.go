package fileutil

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"path"
	"path/filepath"
	"strings"

	"github.com/disintegration/imaging"
	_ "golang.org/x/image/webp"
)

const (
	QualityOriginal  = "original"
	QualityThumbnail = "thumbnail"
	QualityPreview   = "preview"

	thumbnailMaxDimension = 480
	previewMaxDimension   = 1600
	thumbnailJPEGQuality  = 75
	previewJPEGQuality    = 80
	maxImageDimension     = 12000
	maxImagePixels        = int64(40_000_000)
)

// ImageVariants contains the generated objects for one original image.
type ImageVariants struct {
	Preview   []byte
	Thumbnail []byte
	Width     int
	Height    int
	Type      string
}

// OptimizeImage decodes an image and creates the same variants used for new uploads.
func OptimizeImage(data []byte, key string) (ImageVariants, error) {
	if _, err := detectImageTypeData(data); err != nil {
		return ImageVariants{}, err
	}

	img, err := decodeImage(data)
	if err != nil {
		return ImageVariants{}, err
	}

	previewKey := VariantKey(key, QualityPreview)
	preview, err := encodeVariant(img, previewKey, previewMaxDimension, previewJPEGQuality)
	if err != nil {
		return ImageVariants{}, fmt.Errorf("failed to create preview: %w", err)
	}

	thumbnailKey := VariantKey(key, QualityThumbnail)
	thumbnail, err := encodeVariant(img, thumbnailKey, thumbnailMaxDimension, thumbnailJPEGQuality)
	if err != nil {
		return ImageVariants{}, fmt.Errorf("failed to create thumbnail: %w", err)
	}

	return ImageVariants{
		Preview:   preview,
		Thumbnail: thumbnail,
		Width:     img.Bounds().Dx(),
		Height:    img.Bounds().Dy(),
		Type:      variantContentType(previewKey),
	}, nil
}

// VariantKey returns the object key for a resized image variant.
func VariantKey(key, quality string) string {
	if quality != QualityThumbnail && quality != QualityPreview {
		return key
	}

	ext := filepath.Ext(key)
	stem := strings.TrimSuffix(key, ext)
	return stem + "-" + quality + variantExtension(key)
}

// StoredKeys returns the objects belonging to a file. Legacy files whose URL
// points at the original object only return the original key.
func StoredKeys(key, fileURL string) []string {
	keys := []string{key}
	if !isVariantURL(fileURL, key) {
		return keys
	}
	return append(keys,
		VariantKey(key, QualityPreview),
		VariantKey(key, QualityThumbnail),
	)
}

// VariantURL returns the URL for one variant in the same object directory.
func VariantURL(fileURL, key, quality string) string {
	if quality != QualityOriginal && quality != QualityPreview && quality != QualityThumbnail {
		return ""
	}

	separator := strings.LastIndex(fileURL, "/")
	if separator < 0 {
		return ""
	}
	if quality == QualityOriginal {
		return fileURL[:separator+1] + path.Base(key)
	}
	return fileURL[:separator+1] + path.Base(VariantKey(key, quality))
}

// VariantURLs returns URLs for optimized files when fileURL is a preview URL.
// It returns empty variant URLs for legacy, unoptimized records.
func VariantURLs(fileURL, key string) (original, preview, thumbnail string) {
	if !isVariantURL(fileURL, key) {
		return "", "", ""
	}
	return VariantURL(fileURL, key, QualityOriginal),
		VariantURL(fileURL, key, QualityPreview),
		VariantURL(fileURL, key, QualityThumbnail)
}

func isVariantURL(fileURL, key string) bool {
	return path.Base(fileURL) == path.Base(VariantKey(key, QualityPreview))
}

func variantExtension(key string) string {
	switch strings.ToLower(filepath.Ext(key)) {
	case ".png", ".gif":
		return ".png"
	default:
		return ".jpg"
	}
}

func variantContentType(key string) string {
	if variantExtension(key) == ".png" {
		return "image/png"
	}
	return "image/jpeg"
}

func decodeImage(data []byte) (image.Image, error) {
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("failed to decode image: %w", err)
	}
	if config.Width <= 0 || config.Height <= 0 {
		return nil, fmt.Errorf("image has invalid dimensions")
	}
	if config.Width > maxImageDimension || config.Height > maxImageDimension ||
		int64(config.Width)*int64(config.Height) > maxImagePixels {
		return nil, fmt.Errorf("image dimensions are too large")
	}

	img, err := imaging.Decode(bytes.NewReader(data), imaging.AutoOrientation(true))
	if err != nil {
		return nil, fmt.Errorf("failed to decode image: %w", err)
	}
	return img, nil
}

func encodeVariant(img image.Image, key string, maxDimension, quality int) ([]byte, error) {
	resized := resizeToMax(img, maxDimension)
	var output bytes.Buffer

	if variantExtension(key) == ".png" {
		if err := imaging.Encode(
			&output,
			resized,
			imaging.PNG,
			imaging.PNGCompressionLevel(png.BestCompression),
		); err != nil {
			return nil, fmt.Errorf("failed to encode PNG: %w", err)
		}
		return output.Bytes(), nil
	}

	if err := imaging.Encode(
		&output,
		flatten(resized),
		imaging.JPEG,
		imaging.JPEGQuality(quality),
	); err != nil {
		return nil, fmt.Errorf("failed to encode JPEG: %w", err)
	}
	return output.Bytes(), nil
}

func resizeToMax(img image.Image, maxDimension int) image.Image {
	bounds := img.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width <= maxDimension && height <= maxDimension {
		return img
	}
	if width >= height {
		return imaging.Resize(img, maxDimension, 0, imaging.Lanczos)
	}
	return imaging.Resize(img, 0, maxDimension, imaging.Lanczos)
}

func flatten(img image.Image) image.Image {
	bounds := img.Bounds()
	background := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(
		background,
		background.Bounds(),
		&image.Uniform{C: color.White},
		image.Point{},
		draw.Src,
	)
	draw.Draw(background, background.Bounds(), img, bounds.Min, draw.Over)
	return background
}
