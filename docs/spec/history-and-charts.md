# History and charts

## Goal

Multi-day and multi-month history on the web UI.

## Design

- Local: SQLite rollups, user-set cadence (minimum 10 minutes), range picker,
  per-field overlays.
- Server side: the same history appears on the WxAlerts PWS dashboard, limited
  by retention tier.
- Export CSV from both.
- Aggregations follow the same rules as the uplink (vector wind, rain deltas).

Updated 2026-11-16 in repo: local charts use uPlot, served from the Go binary
with the rest of the React SPA (see [Local web UI](local-web-ui.md)).

## As built: the dashboard (issue 34)

The front page shows current conditions and history. Each kind of reading comes
from the station the combined upload would use (`composite` in the config, else
the only selected station that reports it).

`GET /api/history?station=KEY&since=RFC3339` reads the stored rollups, at most a
year back, and returns `step_s` and `readings`. The step is a multiple of 5
minutes chosen to give at most about 500 points. Gauges are averaged, gusts keep
the peak, directions are averaged as vectors and rain is the amount counted in
the step. Rollups are written in batches, so the newest 15 minutes can be
missing. `/api/readings` is the in-memory live buffer and is not history.
