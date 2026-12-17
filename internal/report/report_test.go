package report

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/thejedi433/pageprobe/internal/check"
	"github.com/thejedi433/pageprobe/internal/probe"
)

func outcome(name string, pass bool, fetchErr string, failures ...check.Failure) check.Outcome {
	o := check.Outcome{
		Check:    check.Check{Name: name, URL: "https://" + name},
		FetchErr: fetchErr,
		Failures: failures,
	}
	res := &probe.Result{StatusCode: 200, Duration: 12 * time.Millisecond}
	o.Probe = res
	if !pass && fetchErr == "" && len(failures) == 0 {
		o.FetchErr = "forced"
	}
	return o
}

func TestBuildExitCodes(t *testing.T) {
	// precedence: fetch error (2) > expectation failure (1) > all pass (0)
	cases := []struct {
		name     string
		outcomes []check.Outcome
		want     int
	}{
		{"all pass", []check.Outcome{
			outcome("a", true, ""),
			outcome("b", true, ""),
		}, 0},
		{"expectation fail", []check.Outcome{
			outcome("a", true, ""),
			outcome("b", false, "", check.Failure{Expectation: "status=500", Detail: "got 200"}),
		}, 1},
		{"fetch error wins", []check.Outcome{
			outcome("a", false, "", check.Failure{Expectation: "contains", Detail: "x"}),
			outcome("b", false, "dial tcp: refused"),
		}, 2},
		{"empty", nil, 0},
	}
	for _, c := range cases {
		s := Build(c.outcomes, time.Now())
		if s.ExitCode != c.want {
			t.Errorf("%s: exit=%d want %d", c.name, s.ExitCode, c.want)
		}
	}
}

func TestBuildCounts(t *testing.T) {
	s := Build([]check.Outcome{
		outcome("p", true, ""),
		outcome("f", false, "", check.Failure{Expectation: "contains=zzz", Detail: "substring not found"}),
		outcome("e", false, "TLS handshake timeout"),
	}, time.Now())
	if s.Total != 3 || s.Passed != 1 || s.Failed != 1 || s.Errors != 1 {
		t.Errorf("counts: %+v", s)
	}
	if len(s.Results) != 3 {
		t.Fatalf("results len = %d", len(s.Results))
	}
	if s.Results[2].FetchErr == "" || s.Results[2].Pass {
		t.Error("error row wrong")
	}
	if s.DurationMS < 0 {
		t.Error("negative duration")
	}
}

func TestJSONRoundTrip(t *testing.T) {
	s := Build([]check.Outcome{outcome("a", true, "")}, time.Now())
	var buf bytes.Buffer
	if err := JSON(&buf, s); err != nil {
		t.Fatalf("JSON: %v", err)
	}
	var got Summary
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got.ExitCode != s.ExitCode || got.Total != s.Total || got.Results[0].Name != "a" {
		t.Errorf("roundtrip mismatch: %+v", got)
	}
}

func TestTableOutput(t *testing.T) {
	s := Build([]check.Outcome{
		outcome("home", true, ""),
		outcome("bad", false, "", check.Failure{Expectation: "status=200", Detail: "got 503"}, check.Failure{Expectation: "contains=x", Detail: "substring not found"}),
		outcome("dead", false, "no such host"),
	}, time.Now())
	var buf bytes.Buffer
	Table(&buf, s)
	out := buf.String()
	for _, want := range []string{"PASS", "FAIL", "ERROR", "home", "status=200 (got 503)", "no such host", "1 passed, 1 failed, 1 errors"} {
		if !strings.Contains(out, want) {
			t.Errorf("table missing %q:\n%s", want, out)
		}
	}
	// column header alignment sanity: NAME header row present
	if !strings.Contains(out, "NAME") || !strings.Contains(out, "DETAIL") {
		t.Errorf("missing headers:\n%s", out)
	}
}

func TestTableNamesLongerThanHeader(t *testing.T) {
	// width growth branch: name/url longer than default header widths
	s := Build([]check.Outcome{outcome("a-very-long-check-name", true, "")}, time.Now())
	var buf bytes.Buffer
	Table(&buf, s)
	if !strings.Contains(buf.String(), "a-very-long-check-name") {
		t.Error("long name missing")
	}
}
