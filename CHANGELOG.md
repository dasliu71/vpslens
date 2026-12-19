# Changelog

## 6.1.0 · Mobile dashboard, traffic calibration and network diagnostics

The public version now follows the original project's 6.x numbering after 1.0.0-rc.1. Back up the complete state directory, key, config and unit before upgrading. Preserve the node name, database path and port. Upgrade agents alongside the hub for upload acknowledgements.

- Combined plan, usage, live rates and CPU, memory and disk on one card. The 24-hour view includes per-target failure rates and separates TCP service status.
- Calibrate the hub against a provider reading. SQLite keeps the reading and local counters together. Estimates include pending bytes without adding them twice at minute boundaries. No provider login or scraping.
- Re-evaluate masked routes, ignore the destination as transit evidence, expose conflicting prefix and ASN evidence, and compare consecutive completed traces.
- A 5 MiB test now starts from the dashboard. The hub supports a second measurement path and bounded chunked uploads. HTTP diagnostics and partial results survive refresh. Retry only the upload with 512 KiB.
- Validation includes Linux loopback, synthetic route cases, SQLite rollover, responsive Chromium and simulated proxy failures. Carrier routing, external proxy configuration and physical iPhones still need on-site verification.

**中文**　公开版沿用原项目 6.x 编号。首页增加实时上下行、套餐校准、24 小时失败率和一键测速。回程分开展示可见线路段、目标和未应答跳点。保留原节点名、端口、数据库及配套密钥，先备份再按[升级说明](docs/guide.zh-CN.md)切换。跨机测速请同步升级 Agent。

## 1.0.0-rc.1 · First public release candidate

- One binary serving a bilingual, mobile-first Vue dashboard with SQLite history and optional agent reports.
- Host metrics, billing periods, traffic forecasts, opt-in TCP and ICMP checks, masked IPv4/IPv6 route diagnostics and raw-sample P95.
- Browser speed tests with transfer budgets and multi-node comparisons.
- Loopback-only defaults, generated access key, no bundled targets or vendor credentials.
- Standalone simulated demo and a tagged release workflow for Linux amd64 and arm64.

**Validation scope** · Local amd64, Chromium emulation, synthetic history and loopback routes. Native ARM64, production systemd installation, mobile Safari and real network paths require field testing. A missing ping socket is reported separately from packet loss.
