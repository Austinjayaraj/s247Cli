package cli

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Austinjayaraj/s247Cli/internal/output"
	"github.com/Austinjayaraj/s247Cli/internal/site24x7"
)

var idPattern = regexp.MustCompile(`^[0-9]{1,30}$`)

// checkID rejects anything that is not a numeric Site24x7 ID, so user input
// never changes the request path.
func checkID(kind, id string) error {
	if !idPattern.MatchString(id) {
		return output.Usage("%s must be a numeric ID, got %q", kind, id)
	}
	return nil
}

// limitList cuts list to n items (n <= 0 means no limit).
func limitList[T any](list []T, n int) ([]T, *output.Meta) {
	meta := &output.Meta{Count: len(list)}
	if n > 0 && len(list) > n {
		meta.Total = len(list)
		list = list[:n]
		meta.Count = n
		meta.Truncated = true
	}
	return list, meta
}

func statusFilter(ms []site24x7.MonitorStatus, ids []int) []site24x7.MonitorStatus {
	if len(ids) == 0 {
		return ms
	}
	want := map[string]bool{}
	for _, id := range ids {
		want[site24x7.StatusName(id)] = true
	}
	out := ms[:0:0]
	for _, m := range ms {
		if want[m.Status] {
			out = append(out, m)
		}
	}
	return out
}

func joinInts(ids []int) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.Itoa(id)
	}
	return strings.Join(parts, ",")
}

