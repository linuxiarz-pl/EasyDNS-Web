# Changelog

## 0.7.0: why is a name blocked, and is a list all right

Works with EasyDNS 0.1.9 and newer; nothing has to be changed on the server.

- **Is it blocked?** (menu Filtering): give a name, a record type and the address of a client, and see whether filtering stops it, which list and rule do it, what the client gets instead and which client policy applies. The name can be allowed from there. Blocked entries of the query log have a **Why?** link to it.
- Blocklists: **Check** reads the copy of a list the server has and counts the names it blocks and allows, repeated lines, lines with a mistake and rules meant only for browsers. It also says why a list cannot be used.
- Blocklists: the time between downloads of all lists can be changed on the page. Until now it was only shown.
- Blocklists: **even if unchanged** next to Refresh all, and **Download it again** after a check, get the whole list also when its server says it has not changed.
- A list can block only chosen record types, such as `AAAA` or `HTTPS`.
- The download table shows the number of rules, "Not yet" instead of "Failed" for a list nobody has downloaded, and the result of a refresh in plain words. Intervals are written as `1d`, not `86400s`.
- The server API page checks the two new operations.

## 0.6.1: DNSSEC records hidden by default

- Records: **Hide DNSSEC records** is checked by default. Uncheck it to see all records; choosing a DNSSEC type such as RRSIG or DS shows its records at once.

## 0.6.0: DNSSEC, keys and update rules

The new parts need EasyDNS 0.1.15; with older servers the pages say so and everything else works as before.

- DNSSEC tab: sign a zone, change the algorithm, the denial of existence and the lifetime of keys, confirm a DS record, stop signing. The DS record is shown in the pieces a registrar's form asks for.
- Keys: TSIG keys with their uses; make, new secret, delete. A secret is shown once and never stored by the panel.
- Updates tab: which key may change which records of a zone by dynamic update.
- DNSSEC exceptions: domains whose signatures the resolver does not check, with an end and a reason.
- The API page checks the 13 new operations.

## 0.5.0: ANAME records and transfers over TLS

The new parts need EasyDNS 0.1.14; with older servers they are not shown and everything else works as before.

- ANAME (ALIAS) records can be added and edited, on the Records page and in the form. The addresses the target has now, or the reason of a failed lookup, are under the record.
- History says when a version came only from new addresses of an ANAME target. Check reports a target without an address.
- Zone settings: transfers over TLS with a certificate name, CA file and pins on a secondary; "only over TLS or QUIC" on a primary. Details of a zone show which is in use.
- DNS lookup shows the reason the server gives for an error (Extended DNS Error).
- Metrics of a single server show queries with a valid DNS Cookie.

## 0.4.1: zone check without IPv6

- Check shows IPv6 addresses of name servers as not checked when the server has no IPv6 (EasyDNS 0.1.13).

## 0.4.0: less memory, watching and changing all zones

The new pages need EasyDNS 0.1.12; older servers keep working and the pages say what is missing.

- Uses far less memory. With 30 days of samples of two servers the peak went from 824 MB to 66 MB, a 30-day chart takes 0.3 s instead of 8 s, and the history file shrinks from 282 MB to 43 MB.
- **The history file is converted at the first start and version 0.3.0 cannot read it afterwards.** Copy `/var/lib/easydns-ui/history.edkv` before the upgrade if you may want to go back.
- Right now (Activity): the most asked names, clients, blocked, missing and failed names of the last 5, 15 or 60 minutes. Refreshes by itself. A blocked name can be allowed from there.
- Check (on each zone): mistakes in the records, the serial on every name server, delegation and DS in the parent zone, each with a hint what to do.
- Find records: search names and values in all zones.
- Replace an address: a new address or host name in place of an old one in all zones, with a preview and a choice of zones.
- Blocking can be paused for a while; it starts again by itself. The start page shows it.
- Charts no longer show a gap where a rate was exactly zero.

## 0.3.0: zone history, saving in one step, more statistics

Made for EasyDNS 0.1.11; older servers keep working.

- Fixed: editing a TXT record could publish broken text. EasyDNS before 0.1.11 returns `v=spf1 mx -all` without quotes and joins the words when it is saved that way. The panel now sends such text in quotes.
- Zone history with the difference between versions, and restoring an earlier one.
- Changes collected on the Records page are saved in one step: all of them or none.
- Queries for each zone; record types, transports, resolver, zone traffic and process counters on Metrics.
- Records that EasyDNS generates for DNSSEC no longer offer Edit and Delete.
- Dates are shown in the time zone of the panel server instead of UTC.
- Rejected operations in the audit log are marked as failed, not as successful.
- The classic look is removed.
- Text, buttons and labels in headings, tables and forms line up; the header fits on a phone.

