# Durable chart and event history

EasyDNS Web writes the actual `/api/v1/stats` samples, AXFR/IXFR transfer events and EasyDNS administrative audit events to its **own embedded binary KV store**. The Rust DNS service is unchanged; this is not an authoritative DNS database, a query log or a replacement for the EasyDNS journal.

## Location and configuration

- Default storage path: `/var/lib/easydns-ui/history.edkv` (same directory as the existing panel registry). The separate `history.edkv.lock` prevents two panel processes sharing the same file.
- Default retention: **30 days** for metrics, zone transfers and the administrative audit log. Change it with `[panel] retention_days = 30` in `/etc/easydns-ui/config.toml` or the `EASYDNS_UI_RETENTION_DAYS=30` environment variable. Allowed range: 1–365 days.
- Metrics are sampled every 15 seconds while the panel and the selected server are running; the last 24 hours are cached in RAM. The **7-day and 30-day** chart ranges read the persisted measurements and downsample them for display.
- Transfer and audit events are captured at startup and every **2 minutes** from the native, bounded REST event lists; their history is retained separately for each DNS server, and transfer events are also separated by zone. The transfer view displays 50 entries per page.
- Docker Compose already uses the `panel-data` volume for `/var/lib/easydns-ui`, so data survives container recreation. Debian installs preserve `/var/lib/easydns-ui` on normal upgrades. Set an appropriate persistent directory when deploying the Go binary manually.

## Storage characteristics

This intentionally dependency-free store is a compact append-only **binary key/value log**, not SQLite or an SQL server. Each entry has a versioned file header, length, expiry time and CRC32C checksum. Writes are synchronized to disk; incomplete final writes are trimmed at startup, and checksums are verified on read. An exclusive file lock prevents concurrent panel writers. Periodic atomic compaction removes expired entries. The store is private to the panel process and has no HTTP access.

Since 0.4.0 a metric sample is stored as its raw counters and takes about 120 bytes in the file (before, about 800 with derived rates). Samples of older versions are read as they are and rewritten by the first compaction after the start. Version 0.3.0 and older cannot read the file after that, so copy it before upgrading if you may want to go back. Long chart ranges are read one day at a time.

**Backups:** Stop `easydns-ui` before copying `history.edkv`, then restart the panel. Keep the state directory and volume persistent; replacing or deleting the file starts a new empty history. Permissions should limit access to the panel's service account because audit records can contain operational metadata. The 15-second sampling cadence can create a sizeable database on busy multi-server installations; monitor available disk space.

**Important limits:** This is observed history, **not backfilled history**. Metrics are absent during outages. EasyDNS currently keeps transfer/audit events in bounded in-memory lists; if an event disappears from those lists before the next panel capture (for example during an extended panel outage or a burst of events), it cannot be recovered. The 30-day retention applies only to events actually captured by the panel. If the binary database becomes corrupt beyond a recoverable incomplete tail, startup fails instead of silently discarding data; restore a backup or explicitly move the damaged file aside.

### Resolver cache hit-ratio gaps (0.1.5)

The `cacheHitRate` chart is computed from counter *deltas* in the Rust
resolver cache (`cache.hits` and `cache.misses`). It **does not** count
encoded packet-cache hits or authoritative responses. Thus even a busy DNS
server can have a 15-second interval with no resolver cache lookup:
`delta_hits = delta_misses = 0`. Its ratio `0/0` is mathematically undefined,
so the telemetry sample is `null`, not 0% or 100%.

For the inherited Auto setting, the resolver-cache chart displays measured
1-minute buckets in short 15m/1h views, which suppresses spurious-looking
fragmentation when some 15-second intervals are empty. Explicit 15-second
selection remains available. A minute with no cache lookups still appears as a
gap; API outages, counter resets and restarts likewise remain gaps. No points
are interpolated or fabricated. The chart footer identifies undefined ratios.
