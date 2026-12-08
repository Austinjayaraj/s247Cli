package cli

import (
	"encoding/json"
	"net/url"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Austinjayaraj/s247Cli/internal/output"
	"github.com/Austinjayaraj/s247Cli/internal/site24x7"
)

// apiV21 is the version Site24x7 documents for Retrieve Monitor (by ID and
// by name) and the Monitor Groups endpoints.
const apiV21 = "2.1"

func jsonUnmarshal(raw json.RawMessage, v any) error {
	if err := json.Unmarshal(raw, v); err != nil {
		return output.Errorf(output.ExitAPI, "bad_response", "", "unexpected response from Site24x7: %s", err.Error())
	}
	return nil
}

func newMonitorsCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "monitors",
		Aliases: []string{"monitor", "mon"},
		Short:   "List and inspect monitor configuration",
		Long: `Monitor configuration: what is monitored, how often, and from which groups.
For live up/down state use "s247cli status".

API: GET /monitors, /monitors/{id}, /monitors/name/{name}, /monitor_groups,
/monitor_groups/{id} (scope Site24x7.Admin.Read).`,
		Example: `  s247cli monitors list
  s247cli monitors list --type URL --state active
  s247cli monitors get 355000002275036
  s247cli monitors groups list`,
	}
	cmd.AddCommand(newMonitorsListCmd(a), newMonitorsGetCmd(a), newGroupsCmd(a))
	return cmd
}

func newMonitorsListCmd(a *app) *cobra.Command {
	var (
		mtype, state, name string
		limit              int
		full               bool
	)
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List monitors",
		Long: `List monitors with a compact summary of each.

Output (JSON):
  {"data":[{"id","name","type","state","target","check_frequency_min"}],
   "meta":{"count":N,"truncated":false}}
"state" is active or suspended. "target" is what the monitor checks (URL,
host or domain) when the monitor type has one. --full returns the API's
records unchanged instead.

Filters are applied locally (the API has none): --type matches the type code
exactly (URL, SERVER, DNS, ...), --name matches part of the name, any case.`,
		Example: `  s247cli monitors list
  s247cli monitors list --type URL
  s247cli monitors list --state suspended -o table
  s247cli monitors list --name checkout --full`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if state != "" && state != "active" && state != "suspended" {
				return output.Usage("--state must be active or suspended, got %q", state)
			}
			raw, err := a.get(cmd.Context(), "/monitors", nil)
			if err != nil {
				return err
			}
			var recs []map[string]any
			if err := jsonUnmarshal(raw, &recs); err != nil {
				return err
			}
			t := site24x7.NormalizeType(mtype)
			needle := strings.ToLower(name)
			var compact []site24x7.Monitor
			var fulls []map[string]any
			for _, rec := range recs {
				m := site24x7.MonitorFrom(rec)
				if t != "" && m.Type != t {
					continue
				}
				if state != "" && m.State != state {
					continue
				}
				if needle != "" && !strings.Contains(strings.ToLower(m.Name), needle) {
					continue
				}
				compact = append(compact, m)
				fulls = append(fulls, rec)
			}
			r := a.renderer(cmd)
			if full {
				list, meta := limitList(fulls, limit)
				if list == nil {
					list = []map[string]any{}
				}
				return r.Write(list, meta, site24x7.MonitorColumns...)
			}
			list, meta := limitList(compact, limit)
			if list == nil {
				list = []site24x7.Monitor{}
			}
			return r.Write(list, meta, site24x7.MonitorColumns...)
		},
	}
	f := cmd.Flags()
	f.StringVar(&mtype, "type", "", "only this monitor type code (e.g. URL, SERVER, DNS)")
	f.StringVar(&state, "state", "", "only active or suspended monitors")
	f.StringVar(&name, "name", "", "only monitors whose name contains this text (any case)")
	f.IntVar(&limit, "limit", 100, "at most this many monitors (0 = no limit)")
	f.BoolVar(&full, "full", false, "print the API's records unchanged")
	return apiDoc(cmd, scopeAdmin, "2.0", `{"data":[{"id","name","type","state","target","check_frequency_min"}],"meta":{"count","truncated"}}; --full: the API records`, "GET /monitors")
}

