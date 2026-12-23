// Package call is the one outbound HTTP shape the vendor launchers share: send a body, read at
// most 1 MiB back. Each vendor decides the URL, headers, signing and how to read the answer.
package call

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
)

// HTTPDoer is satisfied by *http.Client.
type HTTPDoer interface {
	Do(*http.Request) (*http.Response, error)
}

// Do sends method url with body and headers. It returns the status and body; a non-2xx status is
// not an error here because some vendors put their error in the body.
func Do(ctx context.Context, h HTTPDoer, method, url string, body []byte, headers map[string]string) (int, []byte, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, rd)
	if err != nil {
		return 0, nil, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := h.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return resp.StatusCode, nil, fmt.Errorf("read response: %w", err)
	}
	return resp.StatusCode, raw, nil
}

// PostJSON is Do with method POST and Content-Type application/json.
func PostJSON(ctx context.Context, h HTTPDoer, url string, body []byte, headers map[string]string) (int, []byte, error) {
	hs := map[string]string{"Content-Type": "application/json"}
	for k, v := range headers {
		hs[k] = v
	}
	return Do(ctx, h, http.MethodPost, url, body, hs)
}
