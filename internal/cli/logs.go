package cli

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Austinjayaraj/s247Cli/internal/output"
	"github.com/Austinjayaraj/s247Cli/internal/site24x7"
	"github.com/Austinjayaraj/s247Cli/internal/timeutil"
)

func newLogsCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "logs",
		Short: "Monitor poll logs and AppLogs search",
		Long: `Monitor poll logs (each check's result) and AppLogs search.

API: GET /reports/log_reports/{id} (scope Site24x7.Reports.Read) and
GET /applog/search/... (experimental, see "logs search --help").`,
		Example: `  s247cli logs monitor 355000002275036
  s247cli logs monitor 355000002275036 --date 2026-12-07
  s247cli logs search --query 'logtype="Infrastructure Events"' --from 24h`,
	}
	cmd.AddCommand(newLogsMonitorCmd(a), newLogsSearchCmd(a))
	return cmd
}

func newLogsMonitorCmd(a *app) *cobra.Command {
	var (
		date, from, to string
		limit          int
		metrics, down  bool
		byLocation     bool
	)
	cmd := &cobra.Command{
		Use:   "monitor <monitor_id>",
		Short: "Poll-by-poll log of one monitor, newest first",
		Long: `The polls of one monitor, newest first: one row per poll time, across all
the locations that checked then. Only the last 30 days are kept by Site24x7.

Output (JSON):
  {"data":[{"time","status","locations","down","down_at","response_ms",
   "reasons"}],"meta":{"count","truncated"}}
"status" is up, down (every location) or partial; "down_at" names the
failing locations only when partial. "response_ms" is the mean across
locations. --down keeps only polls with a failure.

--by-location gives one row per location per poll instead:
  {"data":[{"time","up","location","response_ms","response_code","reason"}]}
("location_id" replaces "location" when the name is unknown). --metrics adds
the other per-poll measurements (dns_time, ssl_time, ...) as "metrics":{...}
and implies --by-location.

Window: --date YYYY-MM-DD (one day), or --from/--to; default is today.`,
		Example: `  s247cli logs monitor 355000002275036
  s247cli logs monitor 355000002275036 --date 2026-12-07 --down
  s247cli logs monitor 355000002275036 --from 6h --by-location
  s247cli logs monitor 355000002275036 --from 6h --metrics`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := checkID("monitor_id", args[0]); err != nil {
				return err
			}
			now := a.deps.Now()
			q := url.Values{}
			switch {
			case date != "" && (from != "" || to != ""):
				return output.Usage("use --date or --from/--to, not both")
			case from != "" || to != "":
				w, err := timeutil.Resolve("", from, to, "", now)
				if err != nil {
					return output.Usage("%s", err.Error())
				}
				q.Set("start_date", timeutil.FormatDate(w.From))
				q.Set("end_date", timeutil.FormatDate(w.To))
			default:
				if date == "" {
					date = now.Format("2006-01-02")
				}
				if _, err := time.Parse("2006-01-02", date); err != nil {
					return output.Usage("--date must be YYYY-MM-DD, got %q", date)
				}
				q.Set("date", date)
			}
			raw, err := a.get(cmd.Context(), "/reports/log_reports/"+args[0], q)
			if err != nil {
				return err
			}
			polls, err := site24x7.ParseLogReport(raw, metrics)
			if err != nil {
				return badResponse(err)
			}
			site24x7.NameLocations(polls, a.locationNames(cmd.Context()))
			r := a.renderer(cmd)
			if metrics || byLocation {
				if down {
					kept := polls[:0]
					for _, p := range polls {
						if !p.Up {
							kept = append(kept, p)
						}
					}
					polls = kept
				}
				list, meta := limitList(polls, limit)
				return r.Write(list, meta, site24x7.PollColumns...)
			}
			groups := site24x7.GroupPolls(polls)
			if down {
				kept := groups[:0]
				for _, g := range groups {
					if g.Down > 0 {
						kept = append(kept, g)
					}
				}
				groups = kept
			}
			list, meta := limitList(groups, limit)
			return r.Write(list, meta, site24x7.PollGroupColumns...)
		},
	}
	f := cmd.Flags()
	f.StringVar(&date, "date", "", "one day, YYYY-MM-DD (default today)")
	f.StringVar(&from, "from", "", "window start: RFC3339, YYYY-MM-DD or relative (2h, 3d)")
	f.StringVar(&to, "to", "", "window end (default now)")
	f.IntVar(&limit, "limit", 100, "at most this many polls (0 = no limit)")
	f.BoolVar(&metrics, "metrics", false, "include all per-poll measurements (implies --by-location)")
	f.BoolVar(&down, "down", false, "only polls with a failure")
	f.BoolVar(&byLocation, "by-location", false, "one row per location per poll instead of one row per poll time")
	note(cmd, "location names come from GET /location_template (Site24x7.Admin.Read); IDs are shown if that call fails")
	return apiDoc(cmd, scopeReports, "2.0", `{"data":[{"time","status","locations","down","down_at","response_ms","reasons"}],"meta":{"count","truncated"}}; --by-location: {"data":[{"time","up","location","location_id","response_ms","response_code","reason","metrics"}]}`, "GET /reports/log_reports/{id}", "GET /location_template")
}

