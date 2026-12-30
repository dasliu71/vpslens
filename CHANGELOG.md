# Changelog

## 6.6.0 · Multi-node full checks and opt-in quality evidence / 多机完整体检与可选持续质量证据

- Add authenticated HTTPS remote full checks and node-specific history, bounded requests, timeouts and local approval policy.
- Generalize three-node layouts and plan metadata; no provider-specific quota override.
- Add optional independent network-quality collector, bounded redacted snapshot, domestic and international TCP/TLS, route/BGP/RPKI and limited risk evidence. No default external probes.
- Include portable configuration, methodology, test fixtures and standard-install upgrade helper.
- External coverage and unimplemented features are explicitly documented in docs/quality.md.

## 6.5.2 · Four-region latest report / 四地简版最新报告

- Present Beijing, Shanghai, Jiangxi and Guangdong latency and inferred routes in one mobile-friendly latest-report table. Keep the underlying probes, history and detailed evidence unchanged.
- 最新报告合并四地延迟与回程推断，实际统计 TCP／UDP 终点确认；不改探测、历史和详情。

## 6.5.1 · Mobile controls and report clarity / 手机操作与报告显示

- Show daily-style inferred route labels in new full-check reports, without mixing TCP and UDP or relabeling old reports. Group mobile check actions by state, confirm stop, and give the dashboard and report controls distinct touch targets.
- 新体检沿用日常回程的线路推断，TCP、UDP 独立显示，不反推旧报告；手机体检按状态区分主按钮，停止前确认，报告和历史使用整行触区。

## 6.5.0 · On-demand network diagnostics / 按需网络体检

- Add repeatable, confirmed background checks for network information, regional
  latency and TCP/UDP route evidence, with mobile progress, history and redacted exports.
- Remove domestic and international throughput tests and their admission gates.
  Keep live transfer rates, traffic accounting, and saved history.
- 手机一键体检保留基础信息、重点延迟和三网回程；取消国内及国际吞吐，
  保留实时速率、流量统计和历史记录。

## 6.4.1 · Adjacent transit hops / 连续近端跳点

Handle multiple adjacent, low-latency AS4134 hops before a sustained jump into CN2. Re-evaluate matching route history on read and keep the stored observations intact. Labels remain estimates.

修复连续低延迟 AS4134 跳点导致入口判定过早的问题。读取回程历史时按新规则复算，保留原观测。推断不代表商业等级认证。

## 6.4.0 · Network diagnostics / 网络诊断

- Remove browser speed testing. Keep old data for rollback. Compare visible route segments with separate estimates for TCP and UDP. Route labels describe observations and cannot verify a commercial service tier.
- Add opt-in directory checks, regional paths, public connectivity checks, bounded HTTPS transfers and export summaries. See [scope and privacy](docs/network-health.md).
- Refresh idle report history once per minute and on foreground return. Host metrics keep their five-second interval.

移除手机本地测速，保留旧数据。回程分段判读，TCP 和 UDP 独立显示。新增可选全国建连、四地回程、外部查询、限量传输及脱敏摘要。实际可测数量以现场结果为准。

## 6.3.0 · On-demand network health / 手动网络体检

- Manual VPS-origin health reports are separate from monitoring history. The nationwide matrix displays unavailable slots rather than assuming coverage.
- Optional operator-approved external adapters use fixed addresses, bounded transfer budgets and no default endpoints.
- Route evidence shows independent protocol attempts and does not assert a commercial route tier.

手动体检、全国目录、回程证据、可选外部服务及独立报告历史。未配置端点不发包，模拟演示不代表实测。

## 6.2.0 · On-demand return routes

- Run a baseline for newly configured targets on the hub, then check daily at 21:00 UTC+8. Start another check whenever idle. The minute probe schedule and five-second host updates are unchanged.
- Retry unconfirmed UDP routes with independent ICMP traces where Linux permits ping sockets. Keep protocols separate. Distinguish same-IP TCP service availability from route completion.
- Inspect daily route snapshots over 7 or 30 days. Use matching origin ASNs for additional backbone ranges. Compare consecutive results only within the same protocol.
- Upgrade the hub before agents. Keep the existing database, credentials and configuration. Back up the stopped service before upgrading.

首次配置本机回程目标自动首测，此后每天北京时间 21 点检测，空闲时可随时手动重测。新增 ICMP 补测、同一 IP 的 TCP 可达性提示和 7 天、30 天回程记录。实时刷新与分钟探测不变。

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
