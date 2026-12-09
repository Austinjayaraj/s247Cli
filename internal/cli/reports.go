package cli

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Austinjayaraj/s247Cli/internal/output"
	"github.com/Austinjayaraj/s247Cli/internal/site24x7"
	"github.com/Austinjayaraj/s247Cli/internal/timeutil"
)

// periodFlags are the shared --period/--from/--to flags of report commands.
type periodFlags struct{ period, from, to string }

func (p *periodFlags) add(cmd *cobra.Command, def string) {
	f := cmd.Flags()
	f.StringVar(&p.period, "period", "", "time window: "+strings.Join(timeutil.Names(), ", ")+" (default "+def+")")
	f.StringVar(&p.from, "from", "", "custom window start: RFC3339, YYYY-MM-DD or relative (2h, 3d); overrides --period")
	f.StringVar(&p.to, "to", "", "custom window end (default now)")
}

func (p *periodFlags) query(a *app, def string) (url.Values, error) {
	w, err := timeutil.Resolve(p.period, p.from, p.to, def, a.deps.Now())
	if err != nil {
		return nil, output.Usage("%s", err.Error())
	}
	q := url.Values{}
	for k, v := range w.Query() {
		q.Set(k, v)
	}
	return q, nil
}

// rolling returns the query for a window that ends now: the last d
// (e.g. "7d") as a custom period. Site24x7's own "Last 7 Days" period ends
// at midnight, so it misses anything that happened today.
func (p *periodFlags) rolling(a *app, d string) (url.Values, error) {
	if p.period != "" || p.from != "" || p.to != "" {
		return nil, nil
	}
	pp := periodFlags{from: d}
	return pp.query(a, "")
}

// staleAfter is how far before now a report window may end before s247cli
// warns that recent data is left out.
const staleAfter = time.Hour

// warnWindow tells the caller (on stderr) when the report window ends well
// before now, so "no results" is not mistaken for "nothing happened".
// Silent when --to was given: an old end is then deliberate.
func warnWindow(a *app, r *output.Renderer, pf *periodFlags, info site24x7.ReportInfo) {
	if pf.to != "" || info.To == "" {
		return
	}
	end, err := time.Parse(timeutil.DateLayout, info.To)
	if err != nil {
		return
	}
	now := a.deps.Now()
	if now.Sub(end) < staleAfter {
		return
	}
	msg := fmt.Sprintf("the %q window ends at %s, before now: anything after that is not included. Use --from (e.g. --from 7d) for a window up to now.", info.Period, info.To)
	r.Notice(map[string]any{"warning": map[string]string{"code": "window_ends_before_now", "message": msg, "window_end": info.To}}, "Warning: "+msg)
}

const periodHelp = `Time window: --period (default %s) or --from/--to for a custom window.
Periods: %s.`

func newReportsCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "reports",
		Aliases: []string{"report"},
		Short:   "Availability, performance, outage and alarm reports",
		Long: `Reports for one monitor over a time window.

API: GET /availability/monitor/{id}, /reports/availability_summary/{id},
/reports/performance/{id}, /reports/outage/{id}, /reports/alarm[/{id}]
(scope Site24x7.Reports.Read).`,
		Example: `  s247cli reports availability 355000002275036 --period 7d
  s247cli reports performance 355000002275036 --period 24h --granularity hourly
  s247cli reports outages 355000002275036 --period 30d
  s247cli reports alarms --period 24h`,
	}
	cmd.AddCommand(newReportsAvailabilityCmd(a), newReportsPerformanceCmd(a),
		newReportsOutagesCmd(a), newReportsAlarmsCmd(a))
	return cmd
}

