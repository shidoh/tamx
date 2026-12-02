package client

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/safetext"
	"github.com/shidoh/tamx/internal/semver"
)

// MaxClientBinary caps a tamx binary downloaded by self-update.
const MaxClientBinary = 512 << 20

// platformRe is a GOOS or GOARCH value.
var platformRe = regexp.MustCompile(`^[a-z0-9]{1,16}$`)

// ClientRelease asks the server which tamx binaries it hands out; it needs no token.
func (c *Client) ClientRelease(ctx context.Context) (api.ClientRelease, error) {
	var rel api.ClientRelease
	if err := c.doAuth(ctx, http.MethodGet, "/client", nil, &rel, false); err != nil {
		return api.ClientRelease{}, err
	}
	if !semver.Valid(rel.Version) {
		return api.ClientRelease{}, fmt.Errorf("client release: protocol error: version %q is not a release version",
			safetext.Line(rel.Version, maxCodeRunes))
	}
	for _, f := range rel.Files {
		if err := checkClientFile(f); err != nil {
			return api.ClientRelease{}, fmt.Errorf("client release: protocol error: %w", err)
		}
	}
	return rel, nil
}

func checkClientFile(f api.ClientFile) error {
	switch {
	case !platformRe.MatchString(f.OS) || !platformRe.MatchString(f.Arch):
		return fmt.Errorf("malformed platform %q/%q", safetext.Line(f.OS, maxCodeRunes), safetext.Line(f.Arch, maxCodeRunes))
	case !hashRe.MatchString(f.SHA256):
		return fmt.Errorf("malformed SHA-256 for %s/%s", f.OS, f.Arch)
	case f.Size <= 0 || f.Size > MaxClientBinary:
		return fmt.Errorf("size %d of %s/%s is out of range", f.Size, f.OS, f.Arch)
	}
	return nil
}

// DownloadClient downloads the binary f describes, decompresses it into w and checks its
// size and SHA-256 against f. On an error w may hold part of a binary: discard it.
func (c *Client) DownloadClient(ctx context.Context, f api.ClientFile, w io.Writer) error {
	if err := checkClientFile(f); err != nil {
		return fmt.Errorf("download tamx: %w", err)
	}
	req, err := c.newRequest(ctx, http.MethodGet, "/client/"+url.PathEscape(f.OS)+"/"+url.PathEscape(f.Arch), nil, false)
	if err != nil {
		return err
	}
	resp, err := c.send(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	zr, err := gzip.NewReader(resp.Body)
	if err != nil {
		return fmt.Errorf("download tamx: the answer is not gzip: %w", err)
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(w, h), io.LimitReader(zr, f.Size+1))
	if err != nil {
		return fmt.Errorf("download tamx: %w", err)
	}
	if n != f.Size {
		return fmt.Errorf("download tamx: got %d bytes, the server announced %d", n, f.Size)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != f.SHA256 {
		return fmt.Errorf("download tamx: SHA-256 %s does not match the announced %s", got, f.SHA256)
	}
	return nil
}