func newCurrentStatusCmd(a *app) *cobra.Command {
	var (
		statuses string
		all      bool
		mtype    string
		group    string
		limit    int
	)
	cmd := &cobra.Command{
		Use:   "status [monitor_id]",
		Short: "Current status: what is down right now",
		Long: `Show the live status of your monitors.

With no arguments: monitor counts by status, plus the monitors that need
attention (down, critical, trouble, configuration_error), worst first.

  --all              every monitor, whatever its status (includes suspended)
  --status LIST      only these statuses, comma-separated
  --type TYPE        only one monitor type, e.g. URL, SERVER, DNS
  --group ID         one monitor group (all its monitors unless --status)
  <monitor_id>       one monitor, with per-location results

Statuses: ` + strings.Join(site24x7.StatusNames(), ", ") + `
Monitor IDs come from "s247cli monitors list"; group IDs from
"s247cli monitors groups list".

Output (JSON):
  {"data":{"counts":{"total":3,"up":1,"down":1,...},
           "monitors":[{"id","name","type","status","value","reason","duration","last_polled"}]},
   "meta":{"count":2,"truncated":false}}
Fields with no value are omitted. "value" is the main metric with its unit
(e.g. "856 ms"). One monitor adds "locations"; --group returns
{"id","name","status","monitors":[...]}.

API: GET /monitors/status/count, /current_status, /current_status/{id},
/current_status/group/{id}, /current_status/type/{type}
(scope Site24x7.Reports.Read).`,
		Example: `  s247cli status
  s247cli status --all -o table
  s247cli status --status down,critical
  s247cli status --type URL
  s247cli status --group 113770000041271035
  s247cli status 355000002275036`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			r := a.renderer(cmd)
			var ids []int
			if statuses != "" {
				if all {
					return output.Usage("use either --all or --status, not both")
				}
				var err error
				if ids, err = site24x7.ParseStatusList(statuses); err != nil {
					return output.Usage("%s", err.Error())
				}
			}
			modes := 0
			for _, on := range []bool{len(args) == 1, mtype != "", group != ""} {
				if on {
					modes++
				}
			}
			if modes > 1 {
				return output.Usage("give only one of: a monitor_id, --type, --group")
			}

			switch {
			case len(args) == 1:
				if err := checkID("monitor_id", args[0]); err != nil {
					return err
				}
				raw, err := a.get(ctx, "/current_status/"+args[0], nil)
				if err != nil {
					return err
				}
				var rec map[string]any
				if err := jsonUnmarshal(raw, &rec); err != nil {
					return err
				}
				ms := site24x7.MonitorStatusFrom(rec)
				cols := []string{"id", "name", "type", "status", "metric", "value", "reason", "duration", "last_polled", "tags"}
				if r.Format != output.Table {
					return r.Write(ms, nil, append(cols, "locations")...)
				}
				// Table: the monitor as key/value lines, then one line per location.
				locs := ms.Locations
				ms.Locations = nil
				if err := r.Write(ms, nil, cols...); err != nil {
					return err
				}
				if len(locs) == 0 {
					return nil
				}
				fmt.Fprintln(r.Out)
				return r.Write(locs, nil, "name", "status", "value", "last_polled")

			case group != "":
				if err := checkID("--group", group); err != nil {
					return err
				}
				raw, err := a.get(ctx, "/current_status/group/"+group, nil)
				if err != nil {
					return err
				}
				g, err := site24x7.ParseGroupStatus(raw)
				if err != nil {
					return err
				}
				g.Monitors = statusFilter(g.Monitors, ids)
				site24x7.SortByStatus(g.Monitors)
				var meta *output.Meta
				g.Monitors, meta = limitList(g.Monitors, limit)
				if r.Format == output.Table {
					fmt.Fprintf(r.Out, "Group %s (%s): %s\n\n", g.Name, g.ID, g.Status)
					return r.Write(g.Monitors, meta, site24x7.StatusColumns...)
				}
				return r.Write(g, meta)

			case mtype != "":
				t := site24x7.NormalizeType(mtype)
				raw, err := a.get(ctx, "/current_status/type/"+url.PathEscape(t), nil)
				if err != nil {
					return err
				}
				cs, err := site24x7.ParseCurrentStatus(raw)
				if err != nil {
					return err
				}
				counts := site24x7.CountsOf(cs.Monitors)
				list := statusFilter(cs.Monitors, ids)
				site24x7.SortByStatus(list)
				list, meta := limitList(list, limit)
				if list == nil {
					list = []site24x7.MonitorStatus{}
				}
				if r.Format == output.Table {
					fmt.Fprintf(r.Out, "type %s  %s\n\n", t, countsLine(counts))
					return r.Write(list, meta, site24x7.StatusColumns...)
				}
				return r.Write(map[string]any{"type": t, "counts": counts, "monitors": list}, meta)
			}

			// Overview.
			countsRaw, err := a.get(ctx, "/monitors/status/count", nil)
			if err != nil {
				return err
			}
			counts, err := site24x7.ParseCounts(countsRaw)
			if err != nil {
				return err
			}
			if !all && len(ids) == 0 {
				ids = site24x7.ProblemStatuses
			}
			q := url.Values{
				"group_required":     {"false"},
				"locations_required": {"false"},
				"apm_required":       {"true"},
				"suspended_required": {strconv.FormatBool(all || containsInt(ids, site24x7.StatusSuspended))},
			}
			if len(ids) > 0 {
				q.Set("status_required", joinInts(ids))
			}
			raw, err := a.get(ctx, "/current_status", q)
			if err != nil {
				return err
			}
			cs, err := site24x7.ParseCurrentStatus(raw)
			if err != nil {
				return err
			}
			// Filter again locally: the server filter is a convenience, not a contract.
			list := statusFilter(cs.Monitors, ids)
			site24x7.SortByStatus(list)
			list, meta := limitList(list, limit)
			if list == nil {
				list = []site24x7.MonitorStatus{}
			}
			if r.Format == output.Table {
				fmt.Fprintf(r.Out, "%s\n\n", countsLine(counts))
				if len(list) == 0 && !all && statuses == "" {
					fmt.Fprintln(r.Out, "No monitors need attention.")
					return nil
				}
				return r.Write(list, meta, site24x7.StatusColumns...)
			}
			return r.Write(map[string]any{"counts": counts, "monitors": list}, meta)
		},
	}
	f := cmd.Flags()
	f.StringVar(&statuses, "status", "", "only these statuses, comma-separated (e.g. down,critical)")
	f.BoolVar(&all, "all", false, "every monitor, whatever its status")
	f.StringVar(&mtype, "type", "", "only this monitor type (e.g. URL, SERVER, DNS)")
	f.StringVar(&group, "group", "", "status of one monitor group (numeric group ID)")
	f.IntVar(&limit, "limit", 100, "at most this many monitors (0 = no limit)")
	return apiDoc(cmd, scopeReports, "2.0", `{"data":{"counts":{"total","up","down",...},"monitors":[{"id","name","type","status","value","reason","duration","last_polled"}]},"meta":{"count","truncated"}}; one monitor adds "locations"; --group returns {"id","name","status","monitors":[...]}; --type returns {"type","counts","monitors":[...]}`, "GET /monitors/status/count", "GET /current_status", "GET /current_status/{id}", "GET /current_status/group/{id}", "GET /current_status/type/{type}")
}

func containsInt(list []int, v int) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// countsLine is the one-line status summary printed above status tables.
func countsLine(c site24x7.Counts) string {
	return fmt.Sprintf("total %d  up %d  down %d  critical %d  trouble %d  maintenance %d  suspended %d  config_error %d",
		c.Total, c.Up, c.Down, c.Critical, c.Trouble, c.Maintenance, c.Suspended, c.ConfigurationError)
}