func newMonitorsGetCmd(a *app) *cobra.Command {
	var full bool
	cmd := &cobra.Command{
		Use:   "get <monitor_id | name>",
		Short: "Show one monitor's configuration",
		Long: `Show one monitor by numeric ID, or by its exact display name.

Output: the compact form {"id","name","type","state","target",
"check_frequency_min"}; --full returns the API's record unchanged (all
settings for that monitor type).

Exit code 4 if no monitor matches.`,
		Example: `  s247cli monitors get 355000002275036
  s247cli monitors get "Checkout API" --full`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.client()
			if err != nil {
				return err
			}
			path := "/monitors/" + args[0]
			if !idPattern.MatchString(args[0]) {
				if strings.TrimSpace(args[0]) == "" {
					return output.Usage("monitor name is empty")
				}
				path = "/monitors/name/" + url.PathEscape(args[0])
			}
			raw, err := c.GetVersion(cmd.Context(), path, nil, apiV21)
			if err != nil {
				return apiError(err)
			}
			var rec map[string]any
			if err := jsonUnmarshal(raw, &rec); err != nil {
				return err
			}
			r := a.renderer(cmd)
			if full {
				return r.Write(rec, nil)
			}
			return r.Write(site24x7.MonitorFrom(rec), nil, site24x7.MonitorColumns...)
		},
	}
	cmd.Flags().BoolVar(&full, "full", false, "print the API's record unchanged")
	return apiDoc(cmd, scopeAdmin, apiV21, `{"data":{"id","name","type","state","target","check_frequency_min"}}; --full: the API record`, "GET /monitors/{id}", "GET /monitors/name/{name}")
}

func newGroupsCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "groups",
		Aliases: []string{"group"},
		Short:   "List and inspect monitor groups",
		Long: `Monitor groups bundle monitors. Output (JSON):
  {"data":[{"id","name","description","monitor_count","monitor_ids"}],"meta":{...}}
For a group's live status use "s247cli status --group <id>".`,
		Example: `  s247cli monitors groups list
  s247cli monitors groups get 113770000041271035`,
	}
	var (
		limit     int
		full      bool
		subgroups bool
	)
	list := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List monitor groups",
		Long: `List monitor groups. --subgroups also fetches each group's subgroups.
--full returns the API's records unchanged.`,
		Example: "  s247cli monitors groups list\n  s247cli monitors groups list --subgroups -o table",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := a.client()
			if err != nil {
				return err
			}
			var q url.Values
			if subgroups {
				q = url.Values{"subgroup_required": {"true"}}
			}
			raw, err := c.GetVersion(cmd.Context(), "/monitor_groups", q, apiV21)
			if err != nil {
				return apiError(err)
			}
			r := a.renderer(cmd)
			if full {
				var recs []map[string]any
				if err := jsonUnmarshal(raw, &recs); err != nil {
					return err
				}
				out, meta := limitList(recs, limit)
				if out == nil {
					out = []map[string]any{}
				}
				return r.Write(out, meta, site24x7.GroupColumns...)
			}
			gs, err := site24x7.ParseGroups(raw)
			if err != nil {
				return jsonUnmarshal(raw, &[]any{})
			}
			out, meta := limitList(gs, limit)
			return r.Write(out, meta, site24x7.GroupColumns...)
		},
	}
	list.Flags().IntVar(&limit, "limit", 100, "at most this many groups (0 = no limit)")
	list.Flags().BoolVar(&full, "full", false, "print the API's records unchanged")
	list.Flags().BoolVar(&subgroups, "subgroups", false, "include subgroups")

	var getFull bool
	get := &cobra.Command{
		Use:     "get <group_id>",
		Short:   "Show one monitor group",
		Long:    "Show one monitor group by numeric ID. --full returns the API's record unchanged. Exit code 4 if it does not exist.",
		Example: "  s247cli monitors groups get 113770000041271035",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := checkID("group_id", args[0]); err != nil {
				return err
			}
			c, err := a.client()
			if err != nil {
				return err
			}
			raw, err := c.GetVersion(cmd.Context(), "/monitor_groups/"+args[0], nil, apiV21)
			if err != nil {
				return apiError(err)
			}
			var rec map[string]any
			if err := jsonUnmarshal(raw, &rec); err != nil {
				return err
			}
			r := a.renderer(cmd)
			if getFull {
				return r.Write(rec, nil)
			}
			return r.Write(site24x7.GroupFrom(rec), nil, "id", "name", "description", "monitor_count", "monitor_ids")
		},
	}
	get.Flags().BoolVar(&getFull, "full", false, "print the API's record unchanged")
	apiDoc(list, scopeAdmin, apiV21, `{"data":[{"id","name","description","monitor_count","monitor_ids","subgroups"}],"meta":{"count","truncated"}}; --full: the API records`, "GET /monitor_groups")
	apiDoc(get, scopeAdmin, apiV21, `{"data":{"id","name","description","monitor_count","monitor_ids"}}; --full: the API record`, "GET /monitor_groups/{id}")
	cmd.AddCommand(list, get)
	return cmd
}