// appLogTimeLayout is the path time format of the AppLogs search endpoint.
const appLogTimeLayout = "02-01-2006 15:04:05"

// maxLogSearch is the most results one AppLogs search call returns.
const maxLogSearch = 1000

func newLogsSearchCmd(a *app) *cobra.Command {
	var (
		query, from, to string
		limit           int
		asc, full       bool
	)
	cmd := &cobra.Command{
		Use:   "search",
		Short: "Search AppLogs (EXPERIMENTAL)",
		Long: `EXPERIMENTAL: search Site24x7 AppLogs with the AppLogs query language.

This endpoint is not in the Site24x7 API reference; it is taken from the
official log export script (help/log-management/export-logs.html) and may
change without notice. Not verified: results past 1000, the longest window
allowed (30 days worked), and data centers other than IN.
An empty window returns ErrorCode 1701, which s247cli reports as no results.

Output (JSON):
  {"data":{"total":N,"entries":[{"time","log_type","severity","source",
   "monitor_id","message"}]},
   "meta":{"count","truncated"}}
"time" is RFC3339 UTC. "total" is every match in the window; at most 1000
are returned. --full returns the raw log records instead of "entries".

Query language: https://www.site24x7.com/help/log-management/query-language.html
Times are sent in this machine's local time zone.

API: GET /applog/search/{start}/{end}/1-{limit}/{desc|asc}?query=...`,
		Example: `  s247cli logs search --query 'logtype="Infrastructure Events"'
  s247cli logs search --query 'logtype="Infrastructure Events" and severity="Critical"' --from 7d
  s247cli logs search --query 'logtype="Windows Event Logs"' --from 2026-12-01 --to 2026-12-02 --limit 500`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(query) == "" {
				return output.Usage(`--query is required, e.g. --query 'logtype="Infrastructure Events"'`)
			}
			if limit < 1 || limit > maxLogSearch {
				return output.Usage("--limit must be 1..%d, got %d", maxLogSearch, limit)
			}
			if from == "" {
				from = "1h"
			}
			w, err := timeutil.Resolve("", from, to, "", a.deps.Now())
			if err != nil {
				return output.Usage("%s", err.Error())
			}
			order := "desc"
			if asc {
				order = "asc"
			}
			path := "/applog/search/" + url.PathEscape(w.From.Format(appLogTimeLayout)) + "/" +
				url.PathEscape(w.To.Format(appLogTimeLayout)) + "/1-" + strconv.Itoa(limit) + "/" + order
			raw, err := a.get(cmd.Context(), path, url.Values{"query": {query}})
			if err != nil {
				return err
			}
			res, err := site24x7.ParseLogSearch(raw)
			if err != nil {
				return output.Errorf(output.ExitAPI, "log_search_failed", "check the query syntax", "%s", err.Error())
			}
			meta := &output.Meta{Count: len(res.Entries), Truncated: res.Total > len(res.Entries),
				Hint: "narrow the window or the query (at most 1000 per search)"}
			if meta.Truncated {
				meta.Total = res.Total
			}
			r := a.renderer(cmd)
			if full {
				return r.Write(map[string]any{"total": res.Total, "records": res.Raw}, meta)
			}
			if r.Format == output.Table {
				fmt.Fprintf(r.Out, "%d of %d matches\n\n", len(res.Entries), res.Total)
				return r.Write(res.Entries, meta, site24x7.LogEntryColumns...)
			}
			return r.Write(res, meta)
		},
	}
	f := cmd.Flags()
	f.StringVar(&query, "query", "", "AppLogs query (required)")
	f.StringVar(&from, "from", "", "window start: RFC3339, YYYY-MM-DD or relative (default 1h)")
	f.StringVar(&to, "to", "", "window end (default now)")
	f.IntVar(&limit, "limit", 100, "at most this many entries (1-1000)")
	f.BoolVar(&asc, "asc", false, "oldest first")
	f.BoolVar(&full, "full", false, "print raw log records")
	note(cmd, "EXPERIMENTAL: endpoint not in the Site24x7 API reference; scope undocumented (works with the read scopes)")
	return apiDoc(cmd, scopeReports, "2.0", `{"data":{"total","entries":[{"time","log_type","severity","source","monitor_id","message"}]},"meta":{"count","truncated"}}; --full: raw log records`, "GET /applog/search/{start}/{end}/1-{limit}/{desc|asc}?query=")
}

// locationNames maps location IDs to names (GET /location_template). It
// returns nil on any failure: names are a convenience, so the command then
// shows IDs instead of failing.
func (a *app) locationNames(ctx context.Context) map[string]string {
	raw, err := a.get(ctx, "/location_template", nil)
	if err != nil {
		return nil
	}
	names, err := site24x7.ParseLocationNames(raw)
	if err != nil {
		return nil
	}
	return names
}
