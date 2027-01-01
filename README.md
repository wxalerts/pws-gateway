# Forgejo archive: wxalerts/pws-gateway

Numbers refer to Forgejo. See [raw records](raw/items) for metadata, discussion and reviews.

## Issues (17)

- [#1](issues/0001.md) (open) Resolve A/B boot and rollback on a real Pi 3B+
- [#2](issues/0002.md) (closed) Confirm CWOP ingest status and the APRS-IS login rules for non-ham CWOP IDs
- [#3](issues/0003.md) (open) Davis Instruments module: evaluate the rtldavis fork
- [#4](issues/0004.md) (closed) Validate the outbox sizing and drop policy in a spike
- [#5](issues/0005.md) (open) Finalize the canonical field list after the sensor test matrix
- [#7](issues/0007.md) (open) Is the data-loss window on power cut acceptable?
- [#9](issues/0009.md) (open) Verify Raspberry Pi Imager custom repository support for distribution
- [#10](issues/0010.md) (open) Fleet simulator: 10,000 MQTT clients against a test broker
- [#11](issues/0011.md) (open) Replace synthetic testdata recordings with real rtl_433 captures
- [#12](issues/0012.md) (open) Fleet observability: version spread, update failure and deferral rates, halt switch
- [#13](issues/0013.md) (closed) Enrol the Pi 4 test target so integration tests can reach it
- [#21](issues/0021.md) (closed) Stations table shows Acurite channel letters as numbers
- [#22](issues/0022.md) (closed) Battery shows OK for stations that report no battery flag
- [#36](issues/0036.md) (closed) Reviewer fails on every PR: scripts/review/coverage.mjs was never committed
- [#37](issues/0037.md) (closed) CI never starts: jobs ask for ubuntu-24.04 and ubuntu-24.04-arm, the runner offers ubuntu-latest
- [#40](issues/0040.md) (closed) govulncheck fails on main: Go toolchain 1.26.11 and x/net v0.62.0
- [#43](issues/0043.md) (open) Fall back to a secondary sensor when the chosen one is silent or stale

Inline review threads are in [review comments](raw/review-comments), named by pull request number and review ID.

## Pull requests (25)

- [#14](pulls/0014.md) (closed) Bump the go-minor-patch group with 2 updates
- [#15](pulls/0015.md) (closed) Bump eslint-plugin-react-refresh from 0.4.26 to 0.5.7 in /web in the npm-minor-patch group across 1 directory
- [#16](pulls/0016.md) (closed) Bump jsdom from 26.1.0 to 31.0.1 in /web
- [#17](pulls/0017.md) (closed) Bump globals from 16.5.0 to 17.14.0 in /web
- [#18](pulls/0018.md) (closed) Bump vitest from 3.2.7 to 5.1.0 in /web
- [#19](pulls/0019.md) (closed) Bump vite from 6.4.6 to 8.3.8 in /web
- [#20](pulls/0020.md) (closed) Bump the npm-all group across 1 directory with 10 updates
- [#23](pulls/0023.md) (closed) Fix Acurite channel display and unknown battery state
- [#24](pulls/0024.md) (closed) M8: CWOP relay specification, vectors and Pi plugin
- [#25](pulls/0025.md) (closed) M7: modem, GPS, RTC and BMP280
- [#26](pulls/0026.md) (closed) M6: signed updater, A/B slots, network manager
- [#27](pulls/0027.md) (closed) Contract v2: per account MQTT topics and one combined obs record
- [#28](pulls/0028.md) (closed) Use the owner's mqtt_key for the V2 topics
- [#29](pulls/0029.md) (closed) AGENTS.md: shared rules (issues, handbook wiki, comments, other developers)
- [#30](pulls/0030.md) (closed) AGENTS.md: every build starts from a Forgejo issue
- [#31](pulls/0031.md) (closed) Measure the outbox sizes and correct how long a backlog drains
- [#32](pulls/0032.md) (closed) Add fleetsim, thousands of simulated gateways against a test broker
- [#33](pulls/0033.md) (closed) Docs: how a Raspberry Pi Imager repository has to be published
- [#34](pulls/0034.md) (closed) Agent rules: file length guidelines and a pull request size limit
- [#35](pulls/0035.md) (closed) Install PR reviewer 2.1.0 (500 lines per file)
- [#38](pulls/0038.md) (closed) Reviewer: add the engine file the coverage.* ignore rule hid
- [#39](pulls/0039.md) (closed) CI: use the runner label the org has
- [#41](pulls/0041.md) (closed) Bump Go toolchain to 1.26.12 and x/net to v0.64.0
- [#42](pulls/0042.md) (open) Check every real capture for unmapped decoder fields
- [#44](pulls/0044.md) (open) Stand in for a chosen sensor that has gone stale

## Labels

- ai-assisted (#c5def5): Contribution written with an AI assistant; welcome, review carefully
- area: ci (#1d76db): Workflows, release signing, images
- area: collector (#1d76db): rtl_433 supervisor, decoding, mapping, discovery
- area: contract (#1d76db): MQTT contract and JSON Schemas shared with the server
- area: docs (#1d76db): Specification, ADRs, guides
- area: hardware (#1d76db): Dongles, hubs, modems, sensors, compatibility
- area: platform (#1d76db): Board adapter, Pi health, USB, time sync
- area: server (#5319e7): Needs a change in the private WxAlerts repos
- area: store (#1d76db): SQLite, rollups, outbox, SD wear
- area: updater (#1d76db): Signed manifest, A/B boot, rollback
- area: uplink (#1d76db): MQTT client, outbox replay, contract payloads
- area: web-ui (#1d76db): Local web UI (React) and its API
- bug (#d73a4a): Something isn't working
- decoder mapping (#0e8a16): Map an rtl_433 model to canonical fields
- dependencies (#0366d6): Pull requests that update a dependency file
- enhancement (#a2eeef): New feature or request
- go (#16e2e2): Pull requests that update go code
- good first issue (#7057ff): Small, well-scoped, no hardware needed
- hardware report (#0e8a16): Compatibility report from a user
- help wanted (#008672): Maintainers would welcome a contribution here
- invalid (#e4e669): This doesn't seem right
- javascript (#168700): Pull requests that update javascript code
- needs hardware (#d93f0b): Cannot be finished without a Pi or an SDR
- question (#d876e3): Further information is requested
- security (#b60205): Signing, auth, key handling
- spec question (#fbca04): The spec is unclear or contradicts the code
- v2 (#bfdadc): Deferred past the first release
- wontfix (#ffffff): This will not be worked on
- Compat/Breaking (#c62828): Breaking change that won't be backward compatible
- Kind/Bug (#ee0701): Something is not working
- Kind/Documentation (#37474f): Documentation changes
- Kind/Enhancement (#84b6eb): Improve existing functionality
- Kind/Feature (#0288d1): New functionality
- Kind/Security (#9c27b0): This is security issue
- Kind/Testing (#795548): Issue or pull request related to testing
- Priority/Critical (#b71c1c): The priority is critical
- Priority/High (#d32f2f): The priority is high
- Priority/Low (#4caf50): The priority is low
- Priority/Medium (#e64a19): The priority is medium
- Reviewed/Confirmed (#795548): Issue has been confirmed
- Reviewed/Duplicate (#616161): This issue or pull request already exists
- Reviewed/Invalid (#546e7a): Invalid issue
- Reviewed/Won't Fix (#eeeeee): This issue won't be fixed
- Status/Abandoned (#222222): Somebody has started to work on this but abandoned work
- Status/Blocked (#880e4f): Something is blocking this issue or pull request
- Status/Need More Info (#424242): Feedback is required to reproduce issue or to continue work

## Milestones

- M1 Repo, CI, schemas, platform adapter (open)
- M2 Collector and station discovery (open)
- M3 Local web UI (open)
- M4 Uplink and outbox (open)
- M5 Claim flow and server ingest (open)
- M6 Updater, manifest and rollback (open)
- M7 Modem, GPS, RTC and BMP280 (open)
- M8 CWOP plugin and dashboard (open)
- M9 Retention tiers and Home Assistant (open)
