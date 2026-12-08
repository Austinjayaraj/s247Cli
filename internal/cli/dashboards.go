package cli

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/Austinjayaraj/s247Cli/internal/site24x7"
)

func newDashboardsCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "dashboards",
		Aliases: []string{"dashboard", "dash"},
		Short:   "List and inspect Operations Dashboards",
		Long: `Operations Dashboards: which monitors or monitor groups each dashboard shows.
For the live status behind a dashboard, use "s247cli status --group <id>" with
one of its monitor_group_ids.

API: GET /dashboard_views, /dashboard_views/{id} (scope Site24x7.Reports.Read).`,
		Example: `  s247cli dashboards list
  s247cli dashboards get 113770000041403073`,
	}
	cmd.AddCommand(newDashboardsListCmd(a), newDashboardsGetCmd(a))
	return cmd
}

const dashboardShape = `{"id","name","selection","monitor_group_ids","monitor_ids","subgroup_monitors","layout"}`

func newDashboardsListCmd(a *app) *cobra.Command {
	var (
		name  string
		limit int
		full  bool
	)
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List Operations Dashboards",
		Long: `List Operations Dashboards.

Output (JSON):
  {"data":[` + dashboardShape + `],
   "meta":{"count":N,"truncated":false}}
"selection" is all_monitors, monitor_groups or monitors: it says which of
monitor_group_ids / monitor_ids applies. Share links (permalink, embed_code)
are left out because anyone holding them can view the dashboard; --full
returns the API's records unchanged, links included.

--name matches part of the name, any case (filtered locally).`,
		Example: `  s247cli dashboards list
  s247cli dashboards list --name noc -o table`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			raw, err := a.get(cmd.Context(), "/dashboard_views", nil)
			if err != nil {
				return err
			}
			var recs []map[string]any
			if err := jsonUnmarshal(raw, &recs); err != nil {
				return err
			}
			needle := strings.ToLower(name)
			compact := []site24x7.Dashboard{}
			fulls := []map[string]any{}
			for _, rec := range recs {
				d := site24x7.DashboardFrom(rec)
				if needle != "" && !strings.Contains(strings.ToLower(d.Name), needle) {
					continue
				}
				compact = append(compact, d)
				fulls = append(fulls, rec)
			}
			r := a.renderer(cmd)
			if full {
				list, meta := limitList(fulls, limit)
				return r.Write(list, meta, "dashboard_viewid", "display_name", "selection_type", "monitor_groups")
			}
			list, meta := limitList(compact, limit)
			return r.Write(list, meta, site24x7.DashboardColumns...)
		},
	}
	f := cmd.Flags()
	f.StringVar(&name, "name", "", "only dashboards whose name contains this text (any case)")
	f.IntVar(&limit, "limit", 100, "at most this many dashboards (0 = no limit)")
	f.BoolVar(&full, "full", false, "print the API's records unchanged (includes share links)")
	return apiDoc(cmd, scopeReports, "2.0", `{"data":[`+dashboardShape+`],"meta":{"count","truncated"}}`, "GET /dashboard_views")
}

func newDashboardsGetCmd(a *app) *cobra.Command {
	var full bool
	cmd := &cobra.Command{
		Use:   "get <dashboard_id>",
		Short: "Show one Operations Dashboard",
		Long: `Show one Operations Dashboard by numeric ID (from "s247cli dashboards list").

Output: the compact form ` + dashboardShape + `.
--full returns the API's record unchanged, share links included.

Exit code 4 if it does not exist.`,
		Example: "  s247cli dashboards get 113770000041403073",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := checkID("dashboard_id", args[0]); err != nil {
				return err
			}
			raw, err := a.get(cmd.Context(), "/dashboard_views/"+args[0], nil)
			if err != nil {
				return err
			}
			var rec map[string]any
			if err := jsonUnmarshal(raw, &rec); err != nil {
				return err
			}
			r := a.renderer(cmd)
			if full {
				return r.Write(rec, nil)
			}
			return r.Write(site24x7.DashboardFrom(rec), nil, site24x7.DashboardColumns...)
		},
	}
	cmd.Flags().BoolVar(&full, "full", false, "print the API's record unchanged (includes share links)")
	return apiDoc(cmd, scopeReports, "2.0", `{"data":`+dashboardShape+`}`, "GET /dashboard_views/{id}")
}
