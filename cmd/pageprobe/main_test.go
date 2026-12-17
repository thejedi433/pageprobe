package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thejedi433/pageprobe/internal/check"
	"github.com/thejedi433/pageprobe/internal/probe"
)

func TestRunPassExit0(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "welcome café &amp; more")
	}))
	defer srv.Close()

	var out, errOut bytes.Buffer
	code := run([]string{"-quiet", "-expect", "status=200", "-expect", "contains=welcome", srv.URL}, &out, &errOut)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (out=%s err=%s)", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "1 passed") {
		t.Errorf("summary = %q", out.String())
	}
}

func TestRunExpectationFailExit1(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "healthy")
	}))
	defer srv.Close()

	var out, errOut bytes.Buffer
	code := run([]string{"-quiet", "-expect", "contains=DEPLOY_FAILED", srv.URL}, &out, &errOut)
	if code != 1 {
		t.Fatalf("exit = %d, want 1", code)
	}
	if !strings.Contains(out.String(), "1 failed") {
		t.Errorf("summary = %q", out.String())
	}
}

func TestRunFetchErrorExit2(t *testing.T) {
	// closed port -> connection refused -> fetch error -> exit 2
	var out, errOut bytes.Buffer
	code := run([]string{"-quiet", "-timeout", "2s", "http://127.0.0.1:1"}, &out, &errOut)
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (out=%s err=%s)", code, out.String(), errOut.String())
	}
}

func TestRunConfigFile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"status":"ok"}`)
	}))
	defer srv.Close()

	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "checks.json")
	cfg := fmt.Sprintf(`{"checks":[{"name":"api","url":%q,"expect":["status=200-299","contains=ok","max_time=5000"]}]}`, srv.URL)
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	code := run([]string{"-config", cfgPath, "-json"}, &out, io.Discard)
	if code != 0 {
		t.Fatalf("exit = %d (out=%s)", code, out.String())
	}
	var sum struct {
		ExitCode int `json:"exit_code"`
		Results  []struct {
			Name string `json:"name"`
			Pass bool   `json:"pass"`
		} `json:"results"`
	}
	if err := json.Unmarshal(out.Bytes(), &sum); err != nil {
		t.Fatalf("json parse: %v\n%s", err, out.String())
	}
	if sum.ExitCode != 0 || len(sum.Results) != 1 || sum.Results[0].Name != "api" || !sum.Results[0].Pass {
		t.Errorf("unexpected summary: %s", out.String())
	}
}

func TestRunConfigErrors(t *testing.T) {
	var out bytes.Buffer
	if code := run([]string{"-config", "/nonexistent/file.json"}, &out, io.Discard); code != 3 {
		t.Errorf("missing config: exit=%d", code)
	}
	if code := run([]string{"-config", "x", "http://y"}, &out, io.Discard); code != 3 {
		t.Errorf("config+args: exit=%d", code)
	}
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.json")
	os.WriteFile(bad, []byte("{not json"), 0o600)
	if code := run([]string{"-config", bad}, &out, io.Discard); code != 3 {
		t.Errorf("bad json: exit=%d", code)
	}
}

func TestRunFlagValidation(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"-parallel", "0", "http://x"}, &out, &errOut); code != 3 {
		t.Errorf("parallel=0: exit=%d", code)
	}
	if code := run([]string{"-parallel", "33", "http://x"}, &out, &errOut); code != 3 {
		t.Errorf("parallel=33: exit=%d", code)
	}
	if code := run(nil, &out, &errOut); code != 3 {
		t.Errorf("no args: exit=%d (usage should print)", code)
	}
	if !strings.Contains(errOut.String(), "usage") {
		t.Error("usage not printed for empty args")
	}
	if code := run([]string{"-expect", "bogus=x", "http://x"}, &out, &errOut); code != 3 {
		t.Errorf("bad expectation: exit=%d", code)
	}
	if code := run([]string{"-header", "nocolon", "http://x"}, &out, &errOut); code != 3 {
		t.Errorf("bad header: exit=%d", code)
	}
	if code := run([]string{"-ca", "/nonexistent.pem", "http://x"}, &out, &errOut); code != 3 {
		t.Errorf("bad ca: exit=%d", code)
	}
	if code := run([]string{"-nope", "http://x"}, &out, &errOut); code != 3 {
		t.Errorf("unknown flag: exit=%d", code)
	}
}

func TestRunHeadersAndJSONOutput(t *testing.T) {
	var gotHeader string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeader = r.Header.Get("X-Token")
		fmt.Fprint(w, "ok")
	}))
	defer srv.Close()

	var out bytes.Buffer
	code := run([]string{"-json", "-header", "X-Token: abc123", "-expect", "status=200", srv.URL}, &out, io.Discard)
	if code != 0 {
		t.Fatalf("exit=%d", code)
	}
	if gotHeader != "abc123" {
		t.Errorf("server saw X-Token=%q", gotHeader)
	}
}

func TestParseHeaderList(t *testing.T) {
	if h := parseHeaderList([]string{"A: b"}); h["A"][0] != "b" {
		t.Errorf("basic: %+v", h)
	}
	if h := parseHeaderList([]string{"novalue"}); h != nil {
		t.Error("expected nil for no-colon")
	}
	if h := parseHeaderList([]string{": x"}); h != nil {
		t.Error("expected nil for empty name")
	}
}

func TestRunChecksCancellationBranch(t *testing.T) {
	p, _ := probe.New(probe.Options{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	ocs := runChecks(ctx, p, []check.Check{{Name: "a", URL: "http://127.0.0.1:1"}}, 1, false, io.Discard)
	if len(ocs) != 1 || ocs[0].FetchErr != "cancelled" {
		t.Errorf("cancelled branch: %+v", ocs)
	}
}

func TestRunTableProgressToStderr(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "body text")
	}))
	defer srv.Close()

	var out, errOut bytes.Buffer
	code := run([]string{"-expect", "contains=body", srv.URL}, &out, &errOut)
	if code != 0 {
		t.Fatalf("exit=%d", code)
	}
	if !strings.Contains(errOut.String(), "probing") {
		t.Error("progress line missing from stderr")
	}
	if !strings.Contains(out.String(), "PASS") {
		t.Error("table output missing PASS")
	}
}

func TestStringListFlag(t *testing.T) {
	var s stringList
	s.Set("a")
	s.Set("b")
	if s.String() != "a,b" {
		t.Errorf("String()=%q", s.String())
	}
	_ = time.Second
}
