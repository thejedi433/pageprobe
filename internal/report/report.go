// Package report renders check outcomes as a table or JSON.
package report

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/thejedi433/pageprobe/internal/check"
)

// Summary aggregates all outcomes and the Nagios exit code.
type Summary struct {
	RunAt      time.Time    `json:"run_at"`
	DurationMS int64        `json:"duration_ms"`
	Total      int          `json:"total"`
	Passed     int          `json:"passed"`
	Failed     int          `json:"failed"`
	Errors     int          `json:"errors"`
	ExitCode   int          `json:"exit_code"`
	Results    []ResultJSON `json:"results"`
}

// ResultJSON is one check's serialized outcome.
type ResultJSON struct {
	Name       string          `json:"name"`
	URL        string          `json:"url"`
	StatusCode int             `json:"status_code,omitempty"`
	DurationMS int64           `json:"duration_ms"`
	Pass       bool            `json:"pass"`
	FetchErr   string          `json:"fetch_error,omitempty"`
	Failures   []check.Failure `json:"failures,omitempty"`
	Truncated  bool            `json:"truncated,omitempty"`
}

// Build converts outcomes into a Summary. A fetch error counts as an error;
// a reachable page with unmet expectations counts as failed. Exit code:
// 0 all pass, 1 expectation failures, 2 any fetch error (Nagios-style
// convention used across the probe fleet: unreachable is critical).
func Build(outcomes []check.Outcome, started time.Time) Summary {
	s := Summary{RunAt: started.UTC(), Total: len(outcomes)}
	for _, o := range outcomes {
		r := ResultJSON{Name: o.Check.Name, URL: o.Check.URL, Pass: o.Pass()}
		if o.Probe != nil {
			r.StatusCode = o.Probe.StatusCode
			r.DurationMS = o.Probe.Duration.Milliseconds()
			r.Truncated = o.Probe.Truncated
		}
		if o.FetchErr != "" {
			r.FetchErr = o.FetchErr
			s.Errors++
		} else if len(o.Failures) > 0 {
			r.Failures = o.Failures
			s.Failed++
		} else {
			s.Passed++
		}
		s.Results = append(s.Results, r)
	}
	switch {
	case s.Errors > 0:
		s.ExitCode = 2
	case s.Failed > 0:
		s.ExitCode = 1
	default:
		s.ExitCode = 0
	}
	s.DurationMS = time.Since(started).Milliseconds()
	return s
}

// JSON writes the summary as indented JSON.
func JSON(w io.Writer, s Summary) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(s)
}

// Table writes a human-readable report.
func Table(w io.Writer, s Summary) {
	nameW := 4
	urlW := 3
	for _, r := range s.Results {
		if len(r.Name) > nameW {
			nameW = len(r.Name)
		}
		if len(r.URL) > urlW {
			urlW = len(r.URL)
		}
	}
	fmt.Fprintf(w, "%-*s  %-*s  %-7s %8s  %s\n", nameW, "NAME", urlW, "URL", "RESULT", "TIME", "DETAIL")
	for _, r := range s.Results {
		result := "PASS"
		switch {
		case r.FetchErr != "":
			result = "ERROR"
		case !r.Pass:
			result = "FAIL"
		}
		detail := ""
		switch {
		case r.FetchErr != "":
			detail = r.FetchErr
		case len(r.Failures) > 0:
			parts := make([]string, 0, len(r.Failures))
			for _, f := range r.Failures {
				parts = append(parts, fmt.Sprintf("%s (%s)", f.Expectation, f.Detail))
			}
			detail = strings.Join(parts, "; ")
		default:
			detail = fmt.Sprintf("status=%d", r.StatusCode)
		}
		fmt.Fprintf(w, "%-*s  %-*s  %-7s %7dms  %s\n", nameW, r.Name, urlW, r.URL, result, r.DurationMS, detail)
	}
	fmt.Fprintf(w, "\n%d passed, %d failed, %d errors (%s)\n",
		s.Passed, s.Failed, s.Errors, time.Duration(s.DurationMS)*time.Millisecond)
}
