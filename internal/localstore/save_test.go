package localstore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/shidoh/tamx/internal/api"
)

func sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// fakeDL serves blobs by sha and counts calls.
type fakeDL struct {
	blobs map[string][]byte
	calls int
}

func newDL(contents ...[]byte) *fakeDL {
	d := &fakeDL{blobs: map[string][]byte{}}
	for _, c := range contents {
		d.blobs[sum(c)] = c
	}
	return d
}

func (d *fakeDL) fn(_ context.Context, sha string, _ int64, w io.Writer) error {
	d.calls++
	b, ok := d.blobs[sha]
	if !ok {
		return errors.New("no such blob")
	}
	_, err := w.Write(b)
	return err
}

func msg(atts ...api.AttachmentRef) api.Message {
	return api.Message{
		ID: 42, ThreadID: 7, From: "alice", To: []string{"bob", "devs"},
		Subject: "Привет, Мир! Report #1", Body: "hello body\n", Kind: "request",
		Attachments: atts,
		CreatedAt:   time.Date(2026, 12, 1, 23, 30, 0, 0, time.FixedZone("x", -5*3600)),
	}
}

func TestSaveLayout(t *testing.T) {
	data := []byte("file-bytes")
	dl := newDL(data)
	inbox := t.TempDir()
	m := msg(api.AttachmentRef{Name: "report.txt", SHA256: sum(data), Size: int64(len(data))})

	dir, files, err := Save(context.Background(), inbox, m, dl.fn)
	require.NoError(t, err)
	require.True(t, filepath.IsAbs(dir))
	require.Equal(t, filepath.Join(inbox, "2026-12-02-42-привет-мир-report-1"), dir)
	require.Equal(t, []string{filepath.Join(dir, "report.txt")}, files)

	got, err := os.ReadFile(files[0])
	require.NoError(t, err)
	require.Equal(t, sum(data), sum(got))

	raw, err := os.ReadFile(filepath.Join(dir, "message.md"))
	require.NoError(t, err)
	parts := strings.SplitN(string(raw), "---\n", 3)
	require.Len(t, parts, 3)
	require.Equal(t, "", parts[0])
	require.Equal(t, "hello body\n", parts[2])
	var fm struct {
		ID          int64    `yaml:"id"`
		Thread      int64    `yaml:"thread"`
		From        string   `yaml:"from"`
		To          []string `yaml:"to"`
		Subject     string   `yaml:"subject"`
		Kind        string   `yaml:"kind"`
		Date        string   `yaml:"date"`
		Attachments []struct {
			Name   string `yaml:"name"`
			SHA256 string `yaml:"sha256"`
			Size   int64  `yaml:"size"`
		} `yaml:"attachments"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(parts[1]), &fm))
	require.Equal(t, int64(42), fm.ID)
	require.Equal(t, int64(7), fm.Thread)
	require.Equal(t, "alice", fm.From)
	require.Equal(t, []string{"bob", "devs"}, fm.To)
	require.Equal(t, m.Subject, fm.Subject)
	require.Equal(t, "request", fm.Kind)
	require.Equal(t, "2026-12-02T04:30:00Z", fm.Date)
	require.Len(t, fm.Attachments, 1)
	require.Equal(t, "report.txt", fm.Attachments[0].Name)
	require.Equal(t, sum(data), fm.Attachments[0].SHA256)
}

func TestTraversalName(t *testing.T) {
	data := []byte("x")
	dl := newDL(data)
	root := t.TempDir()
	inbox := filepath.Join(root, "inbox")
	h := sum(data)
	m := msg(
		api.AttachmentRef{Name: "../../.bashrc", SHA256: h},
		api.AttachmentRef{Name: `..\..\win.ini`, SHA256: h},
		api.AttachmentRef{Name: "..", SHA256: h},
		api.AttachmentRef{Name: "", SHA256: h},
		api.AttachmentRef{Name: "a:b", SHA256: h},
		api.AttachmentRef{Name: "bad\x00name", SHA256: h},
		api.AttachmentRef{Name: "message.md", SHA256: h},
	)
	dir, files, err := Save(context.Background(), inbox, m, dl.fn)
	require.NoError(t, err)
	var names []string
	for _, f := range files {
		require.Equal(t, dir, filepath.Dir(f))
		names = append(names, filepath.Base(f))
	}
	require.Equal(t, []string{".bashrc", "win.ini", "attachment-3", "attachment-4", "attachment-5", "attachment-6", "message-attachment.md"}, names)

	// nothing outside the message dir, and the letter is intact
	var outside []string
	_ = filepath.Walk(root, func(p string, i os.FileInfo, _ error) error {
		if !i.IsDir() && filepath.Dir(p) != dir {
			outside = append(outside, p)
		}
		return nil
	})
	require.Empty(t, outside)
	raw, _ := os.ReadFile(filepath.Join(dir, "message.md"))
	require.Contains(t, string(raw), "hello body")
}

func TestIdempotentResave(t *testing.T) {
	a, b := []byte("aaa"), []byte("bbb")
	dl := newDL(a, b)
	inbox := t.TempDir()
	m := msg(
		api.AttachmentRef{Name: "f.txt", SHA256: sum(a)},
		api.AttachmentRef{Name: "f.txt", SHA256: sum(b)},
	)
	dir, files, err := Save(context.Background(), inbox, m, dl.fn)
	require.NoError(t, err)
	require.Equal(t, []string{filepath.Join(dir, "f.txt"), filepath.Join(dir, "f-2.txt")}, files)
	require.Equal(t, 2, dl.calls)

	dl.calls = 0
	dir2, files2, err := Save(context.Background(), inbox, m, dl.fn)
	require.NoError(t, err)
	require.Equal(t, dir, dir2)
	require.Equal(t, files, files2)
	require.Equal(t, 0, dl.calls)

	require.NoError(t, os.WriteFile(files[1], []byte("corrupt"), 0o640))
	_, _, err = Save(context.Background(), inbox, m, dl.fn)
	require.NoError(t, err)
	require.Equal(t, 1, dl.calls)
	got, _ := os.ReadFile(files[1])
	require.Equal(t, b, got)
}

func TestHashMismatchLeavesNothing(t *testing.T) {
	dl := newDL([]byte("real"))
	dl.blobs[sum([]byte("expected"))] = []byte("tampered")
	inbox := t.TempDir()
	m := msg(api.AttachmentRef{Name: "f.txt", SHA256: sum([]byte("expected"))})
	_, _, err := Save(context.Background(), inbox, m, dl.fn)
	require.Error(t, err)
	var left []string
	_ = filepath.Walk(inbox, func(p string, i os.FileInfo, _ error) error {
		if !i.IsDir() && filepath.Base(p) != "message.md" {
			left = append(left, p)
		}
		return nil
	})
	require.Empty(t, left)
}

func TestSlugEmptyAndLong(t *testing.T) {
	require.Equal(t, "message", slug("!!! ???"))
	require.Equal(t, 40, len([]rune(slug(strings.Repeat("ж", 100)))))
	require.Equal(t, "a-b", slug("  A__B  "))
}
