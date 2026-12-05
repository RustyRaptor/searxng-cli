// Package fetch performs bounded, credential-free HTTP(S) GET requests.
package fetch

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// MaxBody is the largest accepted response body in bytes.
const MaxBody = 8_000_000

// Response is a successful (2xx) response.
type Response struct {
	Body        []byte
	ContentType string
	FinalURL    string // URL after redirects
}

// StatusError is a non-2xx HTTP response; the server was reachable.
type StatusError struct{ Code int }

func (e *StatusError) Error() string { return fmt.Sprintf("HTTP %d", e.Code) }

// CheckURL accepts only absolute HTTP(S) URLs without embedded credentials.
func CheckURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
		return nil, fmt.Errorf("expected HTTP(S) URL without embedded credentials")
	}
	return u, nil
}

// Get fetches target with a 30 s timeout, at most 10 redirects (each checked
// with CheckURL) and an 8 MB body limit. Errors never include response bodies.
func Get(target string) (*Response, error) {
	if _, err := CheckURL(target); err != nil {
		return nil, err
	}
	req, err := http.NewRequest(http.MethodGet, target, nil)
	if err != nil {
		return nil, fmt.Errorf("invalid request")
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; SearXNGCLI/1.0)")
	req.Header.Set("Accept", "application/json,text/html,text/plain")
	client := &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return fmt.Errorf("too many redirects")
		}
		_, err := CheckURL(req.URL.String())
		return err
	}}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed (check connectivity and timeout)")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &StatusError{Code: resp.StatusCode}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxBody+1))
	if err != nil {
		return nil, fmt.Errorf("cannot read response")
	}
	if len(body) > MaxBody {
		return nil, fmt.Errorf("response exceeds 8 MB")
	}
	return &Response{Body: body, ContentType: resp.Header.Get("Content-Type"), FinalURL: resp.Request.URL.String()}, nil
}