## 0.2.0: zone file look, light and dark

- New look built around the zone file, with the menu at the top. The start page puts zones that need attention first.
- Record changes collect on the Records page, are shown as a diff and are saved together: deletions, edits, then additions. Every write is guarded by the serial the previous one returned. Saving stops at the first error and keeps the rest on the page. This is not one transaction: changes saved before the error stay saved.
- **Dark theme** in the header switches without reloading, so unsaved record changes stay. Light is the default.
- One time slider reads all charts at the same moment. Chart colours were checked for colour blindness in both themes.
- **Classic look** in the footer brings back the previous look. Theme and look are remembered per browser.

## 0.1.7: security audit fixes

- Build with Go 1.27 and Alpine 3.25; CI runs `govulncheck` and pins actions to commits.
- New `trusted_proxies` setting. The sign-in limit counts real clients behind a proxy, and the cookie becomes Secure (with HSTS) when the proxy reports HTTPS.
- Signing out ends the session on the server. **Sign out everywhere** is on the Configuration page. **Everybody has to sign in again after this update.**
- Body size limits apply before a form is parsed. Sign-in attempts are counted before the password check, and the sign-in page no longer shows the configured username.
- Blocklist pages no longer show the query, login or fragment of a source URL.
- Zone names made only of dots are rejected, and the API client refuses `.` and `..` path segments.
- The systemd unit restricts system calls, namespaces, writable-executable memory, clock, hostname and kernel log access.
- Saving or deleting a blocklist source and saving query log settings now confirm the result.
- The Policies page no longer stops halfway when the server returns no client policies.

## 0.1.6 — EasyDNS 0.1.9 query-logging API alignment

- Replace removed `/logging/query` and `PUT /logging` endpoints with the independent `/logging/resolver-query` and `/logging/zone-query` GET/PUT endpoints. Actions now target `/enable`, `/disable` and `/reopen` for the selected stream.
- Add separate Resolver queries and Authoritative zones tabs with independent config and status (requested `enabled` versus real writer `active`, sampled/dropped/written/error counters). Explain idle mode with no selected categories and admin-only tail permissions.
- Preserve full stream config when saving category, sample, privacy, format and path changes. Add `source` filter, HTML-safe JSONL/text rendering, bounded pagination and stream-preserving rotation cursors. Reject unknown stream paths and invalid form values.
- Add a read-only runtime logging probe to API diagnostics (the native 0.1.9 OpenAPI omits logging routes) and Go regression tests for request mapping, stream isolation, credentials, CSRF, HTML escaping, 403 role errors and obsolete API detection.
- Requires EasyDNS server 0.1.9 for query logging; application diagnostics and audit are unaffected.

## 0.1.5 - DNS protection and query-log control

- Align blocklist actions, disable Refresh all when no sources exist, use enabled checkboxes in feed list/editor.
- Add category filters and sampling rate to query-log configuration; support high-QPS EasyDNS query logger.
- Explain gaps in resolver-cache hit-ratio charts and use measured one-minute buckets for short Auto views; preserve undefined intervals.

- Add API-owned blocklist source creation, editing, validation, per-feed refresh, refresh-all, status, enable/disable and explicit typed delete confirmation.
- Expose global DNS protection switch and per-client list/group profiles through the EasyDNS REST API.
- Add dedicated query log page with filtering, pagination, status counters, enable/disable, privacy/configuration and rotation-aware cursor.
- Preserve source URL query-token privacy by patching only modified fields. Server selection, session authentication and CSRF checks apply to all new operations.
- Add Go regression tests for API forwarding, secret handling, query-log escaping, confirmation and runtime policy actions.
- Requires EasyDNS server **0.1.9**; the panel does not modify DNS configuration directly.


## 0.1.4 — Audited data durability

- Keep all unsaved DNS record input, target record and stale ETag after HTTP 412; display a safe conflict message without silently discarding form values.
- Configuration hot reload explicitly displays server `zone_errors` for rejected primary files and `restart_required` for settings that remain inactive; show an unconditional success only when both lists are empty.
- Respect API HTTP 409 for file-owned ACL and view collisions, backed by EasyDNS 0.1.7; do not imply an overlay change supersedes a file-owned definition.
- Add Go regression tests for record conflicts, partial reloads and clean reloads; retain persistent binary chart/transfer/audit history and DNSSEC views from the previous release.
- **Upgrade requirement:** deploy EasyDNS 0.1.7 alongside Web 0.1.4 to obtain the server-side ETag race, DNSSEC signing, Secondary disk persistence and reload consistency fixes.

## 0.1.3-1 — API GAP closure

