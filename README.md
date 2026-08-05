# retryget-cli

Small Go tool that walks a file of URLs, issues GET requests, and retries
transient failures with capped exponential backoff. Built for env-audits
checks where a status endpoint occasionally answers 503 during a deploy.

## Quick start

go run . urls.txt --attempts 4

urls.txt holds one target per line; blank lines and `#` comments are skipped.

```
# env-audits targets
http://127.0.0.1:8080/health
http://127.0.0.1:8080/config
```

Output:

```
OK   http://127.0.0.1:8080/health status=200 attempts=1 bytes=17
FAIL http://127.0.0.1:8080/config attempts=4 retryget: attempts exhausted: retryget: http://127.0.0.1:8080/config returned status 503
```

## How it works

- Every URL is requested with `http.Client` under a 10s per-request timeout.
- Status 429, 500, 502, 503 and 504 are retried; other statuses return at once.
- Delay starts at `--base` and doubles per attempt until `--max`.
- A `Retry-After` header (seconds or HTTP date) wins when it is longer.
- Jitter of plus or minus 25% keeps parallel runs from syncing up.
- The whole run shares one `--timeout` deadline; cancellation stops retries.

## Flags

| Flag | Default | Meaning |
| --- | --- | --- |
| `--attempts` | 4 | attempts per URL, 1..10 |
| `--base` | 200ms | first backoff delay |
| `--max` | 5s | cap on any single delay |
| `--timeout` | 30s | deadline for the whole run |

Exit code is 0 when every URL ends with a non-retryable status and 1 otherwise.

## Output format

One line per URL. `OK` lines report the final status and body size; `FAIL`
lines report the attempt count and the wrapped error.

## Project layout

```
main.go          flag parsing, URL list reading, reporting
retryget.go      policy, backoff, Retry-After parsing, fetcher
retryget_test.go httptest coverage for retries and backoff
```

## Development

```
git clone https://github.com/uupp7s/retryget-cli
cd retryget-cli
go vet ./...
go test ./...
```

## Limitations

Bodies are capped at 1 MiB and never written to disk. Redirects and
authentication are left to the server side. MIT licensed, see LICENSE.
