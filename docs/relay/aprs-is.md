# APRS relay

The Pi can send the weather to APRS-IS under the owner's own amateur callsign,
at the same time as the CWOP relay (issue 36). It is the `relay.aprs` section of
`config.json`, with the same keys as `relay.cwop` and the same packet, formulas,
10 minute interval and backoff (see [CWOP](cwop-aprs-is.md)).

Differences from CWOP:

- The ID must be an amateur callsign, with an optional SSID such as `-13`.
- The passcode is stored in `aprs.credential`.
- The owner is `device` or empty. WxAlerts does not relay to APRS.
- The callsign and SSID must differ from the CWOP relay's when both are on.
- Default server `rotate.aprs.net:14580`.
