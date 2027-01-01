# API mapping

The Go panel accesses a selected EasyDNS instance via REST v1 using server-side credentials. Browser requests use authenticated sessions and CSRF tokens, never EasyDNS bearer tokens. Routes starting with `/` in the tables below are **native Rust API paths** and are prefixed by `/api/v1`.

## Native operations exposed in the panel

| Panel workflow | EasyDNS REST v1 | Operation |
| --- | --- | --- |
| Overview / status | GET `/status`, `/stats`, `/health`, `/readyz` | Read current server state and counters |
| Zones list | GET `/zones?page=&per_page=&name=&kind=` | Filter and paginate primary/secondary zones |
| Primary zone create / import | POST `/zones` | Create from `ns[]` or from complete `zone_file` |
| Secondary zone create | POST `/zones` | `kind=secondary`, `primaries[]`, optional `allow_notify[]` and outgoing `transfer.tsig_key` |
| Zone status and ownership | GET `/zones/{zone}` | `api_managed` and effective config; record serial ETag in header, separate `settings_etag` for zone settings; `aliases` (EasyDNS 0.1.14) for the state of ANAME records and to tell whether the server knows them |
| Zone settings | PUT `/zones/{zone}/settings` | ACL, NOTIFY, primaries, views; Secondary transfer preference/fallback/timeout/limit/outgoing TSIG; Primary IXFR journal/inbound transfer TSIG/authenticated DDNS; `transfer.tls` and `transfer_require_tls` from EasyDNS 0.1.14; optional `If-Match` settings ETag (412 on conflict). API-owned only |
| DNSSEC of a zone | GET/PUT/DELETE `/zones/{zone}/dnssec`, POST `…/dnssec/ds-seen` | `algorithm`, `denial`, `split_keys` (only when signing starts), `zsk_lifetime_days`, `ksk_lifetime_days`, `parental_agents`; `?ds_removed=true` after an explicit tick; 0.1.15 |
| Update rules of a zone | GET/PUT `/zones/{zone}/update-rules` | `rules[]` in BIND `update-policy` syntax; the panel sends back only rules with `source: api`; 0.1.15 |
| TSIG keys | GET/POST `/keys`, POST `/keys/{name}/rotate`, DELETE `/keys/{name}` | `secret` only in the answer of POST, rendered once with `Cache-Control: no-store`; 0.1.15 |
| DNSSEC exceptions | GET `/dnssec/negative-trust-anchors`, PUT/DELETE `…/{domain}` | `minutes` (0 = no end), `reason`; 0.1.15 |
| Export current loaded zone / prefill replacement | GET `/zones/{zone}/file` | Normalized editable source for Primaries; unsigned for DNSSEC-signed Primaries; serial ETag. Not original file. |
| Replace complete Primary zone | PUT `/zones/{zone}` | Save all edited records **and SOA** to disk, serial `If-Match` checked at commit, explicit `REPLACE` confirmation; unchanged response handled without a false success, 412/422 retain form edits. Requires the corrected Rust EasyDNS 0.1.7 build. |
| Delete API-created zone | DELETE `/zones/{zone}` | Only overlay-owned resource |
| Records list / add | GET/POST `/zones/{zone}/records` | Paginated records and Primary record create |
| Save several changes | POST `/zones/{zone}/records/batch` | EasyDNS 0.1.11; all or nothing, one new serial; older servers answer 405 and get the changes one by one |
| Check a zone | GET `/zones/{zone}/check` | EasyDNS 0.1.12; the panel turns each finding code into a sentence and shows unknown codes as they are |
| Find records | GET `/records/search` | EasyDNS 0.1.12 |
| Replace an address | POST `/records/replace` | EasyDNS 0.1.12; `dry_run` for the preview, then only the ticked zones with their serials |
| Right now | GET `/stats/top`, POST `/policies/allowlist` | EasyDNS 0.1.12; admin token |
| Pause blocking | POST / DELETE `/policies/pause` | EasyDNS 0.1.12; state from `blocking` in `/status` and `/policies` |
| Zone history / restore | GET `/zones/{zone}/history`, POST `/zones/{zone}/restore` | EasyDNS 0.1.11; versions kept by the zone journal, restore publishes a new serial |
| Record by ID / edit / delete | GET/PUT/DELETE `/zones/{zone}/records/{id}` | Direct lookup, ETag-controlled mutation |
| Secondary sync / NOTIFY / transfer history | POST `/zones/{zone}/sync`, POST `/notify`, GET `/transfers` | Existing native DNS operations |
| Upstream list / create | GET/POST `/upstreams` | Effective pools and ownership; create API upstream |
| Upstream modify / delete | PUT/DELETE `/upstreams/{id}` | Opaque ID; API-owned only, including inactive entries |
| Policy summary / allowlist + block action | GET/PUT `/policies` | Effective config, ownership metadata, existing writable policy fields |
| Named ACL CRUD | PUT/DELETE `/policies/acls/{name}` | API-owned named ACLs only |
| Split-horizon view CRUD | PUT/DELETE `/policies/views/{name}` | API-owned views only, ordered after file-defined views |
| DNS rate limit | PUT/DELETE `/policies/rate-limit` | Complete override and reset to file-defined settings |
| Blocklists source status | GET `/blocklists` | Feed counts and download state (read-only feeds) |
| Is it blocked? | GET `/policies/effective?name=&type=&client=` | `match` is missing when nothing blocks the name; the server ignores a pause here, so the panel reads `paused_until` |
| Check a list | GET `/blocklists/{id}`, POST `/blocklists/{id}/validate` | The answer holds every name of the list; the panel only counts them while reading. 409: not downloaded, 422: not usable |
| Download lists | POST `/blocklists/refresh`, POST `/blocklists/{id}/refresh`, GET `/blocklists/jobs/{id}` | `force: true` ignores ETag and Last-Modified |
| Interval of all lists | PUT `/policies` with `update_interval` only | Other policy fields stay as they are |
| Record types of a list | POST `/blocklists`, PATCH `/blocklists/{id}` with `types` | Empty list: all types |
| API block rules | GET `/blocklists/rules`, POST `/blocklists`, PUT/DELETE `/blocklists/rules/{id}` | List/create/edit/delete API-owned rules |
| Cache stats / flush | GET/DELETE `/cache` | Full flush or domain-specific |
| Query diagnostics | GET `/query?name=&type=` | One live test query, not historical query log |
| DNS logging overview | GET `/logging` | Separate `resolver_query`, `resolver_status`, `zone_query`, `zone_status`; independent application-logging summary |
| Resolver query logs | GET `/logging/resolver-query?limit=&cursor=&qname=&qtype=&client=&rcode=&decision=&source=`, PUT `/logging/resolver-query` | Bounded tail (admin only), full stream-specific `QueryLoggingConfig` update |
| Authoritative-zone query logs | GET `/logging/zone-query?limit=&cursor=&qname=&qtype=&client=&rcode=&decision=&source=`, PUT `/logging/zone-query` | Independent authoritative stream, including fast-path/packet-cache hits; bounded tail (admin only) |
| Query log controls | POST `/logging/{resolver-query|zone-query}/enable`, `/disable`, `/reopen` | Stream-specific runtime controls, no DNS listener restart |
| Query log status | GET `/logging/{resolver-query|zone-query}/status` | Native per-stream `enabled` versus `active`, worker, queue and file counters (also returned by `/logging`) |
| Audit | GET `/audit?n=` | Administrative operations only |
| Configuration hot reload | POST `/config/reload` | Validates and swaps live config; rejects invalid settings; renders `zone_errors` and `restart_required` warnings |
| API diagnostics and preflight | GET `/openapi.json`, GET `/config/check` | Read advertised route/method matrix and validate on-disk configuration without modifying runtime |

