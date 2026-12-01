package server

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/shidoh/tamx/internal/blob"
)

// GCResult describes one blob garbage collection.
type GCResult struct {
	Checked int // blobs in the store
	Removed int // blobs removed
}

// GCBlobs drops upload records made more than olderThan before now (they no longer count as
// pending uploads), and removes a blob file older than that when no letter carries it and no
// upload record is left. It is safe while the server runs: an upload records itself before
// its file is written, and the file is removed in the same transaction that finds no record.
func GCBlobs(ctx context.Context, cfg Config, olderThan time.Duration, now time.Time) (GCResult, error) {
	cfg = cfg.withDefaults()
	if err := cfg.validate(); err != nil {
		return GCResult{}, err
	}
	if olderThan < 0 {
		return GCResult{}, fmt.Errorf("gc: older-than must not be negative, got %s", olderThan)
	}
	dbPath := filepath.Join(cfg.DataDir, dbFileName)
	if _, err := os.Stat(dbPath); err != nil {
		return GCResult{}, fmt.Errorf("gc: database: %w", err)
	}
	db, err := openDB(cfg.DataDir)
	if err != nil {
		return GCResult{}, err
	}
	defer db.Close()
	blobs, err := blob.New(filepath.Join(cfg.DataDir, blobDirName), cfg.MaxAttachment)
	if err != nil {
		return GCResult{}, err
	}
	cutoff := now.Add(-olderThan)
	// Records go first, also those of blobs whose file is fresh or missing.
	if _, err := db.ForgetUploadsBefore(ctx, cutoff); err != nil {
		return GCResult{}, fmt.Errorf("gc: %w", err)
	}
	hashes, err := blobs.List()
	if err != nil {
		return GCResult{}, err
	}
	res := GCResult{Checked: len(hashes)}
	for _, sha := range hashes {
		mt, err := blobs.ModTime(sha)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return res, fmt.Errorf("gc: %w", err)
		}
		if mt.After(cutoff) {
			continue
		}
		removed, err := db.ForgetBlobUploads(ctx, sha, cutoff, func() error { return blobs.Remove(sha) })
		if err != nil {
			return res, fmt.Errorf("gc: %w", err)
		}
		if removed {
			res.Removed++
		}
	}
	return res, nil
}
