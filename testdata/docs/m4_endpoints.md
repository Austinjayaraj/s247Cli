# Milestone 4 endpoints: Operations Dashboards

These were checked against the "Operations Dashboard" section of
https://www.site24x7.com/help/api/, and called live (read-only) on an IN-DC account on
2026-12-08. The base URL is `https://www.site24x7.<dc>/api`.

| Command | Endpoint | Scope | Version | Docs section |
|---|---|---|---|---|
| dashboards list | GET /dashboard_views | Site24x7.Reports.Read | 2.0 | List Operations Dashboards |
| dashboards get | GET /dashboard_views/{dashboard_viewid} | Site24x7.Reports.Read | 2.0 | Retrieve Operations Dashboard |

The docs also list POST, PUT and DELETE on the same paths, using the scopes
`Reports.Create`, `.Update` and `.Delete`. s247cli does not use them. There is no
endpoint for listing a dashboard's widgets, and no query parameters are documented.

## Response shape

Each record has these fields:

- `dashboard_viewid`: a string; numeric in the docs and live
- `display_name`
- `layout_type`: 1 or 2
- `selection_type`: 0 all monitors, 1 monitor groups, 2 monitors
- `monitors`: an array
- `monitor_groups`: a string
- `subgroup_monitors`: a bool
- `visited_user`
- `social_status`
- `permalink`
- `embed_code`

The list endpoint returns an array of these records.

Live, a dashboard with `selection_type` 0 had no `monitors`, `monitor_groups` or
`subgroup_monitors` key.

## Notes

- `permalink` and `embed_code` are public share links: anyone holding them can view the
  dashboard. The compact output drops them, and `--full` keeps them. The scrubber
  rewrites them to `https://host-N.example.com/`.
- The docs describe `monitor_groups` as a string ("Monitor Group ... Status Page", copied
  from the Status Pages section). s247cli accepts either a comma-separated string or an
  array.
- The `selection_type` values come from the Update section. The Create section omits them.
- A missing ID returns HTTP 404 "Resource not found." (exit 4, verified live).

## Not about dashboards: the GET-only guard and headless token

- `TestClientIsGETOnly` (internal/api) checks that `api.Client` has only `Get` and
  `GetVersion`, and that they send GET with no body.
- `TestEveryCommandIsGETOnly` (internal/cli) runs every command that calls the API and
  fails on any request that is not a GET.
- `S247_ACCESS_TOKEN` was verified live by `TestLiveEnvToken` with an empty config dir and
  only a fresh access token. `auth status --verify`, `status`, `monitors list` and
  `dashboards list` all worked. Nothing was written, and a bad token exited 3.
