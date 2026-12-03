package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/safetext"
)

// Limits on what a (possibly hostile) server can make the client hold or print.
const (
	maxURLRunes      = 300     // a server-sent URL quoted in an error
	maxErrorRunes    = 300     // APIError.Message
	maxCodeRunes     = 64      // APIError.Code
	maxErrorBody     = 1 << 20 // bytes of an error answer read
	maxJSONAnswer    = 8 << 20 // bytes of a JSON answer decoded
	maxListItems     = 200     // items kept from a list answer
	maxThreadLetters = 200     // letters of a thread asked for, the server's page size
	discardDrainSize = 1 << 16 // bytes drained from an ignored answer
)

// NoRedirect returns a copy of hc (nil means http.DefaultClient) that never follows
// redirects: a followed 301/302 turns POST into GET (the letter is lost while the
// caller sees success) and may carry the request to a host the user never chose.
func NoRedirect(hc *http.Client) *http.Client {
	if hc == nil {
		hc = http.DefaultClient
	}
	cp := *hc
	cp.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &cp
}

// redirectError names where the server wanted to send us, so the user can fix server_url.
func redirectError(req *http.Request, resp *http.Response) error {
	loc := resp.Header.Get("Location")
	if u, err := resp.Location(); err == nil {
		loc = u.String()
	}
	if loc == "" {
		loc = "(no Location header)"
	}
	return fmt.Errorf("%s %s: server redirected to %s; set server_url to the final address",
		req.Method, req.URL.Path, safetext.Line(loc, maxURLRunes))
}

// newRequest builds a request with the version and auth headers.
func (c *Client) newRequest(ctx context.Context, method, path string, body io.Reader, auth bool) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set(api.VersionHeader, strconv.Itoa(api.Version))
	if c.endpoint != "" {
		req.Header.Set(api.EndpointHeader, c.endpoint)
	}
	if auth {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	return req, nil
}

// send executes req and turns a non-2xx answer into *APIError. The caller closes the body on success.
func (c *Client) send(req *http.Request) (*http.Response, error) {
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w", req.Method, req.URL.Path, err)
	}
	if resp.StatusCode/100 == 2 {
		return resp, nil
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 == 3 {
		return nil, redirectError(req, resp)
	}
	return nil, decodeError(resp)
}

// decodeError turns an error answer into *APIError; code and message are server text,
// so they are made single-line and capped before anyone prints them.
func decodeError(resp *http.Response) error {
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
	var eb api.ErrorBody
	if json.Unmarshal(raw, &eb) == nil && eb.Error.Code != "" {
		return &APIError{Status: resp.StatusCode, Code: safetext.Line(eb.Error.Code, maxCodeRunes),
			Message: safetext.Line(eb.Error.Message, maxErrorRunes)}
	}
	msg := safetext.Line(string(raw), maxErrorRunes)
	if msg == "" {
		msg = http.StatusText(resp.StatusCode)
	}
	return &APIError{Status: resp.StatusCode, Code: "http_" + strconv.Itoa(resp.StatusCode), Message: msg}
}

// decodeJSON decodes at most maxJSONAnswer bytes of body into out.
func decodeJSON(body io.Reader, out any, what string) error {
	lr := &io.LimitedReader{R: body, N: maxJSONAnswer + 1}
	if err := json.NewDecoder(lr).Decode(out); err != nil {
		if lr.N <= 0 {
			return fmt.Errorf("decode %s answer: answer exceeds %d bytes", what, maxJSONAnswer)
		}
		return fmt.Errorf("decode %s answer: %w", what, err)
	}
	if lr.N <= 0 {
		return fmt.Errorf("decode %s answer: answer exceeds %d bytes", what, maxJSONAnswer)
	}
	return nil
}

// do sends an optional JSON body and decodes an optional JSON answer.
func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	return c.doAuth(ctx, method, path, in, out, true)
}

// doHeaders is do with extra request headers.
func (c *Client) doHeaders(ctx context.Context, method, path string, in, out any, hdr map[string]string) error {
	return c.doFull(ctx, method, path, in, out, true, hdr)
}

func (c *Client) doAuth(ctx context.Context, method, path string, in, out any, auth bool) error {
	return c.doFull(ctx, method, path, in, out, auth, nil)
}

func (c *Client) doFull(ctx context.Context, method, path string, in, out any, auth bool, hdr map[string]string) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("encode request: %w", err)
		}
		body = bytes.NewReader(b)
	}
	req, err := c.newRequest(ctx, method, path, body, auth)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := c.send(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if out == nil || resp.StatusCode == http.StatusNoContent {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, discardDrainSize))
		return nil
	}
	return decodeJSON(resp.Body, out, method+" "+path)
}

func get[T any](ctx context.Context, c *Client, path string) (T, error) {
	var v T
	err := c.do(ctx, http.MethodGet, path, nil, &v)
	return v, err
}