func newReportsAvailabilityCmd(a *app) *cobra.Command {
	var (
		pf        periodFlags
		locations bool
	)
	cmd := &cobra.Command{
		Use:   "availability <monitor_id>",
		Short: "Availability, downtime, MTTR and MTBF for one monitor",
		Long: fmt.Sprintf(`Availability summary for one monitor.

Output (JSON):
  {"data":{"report":{"monitor_id","monitor","type","period","from","to"},
   "summary":{"availability_pct","downtime_pct","maintenance_pct",
   "unmanaged_pct","down_count","alarm_count","downtime","mttr","mtbf",
   "monitored","note"},
   "locations":[{"location","availability_pct","down_count","downtime",
   "last_down"}]}}
Percentages have 3 decimals. availability, downtime and maintenance are
shares of "monitored" (up + down + maintenance time), not of the whole
window: Site24x7 leaves out time the monitor was not monitored, such as
before it was created or while suspended. "note" says so when "monitored"
is shorter than the window.
"locations" (worst first) only with --locations, which uses the slower
availability summary endpoint.

`+periodHelp, "24h", strings.Join(timeutil.Names(), ", ")),
		Example: `  s247cli reports availability 355000002275036
  s247cli reports availability 355000002275036 --period 30d --locations
  s247cli reports availability 355000002275036 --from 2026-12-01 --to 2026-12-07`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := checkID("monitor_id", args[0]); err != nil {
				return err
			}
			q, err := pf.query(a, "24h")
			if err != nil {
				return err
			}
			path := "/availability/monitor/" + args[0]
			if locations {
				path = "/reports/availability_summary/" + args[0]
			}
			raw, err := a.get(cmd.Context(), path, q)
			if err != nil {
				return err
			}
			rep, err := site24x7.ParseAvailability(raw)
			if err != nil {
				return badResponse(err)
			}
			r := a.renderer(cmd)
			warnWindow(a, r, &pf, rep.Report)
			if r.Format == output.Table {
				reportHeader(r, rep.Report)
				s := rep.Summary
				fmt.Fprintf(r.Out, "availability %.3f%%  downtime %s  down %d  mttr %s  mtbf %s  monitored %s\n",
					s.AvailabilityPct, dash(s.Downtime), s.DownCount, dash(s.MTTR), dash(s.MTBF), dash(s.Monitored))
				if s.Note != "" {
					fmt.Fprintf(r.Out, "note: %s\n", s.Note)
				}
				if len(rep.Locations) == 0 {
					return nil
				}
				fmt.Fprintln(r.Out)
				return r.Write(rep.Locations, nil, "location", "availability_pct", "down_count", "downtime", "last_down")
			}
			return r.Write(rep, nil)
		},
	}
	pf.add(cmd, "24h")
	cmd.Flags().BoolVar(&locations, "locations", false, "add per-location availability")
	return apiDoc(cmd, scopeReports, "2.0", `{"data":{"report":{"monitor_id","monitor","type","period","from","to"},"summary":{"availability_pct","downtime_pct","maintenance_pct","unmanaged_pct","down_count","alarm_count","downtime","mttr","mtbf","monitored","note"},"locations":[{"location","availability_pct","down_count","downtime","last_down"}]}}; "locations" only with --locations; percentages (3 decimals) are shares of "monitored"; "note" only when "monitored" is shorter than the window`, "GET /availability/monitor/{id}", "GET /reports/availability_summary/{id}")
}

// granularities maps --granularity to the documented unit_of_time constants.
var granularities = map[string]string{"raw": "1", "hourly": "2", "daily": "3", "weekly": "4", "monthly": "5"}

func newReportsPerformanceCmd(a *app) *cobra.Command {
	var (
		pf          periodFlags
		granularity string
		location    string
		points      bool
	)
	cmd := &cobra.Command{
		Use:   "performance <monitor_id>",
		Short: "Response time and other metrics for one monitor",
		Long: fmt.Sprintf(`Performance metrics for one monitor (avg/min/max/p95 per metric).

Output (JSON):
  {"data":{"report":{...},"aggregation":"Hourly",
   "metrics":[{"location","metric","key","unit","avg","min","max","p95"}]}}
"location" is "all" for the aggregate across locations. --points adds each
metric's time series as "points":[[time,value],...] (large).

--granularity picks the aggregation: raw, hourly, daily, weekly, monthly.
Site24x7 allows only some granularities per period; it rejects the rest.
--location limits the report to one location ID.

`+periodHelp, "24h", strings.Join(timeutil.Names(), ", ")),
		Example: `  s247cli reports performance 355000002275036
  s247cli reports performance 355000002275036 --period 7d --granularity daily
  s247cli reports performance 355000002275036 --period 1h --granularity raw --points`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := checkID("monitor_id", args[0]); err != nil {
				return err
			}
			q, err := pf.query(a, "24h")
			if err != nil {
				return err
			}
			if granularity != "" {
				u, ok := granularities[strings.ToLower(granularity)]
				if !ok {
					return output.Usage("--granularity must be raw, hourly, daily, weekly or monthly, got %q", granularity)
				}
				q.Set("unit_of_time", u)
			}
			if location != "" {
				if err := checkID("--location", location); err != nil {
					return err
				}
				q.Set("locations", location)
			}
			raw, err := a.get(cmd.Context(), "/reports/performance/"+args[0], q)
			if err != nil {
				return err
			}
			rep, err := site24x7.ParsePerformance(raw, points)
			if err != nil {
				return badResponse(err)
			}
			r := a.renderer(cmd)
			warnWindow(a, r, &pf, rep.Report)
			if r.Format == output.Table {
				reportHeader(r, rep.Report)
				fmt.Fprintln(r.Out)
				return r.Write(rep.Metrics, nil, "location", "metric", "unit", "avg", "min", "max", "p95")
			}
			return r.Write(rep, nil)
		},
	}
	pf.add(cmd, "24h")
	f := cmd.Flags()
	f.StringVar(&granularity, "granularity", "", "raw, hourly, daily, weekly or monthly (default: Site24x7 picks)")
	f.StringVar(&location, "location", "", "only this location ID")
	f.BoolVar(&points, "points", false, "include each metric's time series")
	return apiDoc(cmd, scopeReports, "2.0", `{"data":{"report":{"monitor_id","monitor","type","period","from","to"},"aggregation","metrics":[{"location","metric","key","unit","avg","min","max","p95","points"}]}}; "points" only with --points`, "GET /reports/performance/{id}")
}

