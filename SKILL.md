---
name: s247cli
description: Read Site24x7 monitoring data with the s247cli command line - what is down now, monitor and group configuration, Operations Dashboards, availability, performance, outage and alarm reports, and per-poll logs. Use when the user asks about Site24x7 monitors, uptime, outages, alarms, response times or dashboards. Read-only; it never changes Site24x7.
---

# Using s247cli

s247cli is read-only. It cannot create, edit, delete or acknowledge anything in Site24x7.
If the user asks for a change, tell them to make it in the Site24x7 web console.

## First steps

1. Run `s247cli schema` once. It lists every command with its arguments, flags,
   endpoint, OAuth scope and output shape. To see one part only, add its name:
   `s247cli schema reports`.
2. Check the login with `s247cli auth status`. Exit code 3 means you are not logged in.
   - Ask the user to run `s247cli auth login` (it opens a browser), or to set
     `S247_ACCESS_TOKEN` and `S247_DC`.
   - If login prints a `{"event":"device_code","url":...,"user_code":...}` line on stderr,
     give the URL to the user and wait. When `code_in_url` is true the page
     fills in the code itself; the user only checks it matches `user_code` and approves.
   - Never ask for, print or store tokens.

## Output

- You get compact JSON automatically, because the CLI detects agents.
- On success, stdout gets `{"data":...,"meta":{"count":N,"truncated":bool}}`. `meta` appears when the result holds a list.
- On error, stderr gets `{"error":{"code","message","hint"}}`. Follow the `hint`.
- Lists return at most 100 items. If `meta.truncated` is true, filter or pass `--limit N`
  (`0` means no limit; `logs search` takes 1 to 1000). Prefer filtering to raising the limit.
- `--full`, on `monitors`, `dashboards` and `logs search`, returns the API's raw records. Use it only when the compact fields are not enough,
  because it is much larger.

| Exit code | Meaning | What to do |
|---|---|---|
| 0 | OK | |
| 1 | API error | Report the message |
| 2 | Bad command, flag or argument | Fix it; check `s247cli schema` |
| 3 | Auth problem, or the plan has no API access | Ask the user to log in |
| 4 | Not found | Check the ID with a `list` command |
| 5 | Rate limited, temporary failure or network timeout (`network_timeout`) | Wait, then retry once |

## Answering common questions

| Question | Command |
|---|---|
| What is down right now? | `s247cli status` (counts plus problem monitors, worst first) |
| Only down or critical monitors | `s247cli status --status down,critical` |
| Status of one monitor, per location | `s247cli status <monitor_id>` |
| Find a monitor's ID | `s247cli monitors list --name <part of name>` |
| All URL monitors | `s247cli monitors list --type URL` |
| A monitor's settings | `s247cli monitors get <id or exact name>` |
| A group's monitors and status | `s247cli monitors groups list`, then `s247cli status --group <group_id>` |
| Uptime of X over the last 7 days | `s247cli reports availability <id> --from 7d` (up to now) |
| Which locations fail most | `s247cli reports availability <id> --from 7d --locations` |
| Response time trend | `s247cli reports performance <id> --period 24h --granularity hourly` |
| Outages last month | `s247cli reports outages <id> --period last-month` |
| Alarms today, all monitors | `s247cli reports alarms --period today` |
| Failed polls of a monitor today | `s247cli logs monitor <id> --down` |
| Which dashboards exist and what they cover | `s247cli dashboards list` |
| An endpoint with no command | `s247cli api <path> -q key=value` (GET only) |

## Notes

- IDs are long numeric strings. Pass them exactly as the `list` commands return them.
- Time windows: `--period` takes `1h 6h 12h 24h 7d 30d 3mo today yesterday this-week last-week
  this-month last-month this-quarter last-quarter this-year last-poll`. `--from`/`--to` take
  RFC3339, `YYYY-MM-DD`, or a relative time such as `2h` or `3d`.
- `logs monitor` only covers the last 30 days. It returns one row per poll time; add
  `--by-location` only when you need each location's result.
- If stderr has a `window_ends_before_now` warning, the report window stopped before now
  (e.g. `--period 7d` ends at midnight). Re-run with `--from 7d` before saying nothing happened.
- `logs search` (AppLogs) is EXPERIMENTAL: its endpoint is not in the Site24x7 API reference.
  Say so when you use its results.
- `dashboards` leaves out share links on purpose. `--full` includes them. Do not paste them
  anywhere public, because anyone with the link can view the dashboard.
- Availability percentages (3 decimals) are shares of `summary.monitored` (up + down +
  maintenance time), not of the whole window. When `summary.note` is present, the monitor was
  not monitored for part of the window (created or suspended inside it): say so, and quote
  `monitored` next to the percentage.
- Keep answers short. Quote the numbers, such as availability percentage, down count and
  duration, rather than dumping the JSON.
