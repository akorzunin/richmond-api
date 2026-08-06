package main

import (
	"context"
	"fmt"
	"log"

	"github.com/joho/godotenv"

	"richmond-api/internal/api/fileutil"
	"richmond-api/internal/config"
	"richmond-api/internal/db"
	"richmond-api/internal/s3"
)

func main() {
	godotenv.Load()
	if err := run(context.Background()); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	cfg, err := config.NewAppConfig()
	if err != nil {
		return fmt.Errorf("create config: %w", err)
	}
	defer cfg.Pg.Pool.Close()

	queries := db.New(cfg.Pg.Pool)
	uploader := &s3.S3Adapter{Client: cfg.S3.Client, Bucket: cfg.S3.Bucket}
	files, err := queries.GetAllFiles(ctx)
	if err != nil {
		return fmt.Errorf("list files: %w", err)
	}

	var processed, skipped, failed int
	// ponytail: sequential backfill keeps S3/DB load predictable; add bounded workers if it becomes too slow.
	for _, file := range files {
		if _, preview, _ := fileutil.VariantURLs(file.Url, file.Key); preview != "" {
			skipped++
			continue
		}

		data, err := s3.GetFile(cfg.S3.Client, cfg.S3.Bucket, file.Key)
		if err == nil {
			var variants fileutil.ImageVariants
			variants, err = fileutil.OptimizeImage(data, file.Key)
			if err == nil {
				_, err = uploader.Upload(fileutil.VariantKey(file.Key, fileutil.QualityPreview), variants.Preview)
			}
			if err == nil {
				_, err = uploader.Upload(fileutil.VariantKey(file.Key, fileutil.QualityThumbnail), variants.Thumbnail)
			}
			if err == nil {
				previewURL := fileutil.VariantURL(file.Url, file.Key, fileutil.QualityPreview)
				if previewURL == "" {
					err = fmt.Errorf("cannot derive preview URL from %q", file.Url)
				} else {
					err = queries.UpdateFileOptimization(ctx, db.UpdateFileOptimizationParams{
						ID:     file.ID,
						Url:    previewURL,
						Width:  int32(variants.Width),
						Height: int32(variants.Height),
						Size:   int64(len(data)),
						Type:   variants.Type,
					})
				}
			}
		}
		if err != nil {
			failed++
			log.Printf("file %d (%s): %v", file.ID, file.Key, err)
			continue
		}
		processed++
		log.Printf("optimized file %d (%s)", file.ID, file.Key)
	}

	fmt.Printf("image backfill complete: processed=%d skipped=%d failed=%d\n", processed, skipped, failed)
	if failed > 0 {
		return fmt.Errorf("%d file(s) failed", failed)
	}
	return nil
}
