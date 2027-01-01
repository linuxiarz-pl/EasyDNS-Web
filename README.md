# EasyDNS Web

## EasyDNS Web 0.7.0: why a name is blocked, DNSSEC, keys and update rules

Made for **EasyDNS 0.1.15**, and works with older servers: pages that need a newer server say so.

- **DNSSEC** tab of a zone: sign it with one button and get the DS record in the pieces a registrar asks for. The tab says when a new DS record has to be entered, during a key or algorithm change too. "Stop signing" first explains the safe order. Zones signed in a configuration file are shown but not changed. Needs EasyDNS 0.1.15.
- **Keys** (menu Zones): make a TSIG key for a router, a secondary or a certificate client, give it a new secret, delete it. The secret is shown **once**, right after it is made; the panel does not store it. HMAC-MD5 is there for old devices such as MikroTik. Needs EasyDNS 0.1.15.
- **Updates** tab of a zone: which key may change which names and record types by dynamic update (RFC 2136). Example for a router with a changing address: make the key `router.example.com`, then on this tab choose it, "exactly this name", `office`, `A AAAA`. Needs EasyDNS 0.1.15.
- **DNSSEC exceptions** (menu Resolver): do not check the signatures of a domain whose owner made a mistake, for an hour up to 30 days or until you remove it. Needs EasyDNS 0.1.15.
- **Is it blocked?** (menu Filtering): choose a name, a record type and a client, and see which list and rule block it. See [Blocking](#blocking).
- **Check** of a block list, downloads on demand and lists for chosen record types. See [Blocking](#blocking).
- **Right now**: the most asked names, clients, blocked and failing names of the last minutes, refreshed by itself.
- **Check** tab of a zone: mistakes in its records, the serial on every name server, delegation and DS in the parent zone.
- **Find records** in all zones, and **replace an address** in all zones after a preview.
- **Pause blocking** for a while; it starts again by itself.
- **History** tab: every saved version of a zone and a way back. Changes on the Records page are saved together.
- **ANAME (ALIAS) records**: put `example.com` itself at a CDN or hosting provider by name. Choose the type `ANAME` when adding a record and give the target with a final dot. Under the record you see the addresses it has now, or why the last lookup failed; the last known addresses stay in use then. History marks versions that came only from new addresses, and Check warns about a target without one. Needs EasyDNS 0.1.14.
- **Zone transfers over TLS**: in the settings of a zone made through the API. On a secondary enter the name in the certificate of the primary and, for a private or self-signed certificate, a CA file on the server or a pin; on a primary check "Give this zone away only over TLS or QUIC". Zones from configuration files are set there. Needs EasyDNS 0.1.14.
- **Reasons**: DNS lookup shows why the server refused or failed (Extended DNS Error), and Metrics shows how many queries came with a valid DNS Cookie. Needs EasyDNS 0.1.14.
- Runs in well under 100 MB with 30 days of samples. The history file is converted at the first start; copy it before the upgrade if you may want to go back to 0.3.0. See [CHANGELOG.md](CHANGELOG.md).

This version implements the **EasyDNS 0.1.9** query-logging contract. The **Query log** page now exposes two independent streams, **Resolver queries** (`resolver-query`) and **Authoritative zones** (`zone-query`), including UDP fast-path and authoritative packet-cache events. Each stream has its own enabled/active state, categories, sampling, output path/format, client anonymization, counters, enable/disable/reopen controls and read-only tail with filters and rotation-aware pagination. The old `/api/v1/logging/query` and `PUT /api/v1/logging` calls are no longer used. Query-log contents require an **admin** API token or the local Unix control socket; read-only tokens may inspect statuses only.

The API returns only a bounded view of the current log file, not a query-history database. Enabled resolver logging with no selected categories remains idle (no writer). Zone logging is independently disabled by default even though its default categories include allowed, cached and errors. Application diagnostics and administrative audit are separate. The supplied 0.1.9 OpenAPI listing omits logging routes, so the panel validates their presence with a separate read-only runtime probe instead of incorrectly reporting a missing route. See [API-MAPPING.md](API-MAPPING.md) and EasyDNS 0.1.9 `docs/query-logging.md`.

Existing blocklist source, protection, client policies, DNS and multi-server workflows from Web 0.1.5 remain available. Native writes still go through the selected server with private credentials, browser-session authentication and CSRF protection.

## Blocking

**Why does a page not work for somebody?** Open Filtering, *Is it blocked?*, enter the name (`ads.example.com`), the record type (browsers ask for `A`, `AAAA` and `HTTPS`) and the address of the client. The client matters, because client policies can choose other lists or block nothing. The answer shows:

| Row | Meaning |
| --- | --- |
| blocked by | the list, with its category; `api` means a rule added in the panel, `types` means the record type itself is blocked |
| rule | the entry of the list that matched; `example.com` also covers the names below it |
| answer | what the client gets: `nxdomain`, `refused`, `null` (0.0.0.0 or ::), `address` or `nodata` |
| client policy | the first policy whose clients include this address |

"Not now, but it will be" means that blocking is paused. *Allow this name for everybody* puts the name on the allowlist. Nothing is looked up in DNS and the check is not written to the query log. It concerns only the name you enter: a name that is a CNAME to a blocked one is blocked too, and response policy zones (RPZ) are not included.

**Is a list all right?** On Blocklists press *Check*. The server reads its stored copy again:

| Row | Meaning |
| --- | --- |
| names it blocks, names it allows | rules in use; AdGuard `@@` rules allow |
| repeated lines | harmless |
| lines with a mistake | left out; the server refuses a list with more than 10 % of them |
| rules only for browsers | cosmetic and similar AdGuard rules, which mean nothing in DNS |

"The list cannot be used" is followed by the reason, for example that it has not been downloaded yet.

**When are lists downloaded?** *Look for new versions every* sets it for all lists: `30m`, `12h`, `1d`, or `0` for never; the server waits at least a minute. A list with a refresh interval of its own keeps it. *Refresh all* asks for new versions at once, and with *even if unchanged* downloads everything again, which helps when a stored copy is damaged.

**A list for some record types.** In the form of a list enter for example `AAAA` in *Only for record types*. The list then blocks only these questions and the others are answered as usual. Empty means all types. Lists from configuration files are changed there (`types`).

## Features

- Overview, zones, primary-zone creation/import, record CRUD, zone transfers, secondary synchronization, DNS NOTIFY and DNSSEC status.
- DNS lookup, upstreams, policies, editable API-owned views/ACL/rate limits, blocklists, cache, sampled metrics, audit, server status and configuration reload.
- **Optional multi-server management**: one central panel for a local EasyDNS installation plus remote installations (for example one Primary and two Secondary DNS servers).
- Server topology with per-server health, actual DNS role counts, automatic active-server selection and read-only zone serial comparison.
- **Metrics: Aggregate / Split / Single** in multi-server mode, with time-range and downsampling controls globally and per chart. Additive QPS rates and counters can be combined, cache ratios are weighted, and latency percentiles remain per-server. No synthetic history or new EasyDNS API endpoints.
- **Single-server mode by default**. Enable Multi-server using `config.toml` (Debian), `.env` (Compose), or the Configuration toggle only when neither source explicitly sets the mode.
- Overview and Metrics: 15-minute, 1-, 6-, 12-, 24-hour, **7-day and 30-day** ranges, Auto/15s/30s/1m/5m/15m/1h server-side downsampling; chart-specific overrides, hover details and measured sample CSV export.
- 15 measured chart types from existing `/api/v1/stats` fields (DNS throughput, sources, result codes, cache, latency, policy, rate limiting, errors); no Prometheus/Grafana scraping or fictitious host CPU data.
- Durable binary key/value history: actual 15-second samples retained **30 days by default**, most recent 24 hours cached in RAM, restored across panel restarts; gaps and counter resets remain missing, including fleet aggregates.
- Secure administrator login, session/CSRF protection, safe confirmations and separate ETag/If-Match concurrency handling for DNS record and zone settings changes.
- Additional zone settings: Secondary AXFR/IXFR parameters and outgoing TSIG; Primary IXFR journal size and TSIG-authenticated RFC 2136 updates.
- Configuration → API diagnostics: compare the selected EasyDNS server OpenAPI contract to panel workflows and run read-only on-disk configuration validation.
- Persistent zone-transfer and audit-log history (default 30-day retention); background archival; structured DNSSEC key, NSEC3 and DS views; uniform Primary/Secondary action buttons.

The panel never invents REST endpoints or server-side capabilities. In particular, the optional “topology” is a **management view**, not a distributed cluster implementation. There is no automatic leader election, quorum, cross-server primary/secondary provisioning, DNS replication setup, or secret distribution. Individual primary and secondary zones can be created through the EasyDNS 0.1.7 API. EasyDNS itself continues to handle native AXFR/IXFR and NOTIFY, configured on the respective DNS installations.

## API GAP and audited persistence (EasyDNS 0.1.7 + Web 0.1.4)

Update the **Rust server to 0.1.7 first**, then deploy Web 0.1.4. From the panel you can now create Primary and Secondary zones, edit API-owned zone settings (primaries, transfer ACL, NOTIFY and key-name references), export the current loaded zone snapshot, and edit/remove API-owned upstreams, block rules, named ACLs and split-horizon views. DNS rate limits support a complete JSON override and a reset to configuration-file values. The panel continues to support record management and ETag concurrency checks. It also edits AXFR/IXFR client options, Primary IXFR journal/DDNS TSIG references, checks advertised API coverage and validates on-disk configuration without reload. Settings edits have their own ETag to detect conflicting administrator changes. Web 0.1.4 also preserves unsaved record edits on 412, renders rejected zone files and pending restarts after reload, and handles file-owned ACL/view collisions as HTTP 409. EasyDNS 0.1.7 persists and verifies Secondary transfers before reporting success, and commits signed zones only after successful signing/cache persistence.

Only API-owned resources can be edited. File-defined objects are explicitly read-only, as are remote blocklist feeds. New Secondary zones do not automatically configure the remote Primary: that installation must authorize AXFR/IXFR separately. Exported zone content is a normalized DNS snapshot, not the original file with comments/includes. See [API-GAPS.md](API-GAPS.md) and [API-MAPPING.md](API-MAPPING.md).

**Replace zone contents:** Deploy the corrected EasyDNS **0.1.7** server and EasyDNS Web **0.1.4** panel together. The editor loads the editable snapshot with its serial ETag. Changing SOA refresh/retry/expire/minimum/TTL, or regular records, now saves the full Primary zone source to disk. Leave the SOA serial unchanged to auto-increment it, or specify an explicitly newer serial. DNSSEC-signed zones export an unsigned editable snapshot and are re-signed on save. A 412 conflict or 422 validation error keeps entered text in the editor; unchanged content is no longer reported as a successful modification. Replacing a zone rewrites it in canonical form and removes original comments/includes. Back up custom zone files first.

## Durable charts and event history

The panel stores measured chart points and captured AXFR/IXFR / audit events in `/var/lib/easydns-ui/history.edkv`. No SQLite or external database is used. **Default retention is 30 days**, configurable with `[panel] retention_days = 30` or `EASYDNS_UI_RETENTION_DAYS=30` (1–365). Data survives process restarts when the state directory is persistent; Docker Compose uses a named volume by default. Charts support 7-day and 30-day periods, and event history is split by node/zone. The DNSSEC tab now parses status JSON into a readable key lifecycle, NSEC3 options and DS records.

The panel captures EasyDNS audit and transfer events every two minutes while running. **Events absent from the source server’s bounded in-memory history cannot be reconstructed**, and measured chart data is not backfilled for outages. See [HISTORY-STORAGE.md](HISTORY-STORAGE.md) for storage mechanics, backup and recovery.

## Technology and visual style

Go 1.27+, `net/http`, `html/template`, `go:embed`, embedded Bootstrap 5.3.6 CSS, one small custom stylesheet, vanilla JavaScript/Canvas charts and local SVG icons. No CDN, frontend build step or external Go modules are required. HTMX and Chart.js were optional preferences; this implementation uses native HTML forms and an embedded Canvas renderer instead.

The panel reads like the zone file it edits: one monospace grid, thin rules and yellow only for unsaved changes or things that need attention. Record changes collect on the page and are saved together. **Dark theme** is in the header and is remembered per browser.

The images under `design/` show the look from before 0.2.0 and are kept only as a record.

## Zone record readability and server inventory (0.1.2-1)

On **Zones → [zone] → Records**, **Hide DNSSEC records** is checked and excludes signatures, DNSKEY and denial-of-existence records from the displayed table while preserving the original DNS data. Uncheck it to see all records; choosing a DNSSEC type (RRSIG, DS and so on) shows its records at once. The filter works with name/type search, and persists across Next/Previous links. Counts in this mode refer to the unfiltered API total. No Prometheus or DNS service changes are needed.

With optional multi-server enabled, the server overview links directly to the **Managed installations** section (`/servers#server-inventory`) and to individual server rows. When disabled, the same URL redirects to **Configuration** with a notice instead of returning 404.

## Install with Debian packages

EasyDNS itself must already be installed and running. Install the matching EasyDNS Web package:

```bash
sudo apt install ./easydns-ui_0.7.0-1_amd64.deb
# On ARM64, use easydns-ui_0.7.0-1_arm64.deb instead.
sudo systemctl status easydns-ui
sudo cat /etc/easydns-ui/panel.password
```

Open `http://127.0.0.1:8088` on the server. Log in with username **`admin`** and the automatically generated password from the file above. An external workstation can use an SSH tunnel:

```bash
ssh -L 8088:127.0.0.1:8088 user@dns-server
# Then browse to http://127.0.0.1:8088 locally.
```

The default listener binds to loopback. Do not expose the HTTP panel publicly; use a TLS reverse proxy or an SSH/VPN tunnel. For browser access via HTTPS, set `trusted_proxies` to the address of your proxy under `[panel]` in `/etc/easydns-ui/config.toml` and restart the service.

The panel's login password is **not** the EasyDNS API token. On the local machine, EasyDNS automatically generates `/etc/easydns/data/control.token` when its TCP REST interface is enabled. The Go backend reads that file directly and sends `Authorization: Bearer` only when talking to the EasyDNS API. No API token appears in HTML/JavaScript. Alternatively, the Go panel can communicate through the local Unix control socket (file permissions still apply).

## Configure one Primary and two Secondary servers (optional)

1. Install EasyDNS on all three machines and configure their real DNS zones and transfer/NOTIFY authorizations using EasyDNS 0.1.7 REST where the zone is API-owned, or native configuration files for file-owned definitions. The panel does not orchestrate all installations automatically.
2. Install EasyDNS Web on **one** machine. Its local EasyDNS instance is the default managed server.
3. Enable the feature. **Debian:** set `[multiserver] enabled = true` in `/etc/easydns-ui/config.toml` and restart the panel. **Docker Compose:** set `EASYDNS_UI_MULTISERVER=true` in `.env` and recreate the container. When neither source explicitly defines the enabled flag, Configuration offers an optional in-panel toggle.
   The new **Servers** navigation item and server selector appear. Selecting a server in the toolbar changes context automatically without a separate Switch button. The **ACTIVE SERVER** bar identifies the API target for normal DNS pages and **Single** Metrics. In **Metrics → Aggregate / Split**, the scope changes to all registered servers and is labeled **FLEET METRICS**. Each server's zone list is separate; use **Servers → Zone comparison** for a multi-server zone view. See [MULTI-SERVER.md](MULTI-SERVER.md) for troubleshooting.
4. Go to **Servers → Add server**. Add `dns-secondary-01` with **Secondary** as the *panel display label*, its HTTPS EasyDNS API URL, and the **generated control token belonging to that remote installation**. Repeat for `dns-secondary-02`.
5. Open **Servers** to see availability and actual DNS role counts. Select a server to operate its normal EasyDNS UI, or choose **Compare zone serials** to check whether the same zone is present and what SOA serial each server reports.
6. Open **Metrics** and choose **Aggregate** (default), **Split**, or **Single**. Aggregate adds rates only while every server has recent readings; incomplete data is marked rather than silently treated as zero. See [MULTI-SERVER.md](MULTI-SERVER.md) for the exact mathematics and limitations.

For a remote token, read the token on its own machine securely (for example through SSH). It is **not** the local token and cannot be retrieved through the existing REST API. Remote API connections must use HTTPS with a trusted certificate. Plain HTTP is accepted only for `localhost`, `127.0.0.1` or `::1` on the panel machine, e.g. via a loopback SSH tunnel. Tokens entered in the UI are stored only in private files under `/var/lib/easydns-ui/tokens/` (0600). Tokens preconfigured in TOML or Compose `.env` are held in process memory. None are returned to the browser.

The panel's **Primary/Secondary labels do not modify the actual server role**. The individual EasyDNS `GET /api/v1/status` response reports the real primary and secondary zone counts. A different SOA serial is a diagnostic observation, not proof that synchronization failed. **No automatic synchronization is orchestrated by the panel across servers**: open an existing secondary zone on the selected server to use EasyDNS's supported manual `POST /api/v1/zones/{zone}/sync` operation.

**Disable Multi-server** by setting `[multiserver] enabled = false` in TOML, or `EASYDNS_UI_MULTISERVER=false` in `.env`, then restarting the panel. If neither source explicitly sets this option, disable it using the Configuration toggle. Previously registered UI-managed connections remain saved for later re-enabling, but remote polling stops.

Explicit TOML and environment values are authoritative: the Multi-server toggle is hidden in Configuration and a previous `settings.json` preference cannot override them. Server names and role labels supplied in TOML or `.env` are read-only in the Servers inventory; labels for panel-added servers remain editable. An explicitly configured local role is read-only as well. The inventory uses only LOCAL/REMOTE badges, not configuration-source badges. The `nodes.json` file holds UI-managed metadata, and `settings.json` stores the optional UI toggle only when configuration does not set it.

See [MULTI-SERVER.md](MULTI-SERVER.md) for an illustrated topology guide, setup, security and limitations.

## Configuration and service

**Debian:** configure the panel using `/etc/easydns-ui/config.toml` (protected, `root:easydns-ui`, mode `0640`). The package creates this file as a Debian conffile; it survives upgrades. The installer separately generates `/etc/easydns-ui/panel.password` and `/etc/easydns-ui/session.key` if they do not exist.

```bash
sudoedit /etc/easydns-ui/config.toml
sudo systemctl restart easydns-ui
sudo journalctl -u easydns-ui -f
```

**Upgrade note for Multi-server users:** Starting from 0.1.1, the panel treats `[multiserver] enabled` in TOML as authoritative. If an older 0.1.0 installation had Multi-server enabled only via the web toggle while `config.toml` still says `enabled = false`, change the TOML value to `true` and restart after upgrading. Existing remote connections and tokens remain saved; they are not deleted.

The TOML file can configure username, password, API URL, API token (or the generated token file), bind address, session settings and up to 15 additional server connections. For an existing installation upgraded from the old `/etc/default/easydns-ui`, copy any custom values to the TOML file; the old shell environment file is no longer sourced by the systemd unit.

**Docker Compose:** copy `.env.example` to `.env`, set `EASYDNS_UI_PASSWORD`, `EASYDNS_API_URL`, and `EASYDNS_API_TOKEN`, and run:

```bash
cp .env.example .env
chmod 600 .env
docker compose up -d --build
```

Each remote server can also be configured with a separate `EASYDNS_UI_SERVER_N_TOKEN`. The container uses a persistent volume for session signing and the server registry. Docker doesn't need a TOML file. The exposed port binds to `127.0.0.1:8088` by default.

See **[CONFIGURATION.md](CONFIGURATION.md)** for complete Debian TOML examples, Docker Compose `.env` variables, security, configuration precedence and fingerprinted static files. A Debian package never installs or alters the Rust DNS server itself. Purging the package removes the panel-owned configuration and credentials; a normal update preserves them.

## Build from source

```bash
make test
make vet
make build
./bin/easydns-ui -version
make deb GOARCH=amd64
make deb GOARCH=arm64
```

### Reproducible Docker-based Debian packaging

Only Docker is required on the build host (no local Go or `dpkg-deb`):

```bash
./scripts/build_deb.sh                         # amd64 + arm64
./scripts/build_deb.sh --arch amd64
./scripts/build_deb.sh --arch arm64 --version 0.4.0-1
make docker-deb ARCH=all
```

The default build image is `golang:1.27-bookworm`, including Debian tools. The Docker build container runs with networking disabled (`--network none`), uses the existing `scripts/build-deb.sh` package definition, and compiles both Linux architectures with `CGO_ENABLED=0`. Packages are placed in `dist/`.

## Project structure

```text
EasyDNS-Web/
├── cmd/easydns-ui/main.go                 # service entry point
├── internal/config/                       # TOML, environment overrides + validation
├── internal/easydns/                      # native EasyDNS REST client/models
├── internal/multiserver/                  # optional node registry + sampling
├── internal/server/                       # HTTP handlers, auth, HTML templates
│   └── web/                               # embedded OLED CSS/JS/icons/templates
├── internal/statekv/                      # local binary KV persistence
├── internal/telemetry/                    # genuine stats samples (RAM + disk)
├── packaging/                             # systemd and Debian maintainer scripts
├── scripts/build_deb.sh                   # Docker package builder
├── scripts/build-deb.sh                   # native Debian package builder
├── design/reference/                      # approved visual references
├── design/screenshots/                    # demo fixture screenshots
├── MULTI-SERVER.md
├── API-MAPPING.md
├── API-GAPS.md
├── HISTORY-STORAGE.md
├── UI-STRUCTURE.md
├── DESIGN-SYSTEM.md
└── SECURITY.md
```

## API and operational limits

The logging and protection API contract was checked against the supplied **EasyDNS Rust 0.1.9** source (`docs/api.md`, `docs/query-logging.md`, `crates/dns-api/src/{handlers,lib}.rs`). Older management endpoints have historical compatibility constraints; verify the selected server version before deployment. All native operations go through the real `/api/v1/...` endpoints. URLs such as `/servers`, `/configuration/multi-server`, and `/ui/telemetry` are **Go panel routes, not EasyDNS API endpoints**.

`GET /api/v1/stats` supplies counters and latency snapshots, not native historical time series. The Go panel polls every 15 seconds and archives measured samples in its private binary store for 30 days by default; 24 hours are cached in RAM. It also archives events received from EasyDNS transfer and audit REST endpoints, but cannot recover events already lost from the native in-memory rings during a panel outage. EasyDNS 0.1.9 supplies independent bounded resolver/zone query-log tails, **not** a searchable long-term query-history database. There is no live transfer queue progress or native cluster membership. File-owned definitions remain read-only through the panel. See [API-GAPS.md](API-GAPS.md) and [HISTORY-STORAGE.md](HISTORY-STORAGE.md).

## Documentation

- [HISTORY-STORAGE.md](HISTORY-STORAGE.md) — binary persistence, 30-day retention, backups and event-capture limits.
- [MULTI-SERVER.md](MULTI-SERVER.md) — optional server management, topology and setup.
- [API-MAPPING.md](API-MAPPING.md) — REST routes, JSON fields and UI actions.
- [UI-STRUCTURE.md](UI-STRUCTURE.md) — navigation and form interactions.
- [API-GAPS.md](API-GAPS.md) — unsupported or read-only operations.
- [DESIGN-SYSTEM.md](DESIGN-SYSTEM.md) — colours of both themes, tables, record editing and charts.
- [SECURITY.md](SECURITY.md) — login, secrets, HTTPS and trust boundaries.

Panel source: MIT. Embedded Bootstrap CSS: MIT, see [THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md). RustProxy is a visual reference only and is not included as a dependency.

Query logging control in the panel includes event categories and `sample_every`
(1 = all allowed/cache requests, 100 = one in 100; blocked/errors never sampled).
For the resolver-cache hit-ratio graph, missing measured intervals remain gaps;
the inherited short-range Auto view uses 1-minute measured buckets.
