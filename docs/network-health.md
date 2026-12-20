# Network health / 网络体检

## 6.4.1

Device testing and its HTTP routes have been retired. Existing local speed records stay in the database for rollback. The server keeps up to 100 reports per node for 90 days. Manual UDP observations for configured return targets enter the normal trace history, even when their report is deleted. History reuse requires a matching target fingerprint, address family, method and observation within 15 minutes. No match is unmeasured. An unconfirmed endpoint is counted separately.

手机测速入口和接口已移除。旧数据保留供回滚。常用目标的手动回程也写入日常历史，删除报告不会删除日常观测。15 分钟内未匹配到有效路径按未检测展示，终点未确认单独计数。每台机器最多保留 100 份、90 天的报告。
A contiguous run of near-source AS4134 hops at 5 ms or less each followed by two consecutive CN2 hops each at least 60 ms slower shifts the estimated entry to the first CN2 hop. This heuristic cannot verify a service tier.

若近端连续一个或多个 AS4134 跳点的延迟均不超过 5 毫秒，紧邻两跳均为 CN2 且各自延迟增幅至少 60 毫秒，估计入口后移到首个 CN2 跳点。该规则不能证明商业线路等级。


### Consent and traffic / 外部查询和流量

- With no populated local catalog, choose National, TCP and opt in to the [Zstatic directory](https://www.zstaticcdn.com/) for personal connectivity checks. The server resolves 93 region/carrier labels, filters nonpublic addresses and incompatible country or carrier data, then drops duplicates. Regional labels are approximate. Each admitted endpoint gets ten TCP connection attempts, not a 1400-byte payload test. A median requires a majority of successes. The local configured catalog and agents continue using five attempts.
- Four-region mode checks TCP port 80 and UDP independently for eligible targets in Beijing, Shanghai, Guangdong and a fourth region. Missing replies stay missing. TCP TTL error visibility depends on kernel support. No raw socket privileges are required. UDP uses the existing diagnostic port. Each run is limited to 14 minutes. The schedule for ordinary routes stays unchanged.
- No configured HealthServices means optional public lookups via ipify, RIPEstat and Google STUN. RIPE neighbours are observed adjacency, not confirmed paid upstreams. STUN compares mapped addresses and does not classify NAT type. Public HTTPS transfer candidates follow [LibreSpeed](https://github.com/librespeed/speedtest/blob/master/server-list.json) or the NJU station manifest. They can be unavailable. Choose only endpoints you are allowed to use. Three sites maximum, 4 MiB inbound plus 1 MiB outbound per site excluding overhead. A successful public upload checks HTTP status and body consumption, not a byte receipt. No telemetry submission. Requests reveal the VPS source IP to the respective service.
- Reports can be exported from the redaction preview. HTML, TXT and PNG contain summaries. JSON has sample data. Review before sharing.

空目录时可在全国模式勾选公开目标。目录标注地区，实际覆盖以通过 DNS、地址、运营商及去重检查的数量为准。公开目录每格十次 TCP 建连，不代表大包测试。四地模式的 TCP 和 UDP 分别探测，部分内核可能不返回 TCP 中间跳信息。公网查询会向服务方暴露 VPS 出口地址。公开测速最多三站，每站双向合计 5 MiB，另计协议开销。只使用获准站点。测速结果仅代表短时 HTTPS 吞吐，无法确认专线、商业等级或端口峰值。

### Route labels / 线路标签

Independent heuristics inspired by [NetQuality](https://github.com/xykt/NetQuality). The first estimated mainland hop, ASN and prefix evidence produce an inferred label. The four-region and manual batches retain the original label when a GIA observation changes a GT display label. No history from another batch participates. DB-IP geography can be inaccurate, especially for overseas router interfaces. A label does not prove a commercial tier. [IP Geolocation by DB-IP](https://db-ip.com), CC BY 4.0, filtered CN ranges, December 2026.

## Local, operator-owned catalog / 本机配置的目标目录

Copy the `HealthCatalog` object from [config.example.json](../config.example.json) into a private configuration. Add a new version whenever addresses, protocol, ports, region, operator, or data source change. Entries require `ID, Alias, Address, Province, Carrier, Protocol, Family, Port, Source, VerifiedAt`. Provincial codes come from the 31-region UI; carriers are `telecom`, `unicom`, `mobile`. Outside the China matrix, leave both Province and Carrier empty. Target addresses must be approved public literals; no automatic DNS, scraping, or default national hosts. Keep the file private and validate with `vpslens -validate -config /path/to/private-config.json` before updating the running service. An address passing validation is not proof of permission or an operating endpoint.

从配置样例复制 `HealthCatalog` 到私有配置。地址、协议、端口、地区、运营商或来源变化时提升版本。全国按 31 × 3 展示，每个地址族和协议下每格最多一个目标，未配置不发包；国际目标两项地区字段留空。只填有权探测的公网字面地址。配置校验不代表端点已核验可用，也不代替授权。默认目录为空，不提供“全国覆盖”的承诺。

## Route evidence / 线路证据

`EntranceRecords` is an optional operator-supplied collection of network handoffs. Provide `Prefix, Network, Location, Source, Revision` only for verified handoff evidence; an address's registration geography is not a network handoff. The default catalog has no entrance data. The independent legacy evidence check requires three direct, consistent observations of the same pinned target, family, and method in one batch. A missing entry or an unresolved conflict must not be used as proof of GIA or GT. History can be referenced only when the target, route revision, family, and method match within 15 minutes. UDP and ICMP attempts are not spliced.

`EntranceRecords` 可录入经过验证的网络转接证据，不要用 IP 注册地冒充转接位置。缺少证据时只展示线路特征。疑似等级不等于商业等级。UDP 和 ICMP 分别展示；引用历史不算新测量。

## External options / 外部服务

No external lookup or bandwidth transfer starts automatically. A configured provider can see the VPS source address. An HTTPS provider is pinned to an operator-approved public address and the original TLS host; no redirects or proxies. Egress endpoint returns plain IP text; the optional BGP endpoint uses RIPEstat network-info response format and receives the egress address. STUN reports only that an observed mapping was returned, not a proven NAT type. Bandwidth endpoints must return 4 MiB of data and acknowledge the 1 MiB upload with a plain decimal byte receipt. At most three, with an explicit per-run checkbox. App bytes are charged to the same hourly budget as the existing speed test; packet overhead is accounted for at the interface.

选填 `HealthServices`，默认不查询，不测速。HTTPS 端点固定公网地址并正常校验服务器证书；STUN 单次结果不能判定 NAT 类型。带宽应用层预算最多 15 MiB，额外响应校验与协议开销另计。没有合格并获准的端点时不启用。

## Data, privacy and migration / 数据、隐私与迁移

Health tables are additive and separate from monitoring history. No saved credentials are included in reports. The JSON export removes IDs, node names, individual addresses and route hops; check the exported report before sharing. If a health run is interrupted by restart it is not replayed. A failure or unconfirmed endpoint is not proof of a line outage.

体检表为 SQLite 新增表，旧采样不改写，服务重启不续跑中断的任务。导出不含目标 ID、节点名、完整地址和跳点。停止空闲任务不会回写旧历史。升级及回退必须先使用隔离副本预演，不能以本说明代替实际验证。

## Agents / 多机

Set `EnableHealthAgent: true` only on nodes that should accept health jobs, and use the same approved catalog on hub and agent. The agent checks the target set locally before measuring. It polls the existing HTTPS hub, with no inbound port or remote command. Older agents continue monitoring and are shown as unavailable for health runs. Agent jobs support national/custom latency; optional egress, routes and bandwidth are hub-only in this version.

只有需要参加体检的 Agent 才设置 `EnableHealthAgent: true`，并与面板配置相同的获准目标目录。Agent 从现有 HTTPS 面板主动领取，核对本机目录，不新增监听端口。旧 Agent 的日常监控不变。当前候选分支的 Agent 支持全国和自定义延迟，回程及外部适配器仅面板本机启用。

The [empty catalog template](health-catalog.example.json) starts with all 93
slots unconfigured. Add only targets you have permission to measure.

[空目录模板](health-catalog.example.json) 默认 93 格均未配置。只加入获准测量的目标。
