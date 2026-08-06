package fileutil

import (
	"context"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/minio/minio-go/v7"
)

// FileMetadata represents metadata for an uploaded file
type FileMetadata struct {
	Key          string `json:"key"`
	URL          string `json:"url"`
	OriginalURL  string `json:"originalUrl,omitempty"`
	PreviewURL   string `json:"previewUrl,omitempty"`
	ThumbnailURL string `json:"thumbnailUrl,omitempty"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	Size         int64  `json:"size"`
	Type         string `json:"type"`
}

// AllowedImageTypes contains the allowed MIME types for images
var AllowedImageTypes = map[string]bool{
	"image/jpeg": true,
	"image/jpg":  true,
	"image/png":  true,
	"image/gif":  true,
	"image/webp": true,
}

// Uploader defines the interface for uploading files to S3
// The return type is  to support both cat.go (returns *minio.UploadInfo)
// and post.go (returns string, error)
type Uploader interface {
	Upload(key string, data []byte) (*minio.UploadInfo, error)
}

// FileProcessor handles file processing with configurable S3 key prefix
type FileProcessor struct {
	uploader Uploader
	bucket   string
	prefix   string // "cat/" or "post/"
}

// NewFileProcessor creates a new FileProcessor
func NewFileProcessor(uploader Uploader, bucket, prefix string) *FileProcessor {
	return &FileProcessor{
		uploader: uploader,
		bucket:   bucket,
		prefix:   prefix,
	}
}

// Process validates, stores the original, and creates preview and thumbnail
// objects for clients that do not need the full-resolution image.
func (p *FileProcessor) Process(
	file *multipart.FileHeader,
	userID int32,
) (metadata *FileMetadata, err error) {
	const maxFileSize = 10 << 20 // 10MB
	if file.Size > maxFileSize {
		return nil, fmt.Errorf("file too large: maximum size is 10MB")
	}
	if p.uploader == nil {
		return nil, fmt.Errorf("file uploader is not configured")
	}

	src, err := file.Open()
	if err != nil {
		return nil, fmt.Errorf("failed to open file: %w", err)
	}
	defer src.Close()

	data, err := io.ReadAll(src)
	if err != nil {
		return nil, fmt.Errorf("failed to read file data: %w", err)
	}

	contentType, err := detectImageTypeData(data)
	if err != nil {
		return nil, err
	}

	safeName := filepath.Base(file.Filename)
	if safeName == "." || safeName == "" {
		safeName = "unknown"
	}
	safeName = strings.TrimSuffix(safeName, filepath.Ext(safeName))
	if safeName == "" || safeName == "." || safeName == ".." {
		safeName = "unknown"
	}
	safeName += canonicalExtension(contentType)

	key := fmt.Sprintf(
		"%s%d/%s_%s",
		p.prefix,
		userID,
		uuid.New().String(),
		safeName,
	)

	uploadedKeys := make([]string, 0, 3)
	defer func() {
		if err == nil {
			return
		}
		deleter, ok := p.uploader.(interface {
			Delete(context.Context, string) error
		})
		if !ok {
			return
		}
		for _, uploadedKey := range uploadedKeys {
			_ = deleter.Delete(context.Background(), uploadedKey)
		}
	}()

	upload := func(objectKey string, objectData []byte) error {
		if _, uploadErr := p.uploader.Upload(objectKey, objectData); uploadErr != nil {
			return fmt.Errorf("failed to upload to S3: %w", uploadErr)
		}
		uploadedKeys = append(uploadedKeys, objectKey)
		return nil
	}

	if err = upload(key, data); err != nil {
		return nil, err
	}

	optimized, err := OptimizeImage(data, key)
	if err != nil {
		return nil, err
	}

	previewKey := VariantKey(key, QualityPreview)
	if err = upload(previewKey, optimized.Preview); err != nil {
		return nil, err
	}

	thumbnailKey := VariantKey(key, QualityThumbnail)
	if err = upload(thumbnailKey, optimized.Thumbnail); err != nil {
		return nil, err
	}

	originalURL := objectURL(p.bucket, key)
	previewURL := objectURL(p.bucket, previewKey)
	thumbnailURL := objectURL(p.bucket, thumbnailKey)
	metadata = &FileMetadata{
		Key:          key,
		URL:          previewURL,
		OriginalURL:  originalURL,
		PreviewURL:   previewURL,
		ThumbnailURL: thumbnailURL,
		Width:        optimized.Width,
		Height:       optimized.Height,
		Size:         int64(len(data)),
		Type:         optimized.Type,
	}
	return metadata, nil
}

func objectURL(bucket, key string) string {
	return fmt.Sprintf("http://rustfs:9000/%s/%s", bucket, key)
}

func canonicalExtension(contentType string) string {
	switch contentType {
	case "image/png":
		return ".png"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	default:
		return ".jpg"
	}
}

// detectImageType reads magic bytes from file header to detect content type
func detectImageType(file *multipart.FileHeader) (string, error) {
	src, err := file.Open()
	if err != nil {
		return "", fmt.Errorf("failed to open file: %w", err)
	}
	defer src.Close()

	buffer := make([]byte, 512)
	n, err := src.Read(buffer)
	if err != nil && err != io.EOF {
		return "", fmt.Errorf("failed to read file: %w", err)
	}
	return detectImageTypeData(buffer[:n])
}

func detectImageTypeData(data []byte) (string, error) {
	if len(data) > 512 {
		data = data[:512]
	}
	contentType := http.DetectContentType(data)
	if !AllowedImageTypes[contentType] {
		return "", fmt.Errorf("invalid file type: only images allowed")
	}
	return contentType, nil
}

// MetadataFromStoredObject keeps response construction consistent for new and
// legacy records. Optimized records expose all three URLs; legacy records keep
// their existing URL unchanged.
func MetadataFromStoredObject(
	key, url string,
	width, height int,
	size int64,
	contentType string,
) FileMetadata {
	metadata := FileMetadata{
		Key:    key,
		URL:    url,
		Width:  width,
		Height: height,
		Size:   size,
		Type:   contentType,
	}
	metadata.OriginalURL, metadata.PreviewURL, metadata.ThumbnailURL = VariantURLs(url, key)
	return metadata
}

// S3Uploader defines the interface for uploading files to S3
type S3Uploader interface {
	Upload(key string, data []byte) (*minio.UploadInfo, error)
	Endpoint() string
	Delete(ctx context.Context, key string) error
}
