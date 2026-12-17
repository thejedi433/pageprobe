// Package check evaluates declarative expectations against fetched pages.
package check

import (
	"encoding/json"
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/thejedi433/pageprobe/internal/probe"
)

// Expectation is one assertion applied to a probe result.
type Expectation struct {
	Type  string // status, contains, not_contains, regex, header, max_time
	Value string
}

// Check is a named set of expectations for one URL.
type Check struct {
	Name   string
	URL    string
	Expect []Expectation
}

// Failure records one unmet expectation.
type Failure struct {
	Expectation string `json:"expectation"`
	Detail      string `json:"detail"`
}

// Outcome is the pass/fail verdict for one check.
type Outcome struct {
	Check    Check
	Probe    *probe.Result
	FetchErr string
	Failures []Failure
}

// Pass reports whether the check had no fetch error and no failures.
func (o Outcome) Pass() bool { return o.FetchErr == "" && len(o.Failures) == 0 }

// ParseExpectation parses a CLI-style "type=value" string.
func ParseExpectation(spec string) (Expectation, error) {
	typ, val, ok := strings.Cut(spec, "=")
	if !ok {
		return Expectation{}, fmt.Errorf("expected type=value, got %q", spec)
	}
	switch typ {
	case "status", "contains", "not_contains", "regex", "header", "max_time":
	default:
		return Expectation{}, fmt.Errorf("unknown expectation type %q", typ)
	}
	if val == "" {
		return Expectation{}, fmt.Errorf("empty value for %q", typ)
	}
	if typ == "regex" {
		if _, err := regexp.Compile(val); err != nil {
			return Expectation{}, fmt.Errorf("bad regex: %w", err)
		}
	}
	return Expectation{Type: typ, Value: val}, nil
}

// LoadConfig parses JSON: {"checks":[{"name","url","expect":["status=200",...]}]}.
func LoadConfig(data []byte) ([]Check, error) {
	var raw struct {
		Checks []struct {
			Name   string   `json:"name"`
			URL    string   `json:"url"`
			Expect []string `json:"expect"`
		} `json:"checks"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	var out []Check
	for i, c := range raw.Checks {
		if c.URL == "" {
			return nil, fmt.Errorf("check %d: url required", i)
		}
		ch := Check{Name: c.Name, URL: c.URL}
		if ch.Name == "" {
			ch.Name = fmt.Sprintf("check-%d", i+1)
		}
		for _, spec := range c.Expect {
			e, err := ParseExpectation(spec)
			if err != nil {
				return nil, fmt.Errorf("check %s: %w", ch.Name, err)
			}
			ch.Expect = append(ch.Expect, e)
		}
		out = append(out, ch)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("config contains no checks")
	}
	return out, nil
}

// Run evaluates all expectations for one check against its result.
func Run(ch Check, res *probe.Result) Outcome {
	o := Outcome{Check: ch, Probe: res}
	text := textBody(res)
	for _, e := range ch.Expect {
		if f, bad := evaluate(e, res, text); bad {
			o.Failures = append(o.Failures, *f)
		}
	}
	return o
}

// textBody returns the body for text assertions; HTML bodies get an
// entity-unescaped variant appended so expectations match either form.
func textBody(res *probe.Result) string {
	raw := string(res.Body)
	if strings.Contains(strings.ToLower(res.ContentType), "html") {
		return raw + "\x00" + html.UnescapeString(raw)
	}
	return raw
}

// matchStatus interprets value as an exact code or an inclusive range "200-299".
func matchStatus(spec string, got int) (bool, error) {
	if lo, hi, ok := strings.Cut(spec, "-"); ok {
		l, err1 := strconv.Atoi(strings.TrimSpace(lo))
		h, err2 := strconv.Atoi(strings.TrimSpace(hi))
		if err1 != nil || err2 != nil || l > h {
			return false, fmt.Errorf("invalid status range %q", spec)
		}
		return got >= l && got <= h, nil
	}
	want, err := strconv.Atoi(spec)
	if err != nil {
		return false, fmt.Errorf("invalid status %q", spec)
	}
	return got == want, nil
}

func evaluate(e Expectation, res *probe.Result, text string) (*Failure, bool) {
	label := e.Type + "=" + e.Value
	switch e.Type {
	case "status":
		ok, err := matchStatus(e.Value, res.StatusCode)
		if err != nil {
			return &Failure{label, err.Error()}, true
		}
		if !ok {
			return &Failure{label, fmt.Sprintf("got %d", res.StatusCode)}, true
		}
	case "contains":
		if !strings.Contains(text, e.Value) {
			return &Failure{label, "substring not found"}, true
		}
	case "not_contains":
		if strings.Contains(text, e.Value) {
			return &Failure{label, "forbidden substring found"}, true
		}
	case "regex":
		re, err := regexp.Compile(e.Value)
		if err != nil {
			return &Failure{label, fmt.Sprintf("invalid regex: %v", err)}, true
		}
		if !re.MatchString(text) {
			return &Failure{label, "pattern not found"}, true
		}
	case "header":
		name, want, ok := strings.Cut(e.Value, ":")
		if !ok {
			return &Failure{label, `header expects "Name: value"`}, true
		}
		got := res.Headers.Get(strings.TrimSpace(name))
		if !strings.EqualFold(strings.TrimSpace(got), strings.TrimSpace(want)) {
			return &Failure{label, fmt.Sprintf("got %q", got)}, true
		}
	case "max_time":
		ms, err := strconv.ParseFloat(e.Value, 64)
		if err != nil || ms < 0 {
			return &Failure{label, "not a non-negative number of milliseconds"}, true
		}
		if res.Duration > time.Duration(ms*float64(time.Millisecond)) {
			return &Failure{label, fmt.Sprintf("took %s", res.Duration.Round(time.Millisecond))}, true
		}
	default:
		return &Failure{label, "unknown expectation type"}, true
	}
	return nil, false
}
