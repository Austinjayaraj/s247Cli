Scrubbed responses recorded from a real Site24x7 account (IN DC, 2026-12-08)
by `S247_LIVE_TEST=1 S247_RECORD=1 go test ./internal/cli -run Live`.

internal/scrub replaced IDs, names, hosts, URLs, paths, IPs, emails, ASNs,
tokens and header values. CI fails if scrub.Leaks finds anything here.
current_status.json is trimmed to about 10 monitors with distinct
status/type pairs. The report_* and log_report files cover one monitor.

A human must still review every file before it is committed.
