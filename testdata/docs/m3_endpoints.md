# Milestone 3 endpoints: reports and logs

Checked against https://www.site24x7.com/help/api/ and called live (read-only)
on an IN-DC account on 2026-12-08. Base: `https://www.site24x7.<dc>/api`.
Every endpoint uses `Accept: application/json; version=2.0` and the scope
`Site24x7.Reports.Read`, unless noted otherwise. None needs a scope beyond the
four read scopes s247cli already requests.

Period: `period=<report period constant>`; custom window = `period=50` plus
`start_date`/`end_date` in `yyyy-MM-dd'T'HH:mm:ssZ` (verified live). An invalid
period gives `"Invalid value passed for period"`.

| Command | Endpoint | Docs section |
|---|---|---|
| reports availability | GET /availability/monitor/{id}?period= | Basic Availability by monitor |
| reports availability --locations | GET /reports/availability_summary/{id}?period= | Availability Summary by monitor |
| reports performance | GET /reports/performance/{id}?period=&unit_of_time=&locations= | Performance Report by Monitor |
| reports outages | GET /reports/outage/{id}?period= | Get Outage Details of Monitor |
| reports alarms | GET /reports/alarm?period= | Get Alarms |
| reports alarms <id> | GET /reports/alarm/{id}?period= | Get Alarms of Monitor |
| logs monitor --date | GET /reports/log_reports/{id}?date=yyyy-mm-dd | Log Report By Date |
| logs monitor --from/--to | GET /reports/log_reports/{id}?start_date=&end_date= | Log Report By Period |
| logs search (experimental) | GET /applog/search/{start}/{end}/{from}-{to}/{order}?query= | Not in the API reference (see below) |

## Response shapes (live)

- Basic availability: `data.summary_details{availability_percentage, downtime_percentage,
  maintenance_percentage, unmanaged_percentage, down_count, alarm_count,
  downtime_duration, availability_duration, mttr, mtbf, ...}`, `data.info{resource_id,
  resource_name, monitor_type, period, period_name, start_time, end_time, ...}`.
- Availability summary: as above plus `availability_details[]` (per location:
  `name, location_id, availability_percentage, down_count, downtime_duration,
  last_down, mttr, mtbf`), `charts[]`, `profile_details`. `outage_details` was null
  live, although the docs sample has it.
- Performance: `table_data{<location_id>{<METRIC>{title, unit, base_unit, average,
  min, max, 95_percentile, chart_data[[time, value]], *_description}}}`, where
  location `"0"` is the aggregate. `chart_data[]` holds per-chart series with
  `legends`. `info.metric_aggregation_name`.
- Outages / alarms: `outage_details[]{monitor_id, display_name, outages[]{outage_id,
  type, start_time, end_time, duration, reason, latest_comment, rca, image_file}}`.
  `type` uses the outage-and-alarm constants: 0 Down, 2 Trouble, 3 Critical,
  7 Maintenance. Per-monitor alarms add `summary_details` and `location_availability[]`.
- Log reports: `report[]{collection_time, availability ("1"/"0"), response_time,
  con_time, dns_time, ssl_time, fb_time, content_length, location_id, reason,
  locIp, ...}` (all values are strings), `headers{<key>: "Human label (unit)"}`, `hide[]`,
  `static_col[]`. Only the last 30 days are available. A date before the monitor
  existed gives `"Invalid data."`.

## Docs vs live differences

- Get Alarms: the heading says `GET /reports/alarms`, but live returns `Invalid URL`. The
  docs' own curl example, `/reports/alarm`, is correct.
- Log reports: the docs show `collectiontime` and `connection_time`; live has
  `collection_time` and `con_time`, plus the `headers`/`hide`/`static_col` keys.
- Performance: the docs key `table_data` by location ID; live used `"0"` for the
  aggregate when no `locations` was given.
- Basic availability: the docs path `/api/availability/monitor/{id}` is relative to the
  site root, so it is `/availability/monitor/{id}` under the API base.

## AppLogs search: undocumented in the API reference

The API reference has no AppLogs search endpoint. The only official source is
the bulk-export script in
https://www.site24x7.com/help/log-management/export-logs.html:

    GET /applog/search/{start}/{end}/{from}-{to}/{order}?query=<AppLogs query>
    start/end: "DD-MM-YYYY HH:mm:ss"; range: 1-based "1-1000" (max 1000 per call);
    order: desc|asc

Live: it works with the four read scopes. Which scope it checks is undocumented.
Response: `data{ErrorCode ("0" = ok), _numFound / numFound, docs[], actualQuery,
logtypesQueried, timezone, ...}`. The docs' script reads `numFound`; live has both
`numFound` and `_numFound`. Each doc has `message`, `severity`, `_zl_timestamp` (epoch ms),
`_zlf__zl_logtype`, `_zl_unique_id` and per-log-type fields. The query language is documented
at https://www.site24x7.com/help/log-management/query-language.html, e.g.
`logtype="Infrastructure Events" and severity="Critical"`.

More live findings (2026-12-08):
- The path times are read in the account's time zone; spaces are sent as `%20`.
- A window with no matching logs returns `ErrorCode "1701"` and no docs. s247cli
  treats 1701 as zero results; this meaning is inferred, not documented.
- An unknown log type returns an API error: "The provided log type is not present
  in this account".
- Infrastructure Events docs carry `sourcename` (monitor name), `monitorid`,
  `eventtype` and `severity` (e.g. `Down`, `Location.Up`). `_zlf__zl_logtype`
  was `s247oneindex`, not the query's log type name.
- A 30-day window failed once with a 5xx "Invalid data provided" error, then
  worked on retry.

Not verified: paging past 1000 results, error shapes for bad query syntax, the
longest window allowed, and behaviour in other DCs. That is why the command is
marked experimental.
