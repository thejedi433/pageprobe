// Package probe fetches HTTP/HTTPS pages and returns bounded response bodies.
package probe

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// DefaultMaxBytes caps how much of a page is read (32 MiB).
const DefaultMaxBytes int64 = 32 << 20

// Options configure a Prober.
type Options struct {
	Timeout        time.Duration // per-request deadline, default 10s
	MaxBytes       int64         // body read cap, default DefaultMaxBytes
	FollowRedirect bool          // follow redirects (default: not, report them)
	Insecure       bool          // skip TLS verification
	CAFile         string        // extra trusted CA bundle (PEM)
	Header         http.Header   // extra request headers
	UserAgent      string        // User-Agent header value
}

// Result is the outcome of one fetch.
type Result struct {
	URL         string
	StatusCode  int
	ContentType string
	Headers     http.Header
	Body        []byte
	Truncated   bool
	Duration    time.Duration
}

// Prober performs fetches with configured transport.
type Prober struct {
	client *http.Client
	opts   Options
}

// New builds a Prober from options.
func New(opts Options) (*Prober, error) {
	if opts.Timeout <= 0 {
		opts.Timeout = 10 * time.Second
	}
	if opts.MaxBytes <= 0 {
		opts.MaxBytes = DefaultMaxBytes
	}
	if opts.UserAgent == "" {
		opts.UserAgent = "pageprobe/1.0"
	}
	tlsCfg := &tls.Config{InsecureSkipVerify: opts.Insecure} // #nosec G402 -- explicit operator opt-in flag
	if opts.CAFile != "" {
		pem, err := os.ReadFile(opts.CAFile)
		if err != nil {
			return nil, fmt.Errorf("read CA file: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("no certificates found in %s", opts.CAFile)
		}
		tlsCfg.RootCAs = pool
	}
	tr := &http.Transport{TLSClientConfig: tlsCfg}
	client := &http.Client{
		Timeout:   opts.Timeout,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if !opts.FollowRedirect {
				return http.ErrUseLastResponse
			}
			if len(via) >= 10 {
				return errors.New("too many redirects")
			}
			return nil
		},
	}
	return &Prober{client: client, opts: opts}, nil
}

// Fetch retrieves url and returns a bounded body result.
func (p *Prober) Fetch(ctx context.Context, url string) (*Result, error) {
	if !strings.Contains(url, "://") {
		url = "https://" + url
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("User-Agent", p.opts.UserAgent)
	for k, vs := range p.opts.Header {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	start := time.Now()
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	limited := io.LimitReader(resp.Body, p.opts.MaxBytes+1)
	body, err := io.ReadAll(limited)
	if err != nil {
		return nil, fmt.Errorf("read body: %w", err)
	}
	truncated := false
	if int64(len(body)) > p.opts.MaxBytes {
		body = body[:p.opts.MaxBytes]
		truncated = true
	}
	return &Result{
		URL:         resp.Request.URL.String(),
		StatusCode:  resp.StatusCode,
		ContentType: resp.Header.Get("Content-Type"),
		Headers:     resp.Header,
		Body:        body,
		Truncated:   truncated,
		Duration:    time.Since(start),
	}, nil
}
