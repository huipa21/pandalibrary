package cloud

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

// methodMkcol is spelled out because net/http has no constant for it.
const methodMkcol = "MKCOL"

// client speaks the small WebDAV subset the backup pipeline needs. Credentials
// travel in the Authorization header only, never in the URL.
type client struct {
	base *url.URL
	user string
	pass string
	http *http.Client

	// dirs caches collections this process already created so a run of
	// thousands of objects issues one MKCOL per directory, not per file.
	mu   sync.Mutex
	dirs map[string]struct{}
}

func newClient(base *url.URL, user, pass string) *client {
	transport := &http.Transport{Proxy: http.ProxyFromEnvironment}
	if shared, ok := http.DefaultTransport.(*http.Transport); ok {
		transport = shared.Clone()
	}
	transport.MaxIdleConnsPerHost = 4
	return &client{
		base: base, user: user, pass: pass,
		http: &http.Client{Transport: transport},
		dirs: make(map[string]struct{}),
	}
}

func (c *client) do(ctx context.Context, method, ref string, body io.Reader, size int64) (*http.Response, error) {
	target, err := remoteURL(c.base, ref)
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, method, target.String(), body)
	if err != nil {
		return nil, fmt.Errorf("build cloud request: %w", err)
	}
	if c.user != "" {
		request.SetBasicAuth(c.user, c.pass)
	}
	if body != nil {
		request.ContentLength = size
	}
	request.Header.Set("User-Agent", "PandaLibrary")
	response, err := c.http.Do(request)
	if err != nil {
		return nil, fmt.Errorf("cloud %s %s: %w", method, ref, err)
	}
	return response, nil
}

// Put uploads one object. A non-2xx status is an error.
func (c *client) Put(ctx context.Context, ref string, body io.Reader, size int64) error {
	if err := c.ensureDir(ctx, ref); err != nil {
		return err
	}
	response, err := c.do(ctx, http.MethodPut, ref, body, size)
	if err != nil {
		return err
	}
	if response.StatusCode/100 != 2 {
		return failure("PUT", ref, response)
	}
	discard(response)
	return nil
}

// Head returns the stored object size. ErrHeadUnsupported means the bridge
// cannot report sizes and the caller should trust the PUT result.
func (c *client) Head(ctx context.Context, ref string) (int64, error) {
	response, err := c.do(ctx, http.MethodHead, ref, nil, 0)
	if err != nil {
		return 0, err
	}
	switch {
	case response.StatusCode == http.StatusOK:
		discard(response)
		if response.ContentLength < 0 {
			return 0, ErrHeadUnsupported
		}
		return response.ContentLength, nil
	case response.StatusCode == http.StatusNotFound || response.StatusCode == http.StatusGone:
		discard(response)
		return 0, ErrNotFound
	case response.StatusCode == http.StatusMethodNotAllowed || response.StatusCode == http.StatusNotImplemented:
		discard(response)
		return 0, ErrHeadUnsupported
	default:
		return 0, failure("HEAD", ref, response)
	}
}

// Get opens an object for streaming. The caller closes the body.
func (c *client) Get(ctx context.Context, ref string) (io.ReadCloser, int64, error) {
	response, err := c.do(ctx, http.MethodGet, ref, nil, 0)
	if err != nil {
		return nil, 0, err
	}
	if response.StatusCode != http.StatusOK {
		return nil, 0, failure("GET", ref, response)
	}
	return response.Body, response.ContentLength, nil
}

// Delete removes an object; a missing object is not an error.
func (c *client) Delete(ctx context.Context, ref string) error {
	response, err := c.do(ctx, http.MethodDelete, ref, nil, 0)
	if err != nil {
		return err
	}
	if response.StatusCode == http.StatusNotFound || response.StatusCode == http.StatusGone {
		discard(response)
		return nil
	}
	if response.StatusCode/100 != 2 {
		return failure("DELETE", ref, response)
	}
	discard(response)
	return nil
}

func discard(response *http.Response) {
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4<<10))
	_ = response.Body.Close()
}

// ensureDir creates every collection above ref. A WebDAV PUT never creates
// parents, so a server that follows the specification answers 409 for the first
// upload into a fresh directory.
//
// Ancestors are sliced out of the sanitized reference instead of being joined
// again, so no derived path can ever resolve outside the configured base.
func (c *client) ensureDir(ctx context.Context, ref string) error {
	clean, err := cleanRef(ref)
	if err != nil {
		return err
	}
	lastSlash := strings.LastIndex(clean, "/")
	if lastSlash < 0 {
		return nil
	}
	dir := clean[:lastSlash]
	c.mu.Lock()
	_, created := c.dirs[dir]
	c.mu.Unlock()
	if created {
		return nil
	}
	for index, char := range dir {
		if char != '/' {
			continue
		}
		if err := c.mkcol(ctx, dir[:index]); err != nil {
			return err
		}
	}
	if err := c.mkcol(ctx, dir); err != nil {
		return err
	}
	c.mu.Lock()
	c.dirs[dir] = struct{}{}
	c.mu.Unlock()
	return nil
}

// mkcol creates one collection. Existing collections answer 405, which RFC 4918
// defines as success for MKCOL.
func (c *client) mkcol(ctx context.Context, ref string) error {
	response, err := c.do(ctx, methodMkcol, ref, nil, 0)
	if err != nil {
		return err
	}
	switch response.StatusCode {
	case http.StatusCreated, http.StatusOK, http.StatusNoContent, http.StatusMethodNotAllowed:
		discard(response)
		return nil
	case http.StatusConflict, http.StatusForbidden, http.StatusNotFound:
		// Creating in order means a missing parent can only be the mount point
		// itself, which the operator has to create on the bridge.
		discard(response)
		return fmt.Errorf("cloud target is missing the collection for %q: create the mount %q on the bridge first", ref, c.base.Path)
	default:
		return failure(methodMkcol, ref, response)
	}
}

func failure(method, ref string, response *http.Response) error {
	snippet, _ := io.ReadAll(io.LimitReader(response.Body, 256))
	_ = response.Body.Close()
	message := strings.TrimSpace(string(snippet))
	if message == "" {
		return fmt.Errorf("cloud %s %s: unexpected status %d", method, ref, response.StatusCode)
	}
	return fmt.Errorf("cloud %s %s: unexpected status %d: %s", method, ref, response.StatusCode, message)
}

var errEmptyObject = errors.New("cloud object is empty")
