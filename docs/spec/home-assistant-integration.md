# Home Assistant integration

## Goal

The Pi shows up in Home Assistant, at minimum as a new device on the same
network.

## Design

- Preferred: the Pi advertises over mDNS. The existing wxalerts-homeassistant
  HACS integration auto-discovers it (zeroconf manifest entry) and creates a
  device with all sensors.
- Alternative: UI field for an HA MQTT broker, and the Pi publishes MQTT
  discovery topics. `rtl_433` already ships an HA discovery script to borrow
  from.
- Local-only path works without WxAlerts connectivity.

## Repo notes (2026-11-16)

- The mDNS service name and the HA entity naming are not fixed by the spec.
  They must match whatever the wxalerts-homeassistant integration (a separate
  repository) declares in its zeroconf manifest; coordinate the name there
  before building M9.
- Home Assistant integration is the last build-order item (M9).

## As built: MQTT discovery (issue 37)

The settings page takes a broker URL, username and password. The password is in
`homeassistant.credential`, not in `config.json`. Every 30 seconds the gateway
publishes, retained:

- `homeassistant/sensor/pwsgw_<id>_<station>/<field>/config`, one per field of
  each selected station that has reported a value
- `pwsgw/<id>/<station>`, the newest values from the last 30 minutes, SI units
- `pwsgw/<id>/status`, `online` or `offline` (last will)

`<id>` is random, stored with the list of published topics in
`homeassistant.json`. A field or station that is no longer wanted, and every
entity when the integration is turned off, is removed with an empty retained
config. Changing the broker leaves the entities on the old one. The mDNS path is
not built.
