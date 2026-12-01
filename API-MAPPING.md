# API mapping

The Go panel accesses a selected EasyDNS instance via REST v1 using server-side credentials. Browser requests use authenticated sessions and CSRF tokens, never EasyDNS bearer tokens. Routes starting with `/` in the tables below are **native Rust API paths** and are prefixed by `/api/v1`.

## Native operations exposed in the panel

| Panel workflow | EasyDNS REST v1 | Operation |
| --- | --- | --- |
| Overview / status | GET `/status`, `/stats`, `/health`, `/readyz` | Read current server state and counters |
| Zones list | GET `/zones?page=&per_page=&name=&kind=` | Filter and paginate primary/secondary zones |
| Primary zone create / import | POST `/zones` | Create from `ns[]` or from complete `zone_file` |
| Secondary zone create | POST `/zones` | `kind=secondary`, `primaries[]`, optional `allow_notify[]` and outgoing `transfer.tsig_key` |
| Zone status and ownership | GET `/zones/{zone}` | `api_managed` and effective config; record serial ETag in header, separate `settings_etag` for zone settings |
| Zone settings | PUT `/zones/{zone}/settings` | ACL, NOTIFY, primaries, views; Secondary transfer preference/fallback/timeout/limit/outgoing TSIG; Primary IXFR journal/inbound transfer TSIG/authenticated DDNS; optional `If-Match` settings ETag (412 on conflict). API-owned only |
| Export current loaded zone / prefill replacement | GET `/zones/{zone}/file` | Normalized editable source for Primaries; unsigned for DNSSEC-signed Primaries; serial ETag. Not original file. |
| Replace complete Primary zone | PUT `/zones/{zone}` | Save all edited records **and SOA** to disk, serial `If-Match` checked at commit, explicit `REPLACE` confirmation; unchanged response handled without a false success, 412/422 retain form edits. Requires the corrected Rust EasyDNS 0.1.7 build. |
| Delete API-created zone | DELETE `/zones/{zone}` | Only overlay-owned resource |
| Records list / add | GET/POST `/zones/{zone}/records` | Paginated records and Primary record create |
| Record by ID / edit / delete | GET/PUT/DELETE `/zones/{zone}/records/{id}` | Direct lookup, ETag-controlled mutation |
| Secondary sync / NOTIFY / transfer history | POST `/zones/{zone}/sync`, POST `/notify`, GET `/transfers` | Existing native DNS operations |
| Upstream list / create | GET/POST `/upstreams` | Effective pools and ownership; create API upstream |
| Upstream modify / delete | PUT/DELETE `/upstreams/{id}` | Opaque ID; API-owned only, including inactive entries |
| Policy summary / allowlist + block action | GET/PUT `/policies` | Effective config, ownership metadata, existing writable policy fields |
| Named ACL CRUD | PUT/DELETE `/policies/acls/{name}` | API-owned named ACLs only |
| Split-horizon view CRUD | PUT/DELETE `/policies/views/{name}` | API-owned views only, ordered after file-defined views |
| DNS rate limit | PUT/DELETE `/policies/rate-limit` | Complete override and reset to file-defined settings |
| Blocklists source status | GET `/blocklists` | Feed counts and download state (read-only feeds) |
| API block rules | GET `/blocklists/rules`, POST `/blocklists`, PUT/DELETE `/blocklists/rules/{id}` | List/create/edit/delete API-owned rules |
| Cache stats / flush | GET/DELETE `/cache` | Full flush or domain-specific |
| Query diagnostics | GET `/query?name=&type=` | One live test query, not historical query log |
| Audit | GET `/audit?n=` | Administrative operations only |
| Configuration hot reload | POST `/config/reload` | Validates and swaps live config; rejects invalid settings; renders `zone_errors` and `restart_required` warnings |
| API diagnostics and preflight | GET `/openapi.json`, GET `/config/check` | Read advertised route/method matrix and validate on-disk configuration without modifying runtime |

## Go-only workflows

`/servers`, `/servers/compare`, `/servers/{id}/role`, `/configuration/multi-server` and `/ui/telemetry` are panel-owned endpoints. They do not form a DNS cluster and do not automatically configure transfers, roles or remote credentials. The selected server context determines which EasyDNS API receives the action. Server labels and multi-server inventory belong to the panel, not the native Rust configuration.

## Operational contract

- API mutations require the native admin role; Go sessions additionally require valid CSRF, explicit confirmation for deletion and safe server selection.
- File-owned zone, ACL, view and upstream definitions cannot be overwritten by the overlay REST methods. Invalid configuration causes rollback of the API overlay on disk. Overlay read errors never silently reset it to empty.
- The zone settings form sends `If-Match: <settings_etag>` to detect concurrent changes; DNS record updates continue to use their separate SOA serial ETag.
- The compatibility matrix checks advertised OpenAPI methods (not successful invocation). The read-only config preflight does not replace runtime reload and live DNS tests.
- Secondary creation does not grant transfer permissions on the remote Primary. Configure that installation separately.
- TSIG key names can be referenced, but secret creation/rotation is intentionally external. DNSSEC key generation, OS process lifecycle, query-history collection, orchestration/cluster state and restart-required listener changes are not covered by this CRUD surface.
- `GET /zones/{zone}/file` returns an editable normalized snapshot, not original comments, include directives or raw filesystem data. DNSSEC-signed primaries export unsigned source (not published signatures). After editing, `PUT /zones/{zone}` persists SOA parameters and non-SOA records, automatically increments an unchanged serial or accepts an explicitly newer serial, then re-signs if applicable.

The superseded negative endpoint list is replaced by [API-GAPS.md](API-GAPS.md), and native endpoint semantics are documented in the Rust repository under `docs/api.md`.

## Audited status handling (0.1.4 / 0.1.7)

- `POST /config/reload` returns `zone_errors` for rejected primary file changes and `restart_required` for settings needing a restart. The panel renders both as warnings.
- `POST/PUT/DELETE /zones/{zone}/records` guards concurrent edits at the final write commit; panel retains unsaved form input on HTTP 412.
- `PUT/DELETE /policies/acls/{name}` and `/policies/views/{name}` return HTTP 409 when a file-owned object shadows the API overlay. `GET /policies` exposes `shadowed_api_acls` and `shadowed_api_views`.
- DNSSEC primary saves and Secondary AXFR/IXFR operations return errors if signed-cache or transfer snapshot persistence fails.
