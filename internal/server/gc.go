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

// GCBlobs removes blobs that no letter carries and that were last uploaded (file and upload
// record) more than olderThan before now, together with their upload records. It is safe
// while the server runs: a blob uploaded again meanwhile has a fresh file and record.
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
	hashes, err := blobs.List()
	if err != nil {
		return GCResult{}, err
	}
	cutoff := now.Add(-olderThan)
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
		unused, err := db.ForgetUnusedBlob(ctx, sha, cutoff)
		if err != nil {
			return res, fmt.Errorf("gc: %w", err)
		}
		if !unused {
			continue
		}
		if err := blobs.Remove(sha); err != nil {
			return res, fmt.Errorf("gc: %w", err)
		}
		res.Removed++
	}
	return res, nil
}
