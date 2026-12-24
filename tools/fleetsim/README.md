# fleetsim

Connects simulated gateways to a test broker and reports how it copes. Each
device has its own login, sends one `obs` and one `tel` every 15 minutes at its
hash offset (`uplink.Offset`), leaves 15 seconds between its messages and backs
off on reconnect like the real gateway. Payloads are built from the contract
types and validated against `schemas/`.

```
go run ./tools/fleetsim -devices 10000 -secret SEED -users users.csv
go run ./tools/fleetsim -devices 10000 -secret SEED -duration 30m
```

- `-users` writes `user_id,password,is_superuser` rows and exits. Load them into
  the test broker's user database first. The passwords derive from `-secret`, so
  use the same value for both commands. `-secret` is required with `-users` and
  with `-allow-remote`; against a local broker it defaults to a fixed seed.
- `-speed 15` runs a 15 minute cycle in one minute. It multiplies the message
  rate by 15 as well and stamps payloads with the accelerated clock, so timestamps run ahead of real time, so raise a per-device rate limit or leave it at 1 when
  testing that limit.
- `-account ""` uses the v1 topics.
- A broker that is not on this machine is refused without `-allow-remote`.
- 10,000 devices need as many sockets: `ulimit -n 20000` on Linux.

Progress goes to stderr and a JSON report to stdout: connections, reconnects,
errors, acknowledged and failed publishes, peak and mean rate, and the time to
PUBACK.
