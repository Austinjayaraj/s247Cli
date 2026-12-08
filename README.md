# s247cli

A read-only command line for [Site24x7](https://www.site24x7.com/). It is built for
AI coding agents first and people second: compact JSON when piped or run by an
agent, a table in a terminal, and stable exit codes.

It never changes anything in Site24x7. Every API call is a GET.

## Install

Needs Go 1.27.4 or later (see `go.mod`).

```sh
go install github.com/Austinjayaraj/s247Cli/cmd/s247cli@latest
```

Or build from a checkout: `go build -o s247cli ./cmd/s247cli`.

## Log in

s247cli uses Zoho OAuth with PKCE. You need a Zoho API client
([api-console.zoho.com](https://api-console.zoho.com/)) of type "Mobile-based"
with the redirect URI `http://127.0.0.1:8765/callback`.

```sh
export S247_CLIENT_ID=1000.XXXXXXXX
s247cli auth login --dc in      # opens the browser
s247cli auth status             # data center, scopes, expiry (never the token)
```

- Data centers: `ae au ca cn eu in jp sa uk us`. Pick yours with `--dc` or `S247_DC`.
- Requested scopes (read-only): `Site24x7.Account.Read`, `Site24x7.Admin.Read`,
  `Site24x7.Reports.Read`, `Site24x7.Operations.Read`.
- Tokens go to the OS keyring. Where there is none, they go to `credentials.json` (mode 0600)
  in the config directory: `<OS config dir>/s247cli`, or `S247_CONFIG_DIR` when that is set. `S247_TOKEN_STORE=file` forces the file.
- Access tokens refresh automatically. `s247cli auth logout` revokes the refresh token at Zoho
  and deletes it locally.
- With no browser (SSH, the callback port busy) login falls back to the device flow.
  The device flow needs a Zoho "Non-browser" client and its secret in `S247_CLIENT_SECRET`.
  It was verified live on the IN data center.

### Headless and CI

Set `S247_ACCESS_TOKEN` to a Zoho access token and `S247_DC` to its data center.
No login or token store is needed. The token is used as-is and never refreshed,
so it works only until Zoho expires it (usually one hour). An expired or rejected token exits with code 3.

```sh
S247_ACCESS_TOKEN=$TOKEN S247_DC=in s247cli status
```

`s247cli auth refresh` refuses to run while `S247_ACCESS_TOKEN` is set.

## Commands

| Command | What it shows |
|---|---|
| `status [monitor_id]` | What is down right now: counts plus the monitors that need attention. `--all`, `--status`, `--type`, `--group` |
| `monitors list` / `monitors get <id\|name>` | Monitor configuration. `--type`, `--state`, `--name`, `--full` |
| `monitors groups list` / `get <id>` | Monitor groups and their monitors |
| `dashboards list` / `dashboards get <id>` | Operations Dashboards and which monitors or groups they cover |
| `reports availability <id>` | Availability, downtime, MTTR, MTBF. `--locations` adds per-location data |
| `reports performance <id>` | Response time and other metrics (avg, min, max, p95) |
| `reports outages <id>` | Outages in a window |
| `reports alarms [id]` | Alarms across all monitors, or for one |
| `logs monitor <id>` | One row per poll time: how many locations were down, and why (last 30 days only). `--by-location` for per-location rows |
| `logs search --query ...` | AppLogs search. **Experimental**: the endpoint is not in the API reference |
| `api <path>` | Any Site24x7 GET endpoint, as an escape hatch |
| `schema [command]` | Every command, flag, endpoint, scope and output shape, as JSON |
| `auth login\|status\|refresh\|logout`, `version` | Login and housekeeping |

Reports take `--period` (`1h 6h 12h 24h 7d 30d 3mo today yesterday this-week last-week
this-month last-month this-quarter last-quarter this-year last-poll`; default `24h`,
the last 7 days up to now for outages) or
`--from`/`--to`. Those accept RFC3339, `YYYY-MM-DD` or a relative time such as `2h` or `3d`.

Every command has examples in `--help`.

```sh
s247cli status
s247cli status --status down,critical -o table
s247cli monitors list --type URL
s247cli reports availability 355000002275036 --from 7d
s247cli dashboards list
s247cli api /monitors/status/count
```

## Output

- On success, stdout gets one JSON document, `{"data":...,"meta":{"count":N,"truncated":false}}`.
  `meta` appears only when the result holds a list (including `status` and the outage and alarm reports).
- On error, stderr gets `{"error":{"code":"...","message":"...","hint":"..."}}`.
- The format is JSON when stdout is piped or an AI agent is detected, and a table in a
  terminal. Override it with `-o json|yaml|table` or `S247_OUTPUT`. `S247_AGENT=1` or
  `S247_AGENT=0` forces agent or human mode.
- JSON is indented by 2 spaces when a person runs it in a terminal (`-o json`), and compact
  when piped or run by an agent. `--pretty` forces indentation. Errors on stderr stay one line.
- Lists return at most 100 items by default. `meta.truncated` tells you when there were more.
  Change the cap with `--limit N`, where `0` means no limit. `meta.total` gives the full count when truncated,
  and tables end with "showing N of M". `logs search` is the exception: it takes 1 to 1000.
- `--full`, on `monitors`, `dashboards` and `logs search`, returns the API's own records unchanged
  instead of the compact form.
- Fields with no value are left out.

## Exit codes

| Code | Meaning |
|---|---|
| 0 | OK |
| 1 | API error or unexpected failure |
| 2 | Usage: bad command, flag or argument |
| 3 | Auth: not logged in, token expired or rejected, missing scope, or the plan has no API access |
| 4 | Not found |
| 5 | Rate limited or temporary Site24x7 failure; retry later |

## Environment

| Variable | Purpose |
|---|---|
| `S247_CLIENT_ID` | Zoho OAuth client ID |
| `S247_CLIENT_SECRET` | Client secret, only for confidential clients (device flow) |
| `S247_ACCESS_TOKEN` | Use this access token as-is (CI) |
| `S247_DC` | Data center, same as `--dc` |
| `S247_PROFILE` | Profile name, same as `--profile` |
| `S247_OUTPUT` | Default output format |
| `S247_AGENT` | `1` forces agent mode, `0` forces human mode |
| `S247_CONFIG_DIR` | Config directory |
| `S247_TOKEN_STORE` | Set to `file` to skip the OS keyring |
| `S247_CALLBACK_PORT` | Browser login callback port (default 8765) |
| `S247_NO_BROWSER` | Skip the browser and use the device flow |

## For AI agents

Start with `s247cli schema`. [SKILL.md](SKILL.md) is a ready-made skill file that
explains how to use the CLI. [AGENTS.md](AGENTS.md) is for agents working on this
repository.