- Additional panel improvements within **the same 0.1.3-1 version**: durable append-only binary KV history for real metric samples, AXFR/IXFR transfers and administrative audit entries; 30-day configurable expiry and compacting; restore after restart; exclusive store lock, checksums and crash-tail recovery.
- Add 7-day/30-day charts using disk history, background event capture every two minutes, paginated transfer history and per-node/zone separation. Data unavailable in native bounded REST rings cannot be backfilled.
- Show structured DNSSEC signing keys, key lifecycle/timestamps, NSEC3 parameters and DS/pending DS values instead of raw JSON only; unify Primary and Secondary zone-create action sizes.
- Add regression tests for restart recovery, retention, checksum damage, namespace isolation, background event harvesting and DNSSEC HTML escaping; no changes to the Rust server.
- Fix **Replace zone contents** against updated EasyDNS 0.1.6: submit the complete edited zone text with its ETag, preserve unsaved edits after HTTP 412/422, report a true no-op separately from a saved change, and require a returned serial to confirm the write. Clearly explain SOA edits, unsigned DNSSEC source, manual serial rules and the 8 MiB limit. Add Go integration tests; deploy the accompanying Rust patch to persist SOA-only edits.

- Compatibility with EasyDNS Rust 0.1.6; native endpoint coverage for API-owned zones, upstreams, views, ACLs, rate-limit settings and block rules.
- Additional changes within this same 0.1.3-1 version: Secondary AXFR/IXFR preference, fallback, timeout, record limit and outgoing TSIG reference; Primary IXFR journal size and TSIG-gated RFC 2136 update keys/source restrictions.
- Configuration page links to per-selected-server API contract diagnostics and read-only configuration preflight.
- Independent settings ETag/If-Match prevents stale zone settings overwrites (HTTP 412); clear retry guidance for operators.
- New Secondary zone creation, zone transfer/NOTIFY settings, zone-snapshot export and prefilling the complete-zone replacement editor.
- Add/edit/delete operations and clear file-owned read-only markers for native upstreams, ACLs, split-horizon views and block rules.
- New DNS rate-limit form with a full JSON editor and reset to file-defined settings.
- Add integration tests for new routes, private API credentials, CSRF, confirmation and API resource ownership, plus new regression tests for diagnostics, Secondary transfer settings, Primary authenticated DDNS and concurrent settings edits.
- Supersede the old list of API GAPS with a closure matrix and explicit infrastructure boundaries. No new cluster/election/secret-distribution claims.

## 0.1.2-1 — DNSSEC / server inventory patch

- Add an optional **Hide DNSSEC records** checkbox on Zone → Records. Hides RRSIG, DNSKEY, NSEC/NSEC3, NSEC3PARAM, DS, CDS and CDNSKEY before paginating the Go panel view; native EasyDNS data remains unchanged.
- Preserve name and record-type filters when paging the filtered list. Go uses native `GET /api/v1/zones/{zone}/records` with a raw-record cursor and does not require an API schema change.
- Fix server-inventory navigation: add `/servers#server-inventory` shortcut, links to individual inventory rows, and a Server status shortcut; explain how to enable multi-server when `/servers` is unavailable instead of returning 404.
- Add API-backed integration tests for signed zones containing over 1,000 DNSSEC records, next/previous navigation, type filters, and server anchors.

## 0.1.2

- Update EasyDNS **Web** Overview and Metrics pages to align with `design/reference` (OLED cards, tight metric grids, transparent context, improved line charts). No changes required to the Rust DNS service.
- Add global time range (15m, 1h, 6h, 12h, 24h) and downsampling controls (Auto, 15s, 30s, 1m, 5m, 15m, 1h); override both at each chart. Preserve selections locally per page/scope.
- Extend authenticated Go `/ui/telemetry` with `range` and `step`; aggregate genuine in-memory `/api/v1/stats` polls server-side, keeping missing/reset values missing. Retain up to 24 hours at 15-second polling.
- Add 15 Metrics visualizations, six Overview visualizations, sampled query sources, cache traffic/evictions, response error ratio, rate limiting and CSV export from displayed measured data.
- Preserve Single / Aggregate / Split per-node views, weighted fleet cache ratio and per-node latency percentiles. No Prometheus/Grafana, no fake metrics or browser-side DNS credentials.
- Update tests, release build version and operator documentation.

## 0.1.1

- Simplify the login screen and remove redundant credential and control-room copy.
- Keep only the EasyDNS footer caption, right aligned.
- Replace the negative Configuration sidebar with a reload-and-verification workflow.
- Hide the Multi-server preference when its enabled state is explicitly defined in TOML or the environment; those settings are now authoritative over saved UI preferences.
- Show LOCAL/REMOTE instead of ENV in the server inventory. Keep role editing only for panel-editable nodes; show config-owned role labels read-only with no configuration-source placeholder.

## 0.1.0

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
