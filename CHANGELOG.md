# Changelog

## 1.0.0-rc.1 · First public release candidate

- One binary serving a bilingual, mobile-first Vue dashboard with SQLite history and optional agent reports.
- Host metrics, billing periods, traffic forecasts, opt-in TCP and ICMP checks, masked IPv4/IPv6 route diagnostics and raw-sample P95.
- Browser speed tests with transfer budgets and multi-node comparisons.
- Loopback-only defaults, generated access key, no bundled targets or vendor credentials.
- Standalone simulated demo and a tagged release workflow for Linux amd64 and arm64.

**Validation scope** · Local amd64, Chromium emulation, synthetic history and loopback routes. Native ARM64, production systemd installation, mobile Safari and real network paths require field testing. A missing ping socket is reported separately from packet loss.