## Go-only workflows

`/servers`, `/servers/compare`, `/servers/{id}/role`, `/configuration/multi-server` and `/ui/telemetry` are panel-owned endpoints. They do not form a DNS cluster and do not automatically configure transfers, roles or remote credentials. The selected server context determines which EasyDNS API receives the action. Server labels and multi-server inventory belong to the panel, not the native Rust configuration.

## Operational contract

- API mutations require the native admin role; Go sessions additionally require valid CSRF, explicit confirmation for deletion and safe server selection.
- File-owned zone, ACL, view and upstream definitions cannot be overwritten by the overlay REST methods. Invalid configuration causes rollback of the API overlay on disk. Overlay read errors never silently reset it to empty.
- The zone settings form sends `If-Match: <settings_etag>` to detect concurrent changes; DNS record updates continue to use their separate SOA serial ETag.
- The OpenAPI compatibility matrix checks advertised methods; EasyDNS 0.1.9 currently omits logging routes from its OpenAPI inventory, so the panel performs a separate read-only `GET /logging` runtime probe for both streams. This does not verify mutation privileges or admin-only tail access. Configuration preflight does not replace runtime reload and live DNS tests.
- Secondary creation does not grant transfer permissions on the remote Primary. Configure that installation separately.
- Files with private DNSSEC keys, OS process lifecycle, long-term query-history database/search, orchestration/cluster state and restart-required listener changes are not covered by this CRUD surface.
- `GET /zones/{zone}/file` returns an editable normalized snapshot, not original comments, include directives or raw filesystem data. DNSSEC-signed primaries export unsigned source (not published signatures). After editing, `PUT /zones/{zone}` persists SOA parameters and non-SOA records, automatically increments an unchanged serial or accepts an explicitly newer serial, then re-signs if applicable.

