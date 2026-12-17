# pageprobe

Declarative web page content checker with Nagios-style exit codes — the
missing member of the probe fleet (dnsprobe, certprobe, latprobe, timeskew).
`pulse` answers "is the endpoint up?"; pageprobe answers "does the page
still say the right thing?" — deploy verification, content drift, header
contract checks.

## Install

```sh
go install github.com/thejedi433/pageprobe/cmd/pageprobe@latest
```

## Usage

Check one or more URLs against expectations:

```sh
pageprobe -expect status=200 -expect 'contains=Deployed v2.1' https://example.com/deploy
```

Expectation types (`type=value`, repeatable):

| Type           | Value                                     |
|----------------|-------------------------------------------|
| `status`       | exact code (`200`) or range (`200-299`)   |
| `contains`     | substring; HTML entities auto-unescaped   |
| `not_contains` | substring that must be absent             |
| `regex`        | Go regexp over the body                   |
| `header`       | `Name: value` response-header equality    |
| `max_time`     | milliseconds the fetch must finish within |

`contains`/`regex` on `text/html` bodies match against both the raw bytes
and the entity-unescaped form, so `contains=café` passes a page whose HTML
says `caf&eacute;`.

Config file for multiple named checks:

```sh
pageprobe -config checks.json -json
```

```json
{
  "checks": [
    {"name": "landing", "url": "https://example.com",
     "expect": ["status=200-299", "contains=Example Domain", "max_time=1500"]},
    {"name": "api", "url": "https://api.example.com/healthz",
     "expect": ["status=200", "header=Content-Type: application/json", "not_contains=degraded"]}
  ]
}
```

## Exit codes

| Code | Meaning                                             |
|------|-----------------------------------------------------|
| 0    | all checks passed                                   |
| 1    | page reachable, expectation(s) unmet                |
| 2    | fetch error (DNS, TLS, timeout, refused) — critical |
| 3    | usage / config error                                |

## Options

```
-timeout dur       per-request timeout (default 10s)
-max-bytes n       body read cap (default 32 MiB)
-follow            follow redirects (default: report the 3xx itself)
-insecure          skip TLS verification
-ca file.pem       extra trusted CA bundle
-header Name:val   extra request header (repeatable)
-user-agent str    User-Agent value
-parallel n        concurrent fetches, 1-32 (default 8)
-json              machine-readable report
-quiet             only the summary line
```

Cross-platform: Linux, macOS, Windows (CI runs `-race` on all three).
