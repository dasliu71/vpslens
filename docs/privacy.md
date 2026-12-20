# Privacy and data flow · 隐私与数据流

The distribution has no analytics client, registration service, automatic update check, remote shell or default probe list. The default process reads the Linux host and writes local SQLite state. Running the process alone does not schedule requests to an external service.

| Feature | What leaves the machine | When |
| --- | --- | --- |
| Local dashboard | Selected metrics, charts, labels, machine details and plan information go to authenticated browsers | When open |
| TCP and ICMP | The configured endpoint sees a connection or echo request and the source address. Hostnames may cause DNS queries | Only after configuration |
| Route diagnostics | UDP probes and, if needed, ICMP echoes go to configured addresses. The embedded ASN lookup has no API call | First check, daily at 21:00 UTC+8 and on demand when configured |
| Agent | The configured hub receives host details, metrics, labels, endpoint digests and masked route information over HTTPS | When enrolled |
| Calibration | One provider reading and local baseline per hub node stay in SQLite and are visible to authenticated users until replaced or removed. Only matching billing periods and directions use them | Manual entry |
| Network health | Selected providers see the VPS source address. Reports stay on the hub. See [details](network-health.md). | On request |
| Offline demo | No backend. Browser preferences may be saved locally | When opened |

IP masking reduces exposure but cannot anonymize a user. The hub sees an agent’s transport address. A proxy may retain addresses and URLs. Labels can reveal locations, and target digests can be guessed from a small set of inputs. Choose neutral names. Trust the administrator of the hub.

Minutes persist for 90 days, hours for two years and daily aggregates indefinitely. Route snapshots, health reports (up to 100 per node) and closed events persist for 90 days. Sessions expire or are revoked on logout. State is not encrypted by the application. Protect storage, logs and backups at the operating system level. To erase data, stop the service and remove only its verified state and backups according to your retention policy. Stopping the service alone keeps history.

## 中文

默认没有遥测、注册、自动更新检查、远程命令或预置网络目标。主机指标保存在本地。启用探测后，目标会看到源地址，域名解析也会留下请求。配置回程目标后，首测、每日北京时间 21 点及手动检测会发送 UDP 探测，必要时补测 ICMP。回程识别使用离线 ASN 表，逐跳地址在保存及 Agent 上报前按 IPv4 /24、IPv6 /48 截断，私网跳点地址省略。掩码无法保证匿名。

面板登录后能看到所有已接入节点的系统信息、标签、指标、套餐和历史。Agent 通过 HTTPS 向指定主机发送数据，主机可见其连接地址及用于比较目标的摘要。手动校准的读数与本地基线保存在 SQLite，登录后可查看当前账期适用的记录，旧值会保留至覆盖或清除。手动体检可选公共服务，服务方能看到 VPS 出口地址。反向代理、日志和备份也可能保留信息。请用中性名称，妥善管理磁盘和备份。应用自身没有提供磁盘加密。

分钟样本保留 90 天，小时聚合保留两年，日聚合长期保存，回程、体检报告（每节点最多 100 份）和已结束事件保留 90 天。退出会话立即撤销，停用服务会保留已有数据。发布问题时仅使用合成示例。

## Manual network health / 手动网络体检

Health checks run only on demand. Approved targets and enabled external services can see the VPS source address. External lookups are off by default. There are no bandwidth tests. Local health tables keep at most 30 recent reports per node and hold results apart from historical monitoring. Export removes aliases, addresses and hop details; review the export before sharing.

体检仅手动发起。获准目标和手动启用的外部服务可看到 VPS 出口地址。默认不查询外部服务或测带宽。体检报告与日常采样独立，导出时移除目标别名、地址和跳点。
