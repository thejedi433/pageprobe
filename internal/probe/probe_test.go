package probe

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFetchBasic(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ua := r.Header.Get("User-Agent"); ua != "probe-test" {
			t.Errorf("UA = %q", ua)
		}
		if r.Header.Get("X-Test") != "yes" {
			t.Errorf("custom header missing")
		}
		fmt.Fprint(w, "hello body")
	}))
	defer srv.Close()

	p, err := New(Options{UserAgent: "probe-test", Header: http.Header{"X-Test": {"yes"}}})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	res, err := p.Fetch(context.Background(), srv.URL)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if res.StatusCode != 200 {
		t.Errorf("status = %d", res.StatusCode)
	}
	if string(res.Body) != "hello body" {
		t.Errorf("body = %q", res.Body)
	}
	if res.Truncated {
		t.Error("unexpected truncation")
	}
	if res.Headers == nil || res.Headers.Get("Content-Type") == "" {
		t.Error("headers not captured")
	}
}

func TestFetchMaxBytesTruncation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(strings.Repeat("x", 5000)))
	}))
	defer srv.Close()

	p, _ := New(Options{MaxBytes: 100})
	res, err := p.Fetch(context.Background(), srv.URL)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if !res.Truncated {
		t.Error("expected truncated=true")
	}
	if int64(len(res.Body)) != 100 {
		t.Errorf("body len = %d, want 100", len(res.Body))
	}
}

func TestFetchRedirectDefaultNoFollow(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/final" {
			fmt.Fprint(w, "final")
			return
		}
		http.Redirect(w, r, "/final", http.StatusFound)
	}))
	defer srv.Close()

	p, _ := New(Options{})
	res, err := p.Fetch(context.Background(), srv.URL)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if res.StatusCode != http.StatusFound {
		t.Errorf("status = %d, want 302 (should not follow by default)", res.StatusCode)
	}

	pf, _ := New(Options{FollowRedirect: true})
	res, err = pf.Fetch(context.Background(), srv.URL)
	if err != nil {
		t.Fatalf("follow Fetch: %v", err)
	}
	if res.StatusCode != 200 || string(res.Body) != "final" {
		t.Errorf("follow: status=%d body=%q", res.StatusCode, res.Body)
	}
}

func TestFetchHTTPSSchemeDefault(t *testing.T) {
	// Bare host gets https:// prefix; against a plain http server this must
	// fail at TLS handshake, proving the prefix was applied.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")

	p, _ := New(Options{Timeout: 2 * time.Second})
	if _, err := p.Fetch(context.Background(), host); err == nil {
		t.Fatal("expected TLS handshake failure on bare-host against http server")
	}
}

func TestFetchContextCancellation(t *testing.T) {
	block := make(chan struct{})
	defer close(block)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-block
	}))
	defer srv.Close()

	p, _ := New(Options{Timeout: 30 * time.Second})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := p.Fetch(ctx, srv.URL); err == nil {
		t.Fatal("expected error on cancelled context")
	}
}

func TestNewBadCAFile(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "nope.pem")
	if _, err := New(Options{CAFile: missing}); err == nil {
		t.Fatal("expected error for missing CA file")
	}
	garbage := filepath.Join(dir, "bad.pem")
	if err := os.WriteFile(garbage, []byte("not a cert"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := New(Options{CAFile: garbage}); err == nil {
		t.Fatal("expected error for CA file with no certs")
	}
}

func TestNewDefaults(t *testing.T) {
	p, err := New(Options{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if p.opts.Timeout != 10*time.Second {
		t.Errorf("default timeout = %v", p.opts.Timeout)
	}
	if p.opts.MaxBytes != DefaultMaxBytes {
		t.Errorf("default maxbytes = %d", p.opts.MaxBytes)
	}
	if p.opts.UserAgent != "pageprobe/1.0" {
		t.Errorf("default UA = %q", p.opts.UserAgent)
	}
}

func TestFetchInvalidURL(t *testing.T) {
	p, _ := New(Options{})
	// space in host makes http.NewRequestWithContext fail
	if _, err := p.Fetch(context.Background(), "ht tp://exa mple"); err == nil {
		t.Fatal("expected error for invalid URL")
	}
}
