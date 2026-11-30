# EasyDNS API limitations and non-features

This list is based on the supplied EasyDNS Rust **0.1.4** implementation, not a roadmap. The Go UI does not treat a visual concept as evidence of a server API. The optional multi-server management available as an optional panel feature is strictly a **panel-owned aggregation and context-switching feature**.

| Requested or conceivable feature | Actual support and UI behavior |
|---|---|
| Native cluster membership / leader election / 3-of-3 quorum | Not provided. `GET /status` reports a **single installation**. The optional Servers page probes multiple independent APIs but does not create a DNS cluster. |
| Automatic Primary/Secondary provisioning | Not provided. `POST /zones` creates only Primary zones. Secondary zones are configured on each EasyDNS instance outside REST. Panel role labels do not convert DNS roles. |
| Automatic AXFR/IXFR orchestration and failover | Not provided. Server topology lines represent **operator intent**, not measured transfer links. The panel does not schedule transfers or manage failover. |
| Cross-server serial tracking as a persistent sync monitor | Not provided. `GET /zones/{zone}` supports an **on-demand** serial comparison; no cross-server replication guarantees or history are inferred. |
| Editing transfer ACLs, upstream primaries, notify targets or TSIG of an existing zone | Not provided. Zone configuration is visible with GET; no general REST setter for these fields. |
| Automatic remote token discovery/rotation | Not provided. Each remote EasyDNS auto-generates its own token. An administrator must supply that token securely to the Go panel, or use a local tunnel. |
| Query log | No REST endpoint for historical DNS client queries. `GET /query` is only an immediate diagnostic lookup. |
| Native 24-hour historical graphs | `/stats` returns counters and a snapshot. The Go service samples at 15-second intervals, up to six hours in memory per enabled node. No fabricated 24-hour history. |
| Per-zone query rate | No per-zone QPS. The Zone Details screen does not display an invented rate chart. |
| Transfer queue position / ETA / percentage progress | `/zones/{zone}/transfers` provides history, not live queue/progress. |
| Generic ZoneConfig editor | No arbitrary REST configuration mutation. Create primary, replace complete zone text, delete API-created overlays, but do not edit config-only fields. |
| Read original zone text | No `GET zone_file` endpoint. Replace requires the whole replacement text supplied by the operator. |
| GET an individual record by ID | No `GET /zones/{zone}/records/{id}`. The panel searches the paginated record list before editing. |
| Regular record CRUD on SOA | SOA mutation is rejected by the record API; use full zone replacement where supported. |
| Full Views CRUD | Views appear in `GET /policies`, but cannot be written with the available REST API. Read-only screen. |
| Full ACL CRUD | Named ACLs and client ACLs are available to read, not update. Read-only screen. |
| Rate-limiter configuration updates | Effective values and rate-limited counter are readable. No REST update method. |
| Full policy editing | Only `allowlist` and `block_action` are writable through `PUT /policies`. |
| DNSSEC signing and key lifecycle | Limited status is exposed by zone detail GET; no REST API for generating/rotating/signing keys. |
| Browse/edit/delete individual blocklist rules | `GET /blocklists` returns sources and aggregate counts; POST can append one rule, but there is no per-rule CRUD. |
| Edit/delete upstream | `GET /upstreams` and `POST /upstreams` are supported, not update/delete. |
| Browse cache keys / delete one key | `/cache` supports counters and invalidation of all entries or a domain, not a key browser. |
| Server restart/stop, port editing, raw `config.yaml` editing | Hot reload exists, not process control or a general configuration editor. |
| Query audit used as query history | `GET /audit` is administrative audit, not full DNS query logging. |
| Browser access to bearer tokens | Forbidden by design. Tokens are read or stored server-side by the Go service. |

All additional routes introduced by the Go panel, including `/servers`, `/servers/compare`, `/configuration/multi-server` and `/ui/telemetry`, are **UI-backend routes**, not newly implemented EasyDNS REST routes. The default single-server experience remains available even when this feature exists in the codebase.
