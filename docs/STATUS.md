# s247cli status

Go/Cobra CLI for Site24x7, read-only, for agents (compact JSON) and humans (tables).
Branch: `jonny` only. Commit and push each finished piece there; never force-push.

## Milestones
- M1 auth: done. Zoho OAuth browser login (PKCE, no secret), status, refresh, logout/revoke.
  Device flow verified live 2026-12-08 (IN DC, Zoho "Non-browser" client plus its secret):
  login, `auth status --verify` and logout/revoke all worked.
  `S247_ACCESS_TOKEN` (headless/CI) verified live by `TestLiveEnvToken`.
- M2 status + monitors: done. `status`, `monitors list|get`, `monitors groups list|get`, `api`.
- M3 reports + logs: done (ddf90bf). `reports availability|performance|outages|alarms`,
  `logs monitor`, `logs search` (EXPERIMENTAL).
- M4: done (cf0de0d). `dashboards list|get` (Operations Dashboards), `schema`,
  README.md, AGENTS.md, SKILL.md, `scripts/agent-test.sh`, GET-only guard tests.
  Details: `testdata/docs/m4_endpoints.md`.
- Fixes from manual testing (2026-12-08, uncommitted):
  - `reports outages` defaults to a rolling 7 days up to now (custom period 50), because
    `--period 7d` is Site24x7's "Last 7 days (till yesterday)" and hid a monitor that was down
    today. Every report command warns on stderr (`window_ends_before_now`) when the window ends
    over an hour before now, unless `--to` was given. Alarms, availability and performance default
    to "Last 24 Hours", which ends now.
  - Tables: `status <id>` shows one row per location; `status --type` shows rows plus the
    counts line (JSON gains `counts`). No raw JSON in tables.
  - `logs monitor` groups by poll time: `{"time","status","locations","down","down_at",
    "response_ms","reasons"}`, about 5x smaller live. Location names come from
    `GET /location_template` (Admin.Read); IDs show if that call fails. `--by-location` keeps
    the per-location rows (named), and `--metrics` implies it.
  - Truncated tables end with "showing N of M, use --limit 0 for all"; JSON `meta` adds
    `total` when truncated.
  - GoReleaser stamps `version`, `commit` and `date` via ldflags into `internal/cli`.

## Decisions and why
- GET only, ever. The `api` escape hatch rejects `://` and `..`, and IDs must be numeric, so input never changes the path.
- Output: `{"data":...,"meta":{count,truncated}}` on stdout; errors as JSON on stderr.
  JSON for agents and pipes, a table on a TTY; `-o json|yaml|table` or `S247_OUTPUT` overrides.
- Exit codes: 0 ok, 1 API error, 2 usage, 3 auth or plan has no API, 4 not found, 5 rate limit or 5xx.
- Lists default to `--limit 100`; `--full` returns raw API records.
- Login uses a Zoho "Mobile-based" client: loopback redirect `http://127.0.0.1:8765/callback` plus PKCE.
- The client ID comes only from the `S247_CLIENT_ID` env var. Nothing is committed; never store client secrets.
- Fixtures: `testdata/fixtures/docs` holds docs samples (typos fixed).
  `testdata/fixtures/recorded` holds real responses scrubbed by `internal/scrub`.
  `scrub.Leaks` gates both writing and CI, and a human reviews every file before commit.
- `logs search` is experimental: its endpoint is not in the API reference. It has no live test.
- `schema` reads per-command annotations set by `apiDoc(...)`; a test fails if a command lacks them.
- Dashboards' compact output drops `permalink`/`embed_code` (public share links); `--full` keeps them.

## API quirks (verified live, IN DC)
- Revoke: `POST /oauth/v2/revoke/token`, header `Authorization: Basic base64("client_id:")`.
  Form body: `token=...&token_type=refresh_token`. Send the token once and no client_id parameter.
- Version header: `Accept: application/json; version=2.0` by default. Version 2.1 for
  Retrieve Monitor (by ID and by name) and Monitor Groups.
- `/monitors` records use `type`, not `monitor_type`; BGP monitors keep their target in `prefix`.
- Location status in `current_status` can be missing before the first poll (we omit it).
- Scopes: everything uses the four read scopes. Reports use `Site24x7.Reports.Read`;
  `/monitors` and `/monitor_groups` use `Site24x7.Admin.Read`.
