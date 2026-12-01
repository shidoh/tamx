package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"time"

	"github.com/shidoh/tamx/internal/blob"
)

const (
	backupDirPerm = 0o750
	// backupBlobLimit is the per-file limit of the backup blob store: copy whatever the server stored.
	backupBlobLimit   = 1 << 50
	snapshotTimeFmt   = "20060102T150405Z"
	snapshotTmpSuffix = ".tmp"
	// snapshotPerm keeps the snapshot from other users, as the database itself.
	snapshotPerm      = 0o640
	backupBusyTimeout = "busy_timeout(10000)"
)

// snapshotRe matches database snapshots written by Backup; PruneBackups touches nothing else.
var snapshotRe = regexp.MustCompile(`^tamx-\d{8}T\d{6}Z\.db$`)

// BackupResult describes one backup run.
type BackupResult struct {
	DBFile      string // path of the database snapshot
	BlobsCopied int    // attachments copied in this run
	BlobsTotal  int    // attachments in the data directory
}

// Backup writes a consistent snapshot of the database to <outDir>/tamx-<UTC time>.db and copies
// attachments missing in <outDir>/blobs. It is safe while the server runs.
func Backup(ctx context.Context, cfg Config, outDir string) (BackupResult, error) {
	return backupAt(ctx, cfg, outDir, time.Now())
}

func backupAt(ctx context.Context, cfg Config, outDir string, now time.Time) (BackupResult, error) {
	cfg = cfg.withDefaults()
	if err := cfg.validate(); err != nil {
		return BackupResult{}, err
	}
	if err := os.MkdirAll(outDir, backupDirPerm); err != nil {
		return BackupResult{}, fmt.Errorf("backup: create out dir: %w", err)
	}
	dst := filepath.Join(outDir, "tamx-"+now.UTC().Format(snapshotTimeFmt)+".db")
	// The database goes first: every attachment it references was stored before the letter.
	if err := snapshotDB(ctx, filepath.Join(cfg.DataDir, dbFileName), dst); err != nil {
		return BackupResult{}, err
	}
	copied, total, err := copyBlobs(filepath.Join(cfg.DataDir, blobDirName), filepath.Join(outDir, blobDirName))
	if err != nil {
		return BackupResult{}, err
	}
	return BackupResult{DBFile: dst, BlobsCopied: copied, BlobsTotal: total}, nil
}

// snapshotDB runs VACUUM INTO on a separate connection. Under WAL this reads a consistent
// snapshot without blocking the server's writer; the result lands at dst via temp + rename.
func snapshotDB(ctx context.Context, src, dst string) (err error) {
	if _, err := os.Stat(src); err != nil {
		return fmt.Errorf("backup: database: %w", err)
	}
	if _, err := os.Stat(dst); err == nil {
		return fmt.Errorf("backup: snapshot %s already exists", dst)
	}
	q := url.Values{}
	q.Set("mode", "rw") // never create a database that is not there
	q.Add("_pragma", backupBusyTimeout)
	conn, err := sql.Open("sqlite", "file:"+src+"?"+q.Encode())
	if err != nil {
		return fmt.Errorf("backup: open database: %w", err)
	}
	defer conn.Close()

	tmp := dst + snapshotTmpSuffix
	_ = os.Remove(tmp) // left over from an interrupted run
	defer func() {
		if err != nil {
			_ = os.Remove(tmp)
		}
	}()
	if _, err := conn.ExecContext(ctx, `VACUUM INTO ?`, tmp); err != nil {
		return fmt.Errorf("backup: vacuum into: %w", err)
	}
	if err := os.Chmod(tmp, snapshotPerm); err != nil {
		return fmt.Errorf("backup: chmod snapshot: %w", err)
	}
	if err := syncFile(tmp); err != nil {
		return fmt.Errorf("backup: %w", err)
	}
	if err := os.Rename(tmp, dst); err != nil {
		return fmt.Errorf("backup: rename snapshot: %w", err)
	}
	return nil
}

func syncFile(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return fmt.Errorf("sync %s: %w", path, err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return fmt.Errorf("sync %s: %w", path, err)
	}
	return f.Close()
}

// copyBlobs imports into dstDir every blob of srcDir it lacks, verifying sha256 of each copy.
func copyBlobs(srcDir, dstDir string) (copied, total int, err error) {
	if _, err := os.Stat(srcDir); errors.Is(err, fs.ErrNotExist) {
		return 0, 0, nil
	}
	src, err := blob.New(srcDir, backupBlobLimit)
	if err != nil {
		return 0, 0, fmt.Errorf("backup: %w", err)
	}
	dst, err := blob.New(dstDir, backupBlobLimit)
	if err != nil {
		return 0, 0, fmt.Errorf("backup: %w", err)
	}
	hashes, err := src.List()
	if err != nil {
		return 0, 0, fmt.Errorf("backup: %w", err)
	}
	for _, sha := range hashes {
		if dst.Has(sha) {
			continue
		}
		if err := importBlob(src, dst, sha); err != nil {
			return copied, len(hashes), fmt.Errorf("backup: attachment %s: %w", sha, err)
		}
		copied++
	}
	return copied, len(hashes), nil
}

func importBlob(src, dst *blob.Store, sha string) error {
	rc, _, err := src.Open(sha)
	if err != nil {
		return err
	}
	defer rc.Close()
	return dst.Import(sha, rc)
}

// PruneResult is what PruneBackups did and found.
type PruneResult struct {
	Removed []string // paths of removed snapshots
	Future  []string // paths of snapshots dated after now; they are counted like the others
}

// PruneBackups keeps the newest keep database snapshots in dir and removes older ones, by the
// timestamp in the name. current, the snapshot this run just wrote, is never removed and counts
// as one of the kept. Only files named like tamx-YYYYMMDDTHHMMSSZ.db are considered; keep 0
// removes nothing. Snapshots dated after now are reported in Future (a wrong clock).
func PruneBackups(dir string, keep int, current string, now time.Time) (PruneResult, error) {
	var res PruneResult
	if keep < 0 {
		return res, fmt.Errorf("prune: keep must not be negative, got %d", keep)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return res, fmt.Errorf("prune: %w", err)
	}
	cur := filepath.Base(current)
	var snaps []string
	for _, e := range entries {
		name := e.Name()
		if !e.Type().IsRegular() || !snapshotRe.MatchString(name) {
			continue
		}
		if ts, err := time.Parse(snapshotTimeFmt, name[len("tamx-"):len(name)-len(".db")]); err == nil && ts.After(now) {
			res.Future = append(res.Future, filepath.Join(dir, name))
		}
		if name != cur {
			snaps = append(snaps, name)
		}
	}
	if keep == 0 {
		return res, nil
	}
	others := keep
	if current != "" {
		others-- // the current snapshot takes one place
	}
	if len(snaps) <= others {
		return res, nil
	}
	sort.Strings(snaps) // the timestamp format sorts chronologically
	for _, name := range snaps[:len(snaps)-others] {
		p := filepath.Join(dir, name)
		if err := os.Remove(p); err != nil {
			return res, fmt.Errorf("prune: %w", err)
		}
		res.Removed = append(res.Removed, p)
	}
	return res, nil
}