func newReportsOutagesCmd(a *app) *cobra.Command {
	var (
		pf    periodFlags
		limit int
	)
	cmd := &cobra.Command{
		Use:   "outages <monitor_id>",
		Short: "Outages of one monitor, newest first",
		Long: fmt.Sprintf(`Outages (down, trouble, critical, maintenance) of one monitor, newest first.

Output (JSON):
  {"data":{"report":{...},"outages":[{"id","monitor_id","monitor","type",
   "start","end","duration","reason","comment"}]},"meta":{"count","truncated"}}
"type" is down, trouble, critical or maintenance. For an outage still in
progress, "end" is the end of the window.

With no window flag, the window is the last 7 days up to now, so an outage
in progress today is included. (--period 7d is Site24x7's "Last 7 days",
which ends at midnight and leaves today out.) A JSON warning goes to stderr
when the window ends more than an hour before now.

`+periodHelp, "the last 7 days up to now", strings.Join(timeutil.Names(), ", ")),
		Example: `  s247cli reports outages 355000002275036
  s247cli reports outages 355000002275036 --period 30d -o table`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := checkID("monitor_id", args[0]); err != nil {
				return err
			}
			return runOutages(cmd, a, &pf, "/reports/outage/"+args[0], "7d", "7d", limit)
		},
	}
	pf.add(cmd, "last 7 days up to now")
	cmd.Flags().IntVar(&limit, "limit", 100, "at most this many outages (0 = no limit)")
	return apiDoc(cmd, scopeReports, "2.0", `{"data":{"report":{"monitor_id","monitor","type","period","from","to"},"outages":[{"id","monitor_id","monitor","type","start","end","duration","reason","comment"}]},"meta":{"count","truncated"}}`, "GET /reports/outage/{id}")
}

func newReportsAlarmsCmd(a *app) *cobra.Command {
	var (
		pf    periodFlags
		limit int
	)
	cmd := &cobra.Command{
		Use:   "alarms [monitor_id]",
		Short: "Alarms across all monitors, or for one monitor",
		Long: fmt.Sprintf(`Alarms (down, trouble, critical) raised in the window, newest first.
Without a monitor ID, covers every monitor; with one, also returns that
monitor's availability summary.

Output (JSON): same shape as "reports outages", plus "summary" for one monitor.

`+periodHelp, "24h", strings.Join(timeutil.Names(), ", ")),
		Example: `  s247cli reports alarms
  s247cli reports alarms --period 7d -o table
  s247cli reports alarms 355000002275036 --period 30d`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path := "/reports/alarm"
			if len(args) == 1 {
				if err := checkID("monitor_id", args[0]); err != nil {
					return err
				}
				path += "/" + args[0]
			}
			return runOutages(cmd, a, &pf, path, "24h", "", limit)
		},
	}
	pf.add(cmd, "24h")
	cmd.Flags().IntVar(&limit, "limit", 100, "at most this many alarms (0 = no limit)")
	return apiDoc(cmd, scopeReports, "2.0", `{"data":{"report":{"monitor_id","monitor","type","period","from","to"},"outages":[{"id","monitor_id","monitor","type","start","end","duration","reason","comment"}],"summary":{...}},"meta":{"count","truncated"}}; "summary" only with a monitor_id`, "GET /reports/alarm", "GET /reports/alarm/{id}")
}

// runOutages serves "reports outages" and "reports alarms". rollingDef, if
// set, is the default window ending now (used when no window flag is given).
func runOutages(cmd *cobra.Command, a *app, pf *periodFlags, path, def, rollingDef string, limit int) error {
	var q url.Values
	var err error
	if rollingDef != "" {
		q, err = pf.rolling(a, rollingDef)
	}
	if q == nil && err == nil {
		q, err = pf.query(a, def)
	}
	if err != nil {
		return err
	}
	raw, err := a.get(cmd.Context(), path, q)
	if err != nil {
		return err
	}
	rep, err := site24x7.ParseOutages(raw)
	if err != nil {
		return badResponse(err)
	}
	var meta *output.Meta
	rep.Outages, meta = limitList(rep.Outages, limit)
	r := a.renderer(cmd)
	warnWindow(a, r, pf, rep.Report)
	if r.Format == output.Table {
		reportHeader(r, rep.Report)
		if rep.Summary != nil {
			fmt.Fprintf(r.Out, "availability %.3f%%  down %d\n", rep.Summary.AvailabilityPct, rep.Summary.DownCount)
		}
		fmt.Fprintln(r.Out)
		return r.Write(rep.Outages, meta, site24x7.OutageColumns...)
	}
	return r.Write(rep, meta)
}

func reportHeader(r *output.Renderer, i site24x7.ReportInfo) {
	name := i.Monitor
	if name == "" {
		name = "all monitors"
	}
	fmt.Fprintf(r.Out, "%s  %s  (%s to %s)\n", name, i.Period, i.From, i.To)
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func badResponse(err error) error {
	return output.Errorf(output.ExitAPI, "bad_response", "", "unexpected response from Site24x7: %s", err.Error())
}
