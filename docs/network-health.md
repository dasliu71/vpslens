# Network health / 网络体检

The VPS runs these checks on demand and stores reports separately from monitoring history. The report records TCP connection times or ICMP echo separately. At most five measurements per destination, no zero substituted for a timeout. A median requires three successful observations. Comparisons require five completed attempts on both sides. Reusing a trace preserves the original observation time and only counts as a pass if the destination replied.

体检是 VPS 主动发起的专项测试，不是浏览器到面板的测速，也不写入长期采样。每个目标最多五次，TCP 建连及 ICMP 分开显示；失败不填零，至少三次成功才计算中位数。对比双方都要完成五次尝试。引用历史路径时保留原观测时间，只有终点已回复才算通过。

## Local, operator-owned catalog / 本机配置的目标目录

Copy the `HealthCatalog` object from [config.example.json](../config.example.json) into a private configuration. Add a new version whenever addresses, protocol, ports, region, operator, or data source change. Entries require `ID, Alias, Address, Province, Carrier, Protocol, Family, Port, Source, VerifiedAt`. Provincial codes come from the 31-region UI; carriers are `telecom`, `unicom`, `mobile`. Outside the China matrix, leave both Province and Carrier empty. Target addresses must be approved public literals; no automatic DNS, scraping, or default national hosts. Keep the file private and validate with `vpslens -validate -config /path/to/private-config.json` before updating the running service. An address passing validation is not proof of permission or an operating endpoint.

从配置样例复制 `HealthCatalog` 到私有配置。地址、协议、端口、地区、运营商或来源变化时提升版本。全国按 31 × 3 展示，每个地址族和协议下每格最多一个目标，未配置不发包；国际目标两项地区字段留空。只填有权探测的公网字面地址。配置校验不代表端点已核验可用，也不代替授权。默认目录为空，不提供“全国覆盖”的承诺。

## Route evidence / 线路证据

`EntranceRecords` is an optional operator-supplied collection of network handoffs. Provide `Prefix, Network, Location, Source, Revision` only for verified handoff evidence; an address's registration geography is not a network handoff. The default catalog has no entrance data. A probable tier requires three direct, consistent observations of the same pinned target, family, and method in one batch. A missing entry or an unresolved conflict must not be used as proof of GIA or GT. History can be referenced only when the target, route revision, family, and method match within 15 minutes. UDP and ICMP attempts are not spliced.

`EntranceRecords` 可录入经过验证的网络转接证据，不要用 IP 注册地冒充转接位置。缺少证据时只展示线路特征。疑似等级不等于商业等级。UDP 和 ICMP 分别展示；引用历史不算新测量。

## External options / 外部服务

No external lookup or bandwidth transfer starts automatically. A configured provider can see the VPS source address. An HTTPS provider is pinned to an operator-approved public address and the original TLS host; no redirects or proxies. Egress endpoint returns plain IP text; the optional BGP endpoint uses RIPEstat network-info response format and receives the egress address. STUN reports only that an observed mapping was returned, not a proven NAT type. Bandwidth endpoints must return 4 MiB of data and acknowledge the 1 MiB upload with a plain decimal byte receipt. At most three, with an explicit per-run checkbox. App bytes are charged to the same hourly budget as the existing speed test; packet overhead is accounted for at the interface.

选填 `HealthServices`，默认不查询，不测速。HTTPS 端点固定公网地址并正常校验服务器证书；STUN 单次结果不能判定 NAT 类型。带宽应用层预算最多 15 MiB，额外响应校验与协议开销另计。没有合格并获准的端点时不启用。

## Data, privacy and migration / 数据、隐私与迁移

Health tables are additive and separate from monitoring history. No saved credentials are included in reports. The JSON export removes IDs, node names, individual addresses and route hops; check the exported report before sharing. If a health run is interrupted by restart it is not replayed. A failure or unconfirmed endpoint is not proof of a line outage.

体检表为 SQLite 新增表，旧采样不改写，服务重启不续跑中断的任务。导出不含目标 ID、节点名、完整地址和跳点。停止空闲任务不会回写旧历史。升级及回退必须先使用隔离副本预演，不能以本说明代替实际验证。

## Agents / 多机

Set `EnableHealthAgent: true` only on nodes that should accept health jobs, and use the same approved catalog on hub and agent. The agent checks the target set locally before measuring. It polls the existing HTTPS hub, with no inbound port or remote command. Older agents continue monitoring and are shown as unavailable for health runs. Agent jobs support national/custom latency; optional egress, routes and bandwidth are hub-only in this candidate.

只有需要参加体检的 Agent 才设置 `EnableHealthAgent: true`，并与面板配置相同的获准目标目录。Agent 从现有 HTTPS 面板主动领取，核对本机目录，不新增监听端口。旧 Agent 的日常监控不变。当前待审分支的 Agent 支持全国和自定义延迟，回程及外部适配器仅面板本机启用。

The [empty catalog template](health-catalog.example.json) starts with all 93
slots unconfigured. Add only targets you have permission to measure.

[空目录模板](health-catalog.example.json) 默认 93 格均未配置。只加入获准测量的目标。
