# Changelog

## 0.1.0

- Independent Go 1.23 web administration panel; OLED UI inspired by RustProxy control-room visual language.
- Complete read-only and writable screens mapped to EasyDNS Rust REST API v0.1.4; no backend endpoint inventions.
- Generated EasyDNS control token read server-side with Unix-socket fallback, CSRF-protected admin sessions.
- Zone/record operations with ETag conflict protection; DNS diagnostics, upstreams, policies, blocklist additions, cache operations and audit.
- Live 15-second sampling of authentic counters without synthetic historical data.
- Self-contained `go:embed` binary and independent Debian systemd packages for amd64/arm64.
- Visual reference PNG and 28 independently rendered DEMO UI screenshots (1920×1080).
