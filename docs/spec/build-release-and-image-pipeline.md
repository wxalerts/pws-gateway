# Build, release and image pipeline

## Goal

Free CI via GitHub, reproducible SD card images.

## Design

- Public repo with GitHub Actions. Verify arm64 runner availability for public
  repos. QEMU is the fallback (slower).
- pi-gen based image build. Output: flashable image plus signed update bundles.
- `rtl_433` is GPL-2.0: run it as a separate process and publish source as
  required. Pick the project license accordingly.
- Update manifest service on the WxAlerts side drives staged rollouts.
- Image includes first-boot setup (AP hotspot, claim code).

## Decisions (Nov 16)

- License: MIT, in a new public GitHub repo.
- GPL tools (`rtl_433`, rtldavis) run as separate processes. CI publishes their
  corresponding source with each release, and the repo carries a `NOTICE`
  file.
- Raspberry Pi only at launch. Board-specific code sits behind a platform
  adapter. Build multi-arch containers (arm64 and amd64) so Tier 2 boards stay
  possible later.
- 64-bit only. Pi Zero W, Pi 2 and Pi 1 are not supported.
- Signing secret is held in Infisical. See
  [Auto-update and rollback](auto-update-and-rollback.md) for the CI signing
  design.
- Distribution through Raspberry Pi Imager's custom repository option. Verified
  from the documentation, see "Raspberry Pi Imager repository" below.
- Specs move into the repo for development: contract, JSON Schemas, conventions
  file, milestones with acceptance tests. (Done: this directory.)

Updated 2026-11-16 in repo:

- The repo is `wxalerts/pws-gateway`, public from the first commit, MIT. The
  "Repo and org name" open item is resolved.
- The CI signing design is approved. The build job (no secrets, runs on PRs)
  and a disabled sign job (tags from `main`, protected environment, Infisical
  OIDC) are being scaffolded in M1. The sign job stays disabled until the
  Infisical machine identity exists.
- The daemon is a single static Go binary cross-compiled with
  `CGO_ENABLED=0 GOARCH=arm64`; SQLite uses `modernc.org/sqlite` so no cross C
  toolchain is needed. The React SPA is built with Node 22 and embedded with
  `go:embed`.
- Update bundles are hosted on object storage behind the WxAlerts manifest
  service (per the Auto-update decisions), not on GitHub Releases as the
  original Design bullet said. GitHub Releases carry the flashable image and
  the GPL source tarballs.

## Raspberry Pi Imager repository

Read from the Imager sources and documentation on 2026-12-21 (issue 9). Not yet
tried with a real image.

A third-party list cannot be added to Imager's default list from our side. The
user has to point Imager at it once, in one of these ways:

- Imager 2.x: App Options, Content Repository, Edit, "Use custom URL" (or "Use
  custom file"), then Apply & Restart. Imager switches to that list instead of
  the default one until it is set back.
- Imager 2.0.3 and later: a link, `rpi-imager://open?repo=<url>`. Imager asks the
  user to confirm a remote repository. This is the best fit for a button on the
  setup page. A downloaded `.rpi-imager-manifest` file opens in Imager too.
- Any version: `rpi-imager --repo <url>`, which needs a terminal or a shortcut.

The list is one JSON document with a top level `os_list` array and an optional
`imager` object. Each image entry needs all of these:

| Key | Content |
| --- | --- |
| `name`, `description`, `icon` | shown in the OS list; icon 40x40 SVG or PNG |
| `url` | the compressed image: `.xz`, `.gz` or `.zip`; prefer `.xz` |
| `image_download_size` | compressed size in bytes |
| `extract_size`, `extract_sha256` | size and SHA-256 of the image after decompression |
| `release_date` | `YYYY-MM-DD` |
| `devices` | board tags, for example `["pi4", "pi5"]`; take the exact tags from the official list when publishing |

- Checksums: Imager refuses an image whose decompressed hash differs from
  `extract_sha256`. It is a corruption check, not a signature: whoever can change
  the list can change the hash, so the list and the images are served over HTTPS
  from storage only the release job can write.
- Updates: there is no push. A release uploads the image under a new versioned
  name and then replaces the JSON with the new `url`, sizes, hash and date. Old
  images stay so a list already loaded keeps working.
- Customisation: set `"init_format": "none"`, because first boot setup is ours.
  Leaving the key out makes Imager 1.x treat the image as `systemd`.
- Imager reports the chosen image to Raspberry Pi's statistics service unless the
  user opts out.

Not stated by the documentation, so to be checked with a first image: whether a
third-party list needs `imager.devices`, how long a fetched list is cached, and
whether plain HTTP is refused.

Sources: the `rpi-imager` README, `doc/json-schema/os-list-schema.json`,
`doc/schema-notes.md`, `doc/os_customisation_formats.md` and release notes for
2.0.3; <https://www.raspberrypi.com/news/how-to-add-your-own-images-to-imager/>;
<https://www.raspberrypi.com/documentation/computers/imager.html>.

## Open

- GitHub arm64 runner availability for public repos; QEMU fallback otherwise.
- rtldavis needs an older Go toolchain according to reports; pin it in CI when
  the Davis module is built (post-v1).