The superseded negative endpoint list is replaced by [API-GAPS.md](API-GAPS.md), and native endpoint semantics are documented in the Rust repository under `docs/api.md`.

## Audited status handling (0.1.4 / 0.1.7)

- `POST /config/reload` returns `zone_errors` for rejected primary file changes and `restart_required` for settings needing a restart. The panel renders both as warnings.
- `POST/PUT/DELETE /zones/{zone}/records` guards concurrent edits at the final write commit; panel retains unsaved form input on HTTP 412.
- `PUT/DELETE /policies/acls/{name}` and `/policies/views/{name}` return HTTP 409 when a file-owned object shadows the API overlay. `GET /policies` exposes `shadowed_api_acls` and `shadowed_api_views`.
- DNSSEC primary saves and Secondary AXFR/IXFR operations return errors if signed-cache or transfer snapshot persistence fails.

## DNS query-log contract (EasyDNS 0.1.9 / Web 0.1.6)

- The UI stream selector maps strictly to `/api/v1/logging/resolver-query` and `/api/v1/logging/zone-query`. The obsolete `/api/v1/logging/query`, `/api/v1/logging/zones` and `PUT /api/v1/logging` routes are **not** used.
- Each config form loads the matching object from `GET /logging`, keeps the unedited queue, batch, flush, and enabled settings, and sends that complete object to the matching stream-specific `PUT` route. The control buttons use the same stream's `POST /enable`, `/disable` and `/reopen`.
- Tail requests are server-side, admin-only, maximum 50 records per panel page (native maximum 200), and retain stream and filter parameters in opaque `next_cursor` pagination. `rotated` is shown to the operator. Text and JSONL rows are HTML-escaped.
- A stream may report `enabled: true` but `active: false` when none of its event categories are selected; this is intentional idle mode. The authoritative stream has separate default categories and never falls back to the resolver logger.
- The panel does not store or index DNS query logs. OS-level rotation and access permissions remain the DNS server administrator's responsibility; application diagnostics and `/audit` are not DNS query logs.
