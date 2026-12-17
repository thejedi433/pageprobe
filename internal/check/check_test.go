package check

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/thejedi433/pageprobe/internal/probe"
)

func result(status int, ctype string, body string) *probe.Result {
	return &probe.Result{
		StatusCode:  status,
		ContentType: ctype,
		Headers:     http.Header{"Content-Type": {ctype}, "Server": {"testsvr/1.0"}},
		Body:        []byte(body),
		Duration:    50 * time.Millisecond,
	}
}

func runOne(t *testing.T, e Expectation, res *probe.Result) []Failure {
	t.Helper()
	o := Run(Check{Name: "x", URL: "u", Expect: []Expectation{e}}, res)
	return o.Failures
}

func TestStatusExact(t *testing.T) {
	if f := runOne(t, Expectation{"status", "200"}, result(200, "text/plain", "")); len(f) != 0 {
		t.Errorf("want pass, got %v", f)
	}
	if f := runOne(t, Expectation{"status", "200"}, result(404, "text/plain", "")); len(f) != 1 {
		t.Errorf("want fail, got %v", f)
	}
}

func TestStatusRange(t *testing.T) {
	if f := runOne(t, Expectation{"status", "200-299"}, result(204, "text/plain", "")); len(f) != 0 {
		t.Errorf("range: want pass, got %v", f)
	}
	if f := runOne(t, Expectation{"status", "200-299"}, result(301, "text/plain", "")); len(f) != 1 {
		t.Errorf("range: want fail, got %v", f)
	}
	// spaces tolerated, inverted range is an error-failure
	if f := runOne(t, Expectation{"status", "200 - 299"}, result(250, "text/plain", "")); len(f) != 0 {
		t.Errorf("range spaces: want pass, got %v", f)
	}
	if f := runOne(t, Expectation{"status", "400-200"}, result(250, "text/plain", "")); len(f) != 1 ||
		!strings.Contains(f[0].Detail, "invalid") {
		t.Errorf("inverted range: want invalid failure, got %v", f)
	}
	if f := runOne(t, Expectation{"status", "abc"}, result(200, "text/plain", "")); len(f) != 1 {
		t.Errorf("non-numeric status: want fail, got %v", f)
	}
	if f := runOne(t, Expectation{"status", "20x-30x"}, result(250, "text/plain", "")); len(f) != 1 {
		t.Errorf("garbage range: want fail, got %v", f)
	}
}

func TestContainsAndNotContains(t *testing.T) {
	res := result(200, "application/json", `{"ok":true}`)
	if f := runOne(t, Expectation{"contains", "true"}, res); len(f) != 0 {
		t.Errorf("contains: want pass, got %v", f)
	}
	if f := runOne(t, Expectation{"contains", "false"}, res); len(f) != 1 {
		t.Errorf("contains: want fail, got %v", f)
	}
	if f := runOne(t, Expectation{"not_contains", "false"}, res); len(f) != 0 {
		t.Errorf("not_contains: want pass, got %v", f)
	}
	if f := runOne(t, Expectation{"not_contains", "true"}, res); len(f) != 1 {
		t.Errorf("not_contains: want fail, got %v", f)
	}
}

func TestHTMLEntityUnescapeMatching(t *testing.T) {
	res := result(200, "text/html; charset=utf-8", "<p>caf&eacute; menu</p>")
	if f := runOne(t, Expectation{"contains", "café"}, res); len(f) != 0 {
		t.Errorf("want entity-unescaped match, got %v", f)
	}
	// raw form still matches
	if f := runOne(t, Expectation{"contains", "caf&eacute;"}, res); len(f) != 0 {
		t.Errorf("want raw match, got %v", f)
	}
	// not_contains must see BOTH forms: entity in body forbids the decoded string
	if f := runOne(t, Expectation{"not_contains", "café"}, res); len(f) != 1 {
		t.Errorf("not_contains should catch decoded hit, got %v", f)
	}
	// non-HTML content type is not unescaped
	plain := result(200, "text/plain", "caf&eacute;")
	if f := runOne(t, Expectation{"contains", "café"}, plain); len(f) != 1 {
		t.Errorf("text/plain must not unescape, got %v", f)
	}
}

