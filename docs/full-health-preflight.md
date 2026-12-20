# Full network check / 完整网络体检

The home card starts a manual, background diagnostic on the VPS after one
confirmation. Closing the page does not stop the job. A service restart marks
an unfinished job as interrupted, leaves saved evidence readable, and does not
automatically restart probes.

The three stages are local network information (including a 1,400-byte IPv4
probe when configured), 18 regional carrier groups with 20 TCP connects each,
and 24 TCP/UDP return-route probes. An unconfirmed endpoint is not an outage.
A missing packet response is not proof that the 1,400-byte packet arrived.
There are no bandwidth tests or station quotas.

## Local configuration

Use `-full-health-policy /absolute/path/to/policy.json` or a companion file named
`<main-config>.full-health.json`. The file must be readable by the service user,
regular, not a link, and not group/world writable. Keep it private. On Linux the
structure is:

- `RouteEngine`: `native` for the built-in diagnostic route engine.
- `Approval`: `Schema: 3`, `PriorityProvince` (a supported province code),
  `EgressInterface` (the real outbound interface), `NetworkApproved: true`,
  `EgressCounterVerified: true`, `Measurements`, and `PacketEcho`. Set the
  flags only after confirming endpoints and the interface. This is reusable
  operator configuration, not a one-time authorization or quota receipt.
- Each measurement has a unique `ID`, `Kind` (`latency` or `route`), `Province`,
  `Carrier` (`telecom`, `unicom`, `mobile`), public IPv4 `Address`, `Port`,
  `Protocols`, HTTPS `OperatorURL` and `PermissionURL`, and RFC3339
  `VerifiedOn`. Latency uses `tcp-connect`. Routes require both `tcp` and
  `udp`; set `UDPPort` if the approved UDP port differs.
- `PacketEcho` uses the same local target format with kind `udp-echo` or
  `udp-pmtu`, and protocol `udp-echo-1400` or `udp-pmtu-1400` respectively.
  Use only an authorized compatible endpoint. Do not copy a target into
  multiple geography slots.

Verify with `vpslens -validate-full-health -full-health-policy /absolute/path/to/policy.json`
without sending probes. No targets are provided by default. A missing or
unusable configuration leaves monitoring and saved reports accessible.
Approved endpoints see the VPS source address. A fixed interface guard limits
incidental traffic and stops if the accounting interface becomes unusable; the
counter includes concurrent traffic and is not an invoice.

Candidate schemas 1 and 2 are not runnable. Migrate the private target
configuration to schema 3; discard bandwidth endpoints, alternate speed ports,
quota/receipt fields and tool settings. Do not delete the SQLite history or
change its schema manually. Older reports keep their original run state and
non-throughput observations; original evidence stays on disk for rollback.

## 中文

首页需登录，点一次开始并确认即可；关闭页面不影响后台，刷新可继续查看，
停止会保留已记录的证据。服务重启标记中断，不自动补跑。
三步为基础信息及 1400 字节 IPv4 检测、六地三网各 20 次 TCP 建连、四地三网
共 24 条 TCP/UDP 回程。未确认终点不等于断网。
没有国内、国际或手机带宽测速；实时速率和套餐流量统计不是测速，仍保留。

按上文配置本机私有的 schema 3 目录，再用只读预检命令检查。目标和接口事先
核实，不填任何测速额度、测速站或一次性收据。旧数据库和备份不清空。
