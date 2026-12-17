// Command pageprobe checks web pages against declarative content and
// header expectations, with Nagios-style exit codes for cron/CI alerting.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/thejedi433/pageprobe/internal/check"
	"github.com/thejedi433/pageprobe/internal/probe"
	"github.com/thejedi433/pageprobe/internal/report"
)

type stringList []string

func (s *stringList) String() string     { return strings.Join(*s, ",") }
func (s *stringList) Set(v string) error { *s = append(*s, v); return nil }

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("pageprobe", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		expect   stringList
		header   stringList
		cfg      = fs.String("config", "", "JSON config file with checks (mutually exclusive with URL args)")
		timeout  = fs.Duration("timeout", 10*time.Second, "per-request timeout")
		maxBytes = fs.Int64("max-bytes", probe.DefaultMaxBytes, "max body bytes to read")
		parallel = fs.Int("parallel", 8, "concurrent fetches (1-32)")
		insecure = fs.Bool("insecure", false, "skip TLS certificate verification")
		caFile   = fs.String("ca", "", "PEM file with extra trusted CA certificates")
		follow   = fs.Bool("follow", false, "follow redirects instead of reporting the redirect response")
		jsonOut  = fs.Bool("json", false, "emit JSON report")
		quiet    = fs.Bool("quiet", false, "only print the summary line")
		ua       = fs.String("user-agent", "pageprobe/1.0", "User-Agent header")
	)
	fs.Var(&expect, "expect", "expectation type=value (repeatable): status, contains, not_contains, regex, header, max_time")
	fs.Var(&header, "header", "extra request header Name:value (repeatable)")
	fs.Usage = func() {
		fmt.Fprintf(stderr, "usage: pageprobe [-expect spec]... [-config file] url...\n\nChecks web pages against expectations; exit codes: 0 ok, 1 expectation failures, 2 fetch errors, 3 usage error.\n\n")
		fs.PrintDefaults()
	}

	if err := fs.Parse(args); err != nil {
		return 3
	}
	urls := fs.Args()
	if *cfg != "" && len(urls) > 0 {
		fmt.Fprintln(stderr, "error: -config and URL arguments are mutually exclusive")
		return 3
	}
	if *parallel < 1 || *parallel > 32 {
		fmt.Fprintln(stderr, "error: -parallel must be 1-32")
		return 3
	}

	var checks []check.Check
	if *cfg != "" {
		data, err := os.ReadFile(*cfg)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 3
		}
		checks, err = check.LoadConfig(data)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 3
		}
	} else {
		if len(urls) == 0 {
			fs.Usage()
			return 3
		}
		var exp []check.Expectation
		for _, spec := range expect {
			e, err := check.ParseExpectation(spec)
			if err != nil {
				fmt.Fprintf(stderr, "error: -expect: %v\n", err)
				return 3
			}
			exp = append(exp, e)
		}
		for _, u := range urls {
			checks = append(checks, check.Check{Name: u, URL: u, Expect: exp})
		}
	}

	opts := probe.Options{
		Timeout:        *timeout,
		MaxBytes:       *maxBytes,
		FollowRedirect: *follow,
		Insecure:       *insecure,
		CAFile:         *caFile,
		UserAgent:      *ua,
	}
	if len(header) > 0 {
		opts.Header = parseHeaderList(header)
		if opts.Header == nil {
			fmt.Fprintln(stderr, `error: -header expects "Name: value"`)
			return 3
		}
	}
	p, err := probe.New(opts)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 3
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	started := time.Now()
	outcomes := runChecks(ctx, p, checks, *parallel, !*quiet, stderr)

	sum := report.Build(outcomes, started)
	switch {
	case *jsonOut:
		if err := report.JSON(stdout, sum); err != nil {
			fmt.Fprintf(stderr, "error: write json: %v\n", err)
			return 3
		}
	case *quiet:
		fmt.Fprintf(stdout, "%d passed, %d failed, %d errors\n", sum.Passed, sum.Failed, sum.Errors)
	default:
		report.Table(stdout, sum)
	}
	return sum.ExitCode
}

func parseHeaderList(list []string) map[string][]string {
	h := map[string][]string{}
	for _, spec := range list {
		name, val, ok := strings.Cut(spec, ":")
		if !ok || strings.TrimSpace(name) == "" {
			return nil
		}
		h[strings.TrimSpace(name)] = append(h[strings.TrimSpace(name)], strings.TrimSpace(val))
	}
	return h
}

// runChecks fetches all checks with bounded parallelism, preserving order.
func runChecks(ctx context.Context, p *probe.Prober, checks []check.Check, parallel int, progress bool, stderr io.Writer) []check.Outcome {
	outcomes := make([]check.Outcome, len(checks))
	var wg sync.WaitGroup
	sem := make(chan struct{}, parallel)
	for i, c := range checks {
		if ctx.Err() != nil {
			outcomes[i] = check.Outcome{Check: c, FetchErr: "cancelled"}
			continue
		}
		wg.Add(1)
		go func(i int, c check.Check) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if progress {
				fmt.Fprintf(stderr, "probing %s ...\n", c.URL)
			}
			res, err := p.Fetch(ctx, c.URL)
			if err != nil {
				outcomes[i] = check.Outcome{Check: c, FetchErr: err.Error()}
				return
			}
			outcomes[i] = check.Run(c, res)
		}(i, c)
	}
	wg.Wait()
	return outcomes
}