func TestRegex(t *testing.T) {
	res := result(200, "text/html", "<title>Deploy 42 done</title>")
	if f := runOne(t, Expectation{"regex", `Deploy \d+ done`}, res); len(f) != 0 {
		t.Errorf("regex: want pass, got %v", f)
	}
	if f := runOne(t, Expectation{"regex", `Deploy \d+ failed`}, res); len(f) != 1 {
		t.Errorf("regex: want fail, got %v", f)
	}
}

func TestHeader(t *testing.T) {
	res := result(200, "text/html", "")
	if f := runOne(t, Expectation{"header", "Server: testsvr/1.0"}, res); len(f) != 0 {
		t.Errorf("header: want pass, got %v", f)
	}
	if f := runOne(t, Expectation{"header", "server:TESTSVR/1.0"}, res); len(f) != 0 {
		t.Errorf("header: want case-insensitive pass, got %v", f)
	}
	if f := runOne(t, Expectation{"header", "Server: other"}, res); len(f) != 1 {
		t.Errorf("header: want fail, got %v", f)
	}
	if f := runOne(t, Expectation{"header", "NoColon"}, res); len(f) != 1 ||
		!strings.Contains(f[0].Detail, "Name") {
		t.Errorf("header without colon: want usage error, got %v", f)
	}
}

func TestMaxTime(t *testing.T) {
	res := result(200, "text/plain", "") // 50ms
	if f := runOne(t, Expectation{"max_time", "100"}, res); len(f) != 0 {
		t.Errorf("max_time: want pass, got %v", f)
	}
	if f := runOne(t, Expectation{"max_time", "10"}, res); len(f) != 1 {
		t.Errorf("max_time: want fail, got %v", f)
	}
	if f := runOne(t, Expectation{"max_time", "50.5"}, res); len(f) != 0 {
		t.Errorf("max_time float: want pass, got %v", f)
	}
	if f := runOne(t, Expectation{"max_time", "-5"}, res); len(f) != 1 {
		t.Errorf("max_time negative: want fail, got %v", f)
	}
	if f := runOne(t, Expectation{"max_time", "abc"}, res); len(f) != 1 {
		t.Errorf("max_time garbage: want fail, got %v", f)
	}
}

func TestMultipleFailuresAllReported(t *testing.T) {
	ch := Check{Name: "n", URL: "u", Expect: []Expectation{
		{"status", "500"}, {"contains", "nope"},
	}}
	o := Run(ch, result(200, "text/plain", "yes"))
	if len(o.Failures) != 2 {
		t.Errorf("want 2 failures, got %v", o.Failures)
	}
	if o.Pass() {
		t.Error("Pass() must be false")
	}
}

func TestParseExpectation(t *testing.T) {
	valid := []string{"status=200", "status=200-299", "contains=a", "not_contains=b",
		"regex=x.*y", "header=A: b", "max_time=100"}
	for _, v := range valid {
		if _, err := ParseExpectation(v); err != nil {
			t.Errorf("ParseExpectation(%q): %v", v, err)
		}
	}
	invalid := []string{"nonsense", "unknown=x", "=x", "status=", "regex=[unclosed", "max_time"}
	for _, v := range invalid {
		if _, err := ParseExpectation(v); err == nil {
			t.Errorf("ParseExpectation(%q): want error", v)
		}
	}
}

func TestLoadConfig(t *testing.T) {
	good := []byte(`{"checks":[{"name":"home","url":"https://example.com","expect":["status=200","contains=Example"]},
		{"url":"https://other.example"}]}`)
	cs, err := LoadConfig(good)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if len(cs) != 2 || cs[0].Name != "home" || len(cs[0].Expect) != 2 {
		t.Fatalf("unexpected: %+v", cs)
	}
	if cs[1].Name != "check-2" {
		t.Errorf("auto-name = %q", cs[1].Name)
	}

	cases := []string{
		`not json`,
		`{"checks":[]}`,
		`{"checks":[{"expect":["status=200"]}]}`, // missing url
		`{"checks":[{"url":"u","expect":["bogus=x"]}]}`,             // bad expectation
		`{"checks":[{"url":"u","expect":["status=200","nourl"]} ]}`, // malformed spec
	}
	for _, c := range cases {
		if _, err := LoadConfig([]byte(c)); err == nil {
			t.Errorf("LoadConfig(%s): want error", c)
		}
	}
}

func TestOutcomePassWithFetchErr(t *testing.T) {
	o := Outcome{Check: Check{Name: "n"}, FetchErr: "boom"}
	if o.Pass() {
		t.Error("fetch error must not pass")
	}
}
