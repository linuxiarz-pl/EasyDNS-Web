# Changelog

## 0.1.1 — 2026-11-30

- Simplify the login screen and remove redundant credential and control-room copy.
- Keep only the EasyDNS footer caption, right aligned.
- Replace the negative Configuration sidebar with a reload-and-verification workflow.
- Hide the Multi-server preference when its enabled state is explicitly defined in TOML or the environment; those settings are now authoritative over saved UI preferences.
- Show LOCAL/REMOTE instead of ENV in the server inventory. Keep role editing only for panel-editable nodes; show config-owned role labels read-only with no configuration-source placeholder.


## 0.1.0 — 2026-11-30

- Add Docker Compose deployment through `.env`, including configurable administrator password, existing EasyDNS API tokens and up to 15 remote server tokens, with persistent panel session state.
- Replace Debian `/etc/default/easydns-ui` configuration with protected `/etc/easydns-ui/config.toml`, preserving operator edits across upgrades.
- Introduce per-build, fingerprinted static CSS/JS/SVG filenames with immutable caching, without query-string cache busting. Public application version remains 0.1.0.


- Add optional Metrics **Aggregate / Split / Single** modes to Multi-server: summable counter snapshots, complete-coverage QPS, cache-weighted hit ratio, per-node percentiles and transparent missing data. Existing native EasyDNS API unchanged.
- Remove redundant manual Switch button from the header. Automatic server switch remains CSP-compatible; version unchanged.

- Fix active-server dropdown under strict CSP by using external JavaScript, without a redundant manual Switch button. All server pages and DNS write routes now enforce the selected API context, with an explicit active-server indicator and stale-selection safety. Version remains 0.1.0.

- Independent Go 1.23 web administration panel with RustProxy-inspired OLED visual language.
- Read-only and writable screens mapped to the real EasyDNS Rust 0.1.4 REST API, with no invented endpoints.
- Generated EasyDNS control token read server-side, optional Unix socket, CSRF-protected admin sessions.
- Zone and record operations with ETag conflict protection; DNS diagnostics, upstreams, policies, blocklists, cache and audit.
- Genuine counters sampled every 15 seconds; no synthetic historical data.
- Optional multi-server management, disabled by default and enabled from Configuration, with persistent private settings.
- Managed server registration/removal, UI-only Primary/Secondary/Unassigned labels, health checks and active-server selection.
- Read-only SOA serial comparison across EasyDNS installations via existing native endpoints; no invented cluster or replication APIs.
- Local server control token stays on the Rust installation; remote tokens are stored privately; HTTPS required for remote network URLs.
- Server status displays Health, Readiness, Mode, Uptime and Version in a single desktop row.
- English-only UI and documentation, including a dedicated multi-server setup guide.
- Self-contained `go:embed` binary and independent Debian packages for amd64 and arm64.
- Docker-based Debian package builder, test coverage for mode persistence, remote API routing, token handling and role constraints.
- Five visual reference PNGs and rendered demo screenshots at 1920×1080.
