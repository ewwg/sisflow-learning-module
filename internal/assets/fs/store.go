package fs

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/sisflow/learning-module/internal/assets"
)

type Store struct {
	root string
}

func New(root string) *Store {
	return &Store{
		root: root,
	}
}

func (s *Store) Get(ctx context.Context, id string) (assets.Asset, error) {
	select {
	case <-ctx.Done():
		return assets.Asset{}, ctx.Err()
	default:
	}

	filePath := filepath.Join(s.root, id)

	data, err := os.ReadFile(filePath)
	if err != nil {
		return assets.Asset{}, fmt.Errorf("read asset %q: %w", id, err)
	}

	return assets.Asset{
		ID:       id,
		FileName: filepath.Base(filePath),
		MIMEType: mimeType(filePath),
		Data:     data,
	}, nil
}

func mimeType(path string) string {
	switch filepath.Ext(path) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".svg":
		return "image/svg+xml"
	default:
		return "application/octet-stream"
	}
}