- Operations Dashboards: `/dashboard_views` uses `Site24x7.Reports.Read`, v2.0. IDs are
  `dashboard_viewid` strings. With `selection_type` 0, live omits the monitors/groups keys.
- Device flow (IN): Zoho returns `verification_uri_complete` with the code in `devcode`
  (base64), so the page asks for no code. The prompt says so (`code_in_url` in agent JSON).
- Report periods: "Last 7 Days" (2) and "Last 30 Days" (5) end at midnight (live label
  "Last 7 days (till yesterday)"); "Last 24 Hours" (1) ends now.
- An ongoing outage's `end_time` is the window end, not empty.
- `GET /location_template` maps `location_id` to `display_name` (locations, on-premise and
  mobile pollers). Log reports carry only IDs.
- Get Alarms is `/reports/alarm`. The docs heading says `/reports/alarms`, which returns Invalid URL.
- Log reports: live uses `collection_time`/`con_time`; the docs say `collectiontime`/`connection_time`.
  Values are strings; only the last 30 days are kept.
- Performance: `table_data` location `"0"` is the aggregate; units are i18n keys
  (`alerts.time.milliseconds` becomes `ms`).
- Custom window: `period=50` plus `start_date`/`end_date` (`yyyy-MM-dd'T'HH:mm:ssZ`).
- AppLogs: `GET /applog/search/{DD-MM-YYYY HH:mm:ss}/{same}/1-{n}/{desc|asc}?query=`.
  - At most 1000 per call; times are in account time; spaces are sent as `%20`.
  - `ErrorCode "1701"` means no matches (inferred) and is treated as zero results.
  - A 30-day window failed once with a 5xx "Invalid data provided" error, then worked on retry.
    It is still mapped to temporary (exit 5).
  - `_zlf__zl_logtype` comes back as `s247oneindex`; names are in `sourcename` and `monitorid`.
- Availability: `availability_percentage` is up / (up + down + maintenance) and rounded to
  2 decimals. Time before the monitor existed and unmanaged time are left out, so a monitor
  created 1h32m into a 24h window and down since showed 0.03% with 22h28m down (UI: 0.029%).
  We recompute the shares from the durations to 3 decimals and add `monitored` plus a `note`
  when it is more than 5 minutes short of the window (ended at `generated_time` if earlier).
  Durations come rounded down to the minute, so the third decimal can differ from the UI by 0.001.
- Network: from this network about 1 call in 4 to `site24x7.in` timed out at dial
  (Windows WSAETIMEDOUT). Timeouts now exit 5 with code `network_timeout`.
- Plans without API access return "not supported for this pack", mapped to `plan_no_api` (exit 3).
- Full details: `testdata/docs/m3_endpoints.md`, `testdata/docs/site24x7_constants.txt`.

## Open questions for the TL
1. Final binary name (currently `s247cli`).
2. License.
3. Official Zoho client ID to ship (currently a personal client via env var).
4. Per-DC clients vs one client with DC toggles (no DCs enabled yet besides IN).
5. Is the undocumented AppLogs endpoint acceptable to ship, even marked experimental?

## Commands (Git Bash, repo root)
    export PATH="/c/Program Files/Go/bin:$PATH"
    S247_TOKEN_STORE=file go test -race -count=1 ./...
    go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0 run ./...
    ./scripts/check-secrets.sh
    ./scripts/agent-test.sh                                                # add --live for the real API
    S247_LIVE_TEST=1 go test ./internal/cli -run Live -count=1 -v          # needs a login
    S247_LIVE_TEST=1 S247_RECORD=1 go test ./internal/cli -run Live -count=1 # re-record fixtures
- Login: `S247_CLIENT_ID=... go run ./cmd/s247cli auth login`.
- Git Bash rewrites a leading `/` in arguments: use `api monitors` or `MSYS_NO_PATHCONV=1`.
- CI is `.github/workflows/go-ci.yml`: tests on 3 OSes, lint, gitleaks over full history, release check.

## Not committed
- Local agent definitions for doc checks, fixture leak review and test runs (git-excluded).
- `testdata/raw/` (unscrubbed live probes, gitignored), `s247cli.exe` build output.
- Reference clones and local tooling listed in `.git/info/exclude`.
