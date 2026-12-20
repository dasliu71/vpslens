# VPSLens 安装与运维

[English](guide.md) · [数据与隐私](privacy.md)

## 首次试用

执行 uname -sm 确认架构，按 README 校验下载文件。同一来源的摘要能发现传输问题，不能独立证明发布者身份。请在私有空目录试用。执行 ./vpslens check 只读检查安装路径和指标。普通用户运行 ./vpslens，当前目录会生成 vpslens.db 和 vpslens.db.key。可用 -port 指定其他非特权回环端口，用 -db 指定数据库路径。密钥文件名为数据库路径加 .key。

远程访问可从自己的电脑执行以下命令，把示例账号和主机换成真实 SSH 登录目标。

```sh
ssh -N -L 127.0.0.1:18765:127.0.0.1:18765 user@server.example
```

在这台电脑打开 http://127.0.0.1:18765 并输入服务器生成的密钥。勾选记住设备后最长 30 天，普通会话最长 12 小时。主动退出会立即撤销会话。本机约 5 秒可见速率，约一分钟后形成首个历史流量样本。试用结束按 Ctrl+C。

手机建议通过已有可信 HTTPS 反向代理访问。使用独立域名根路径，将 PanelOrigin 配为实际 HTTPS 源，包含必要端口，末尾不加斜杠。保留 Host、Cookie 和请求头，禁用缓存及测速内容变换，不记录凭据。启用后请用 HTTPS 登录。程序不改 DNS、证书、代理或防火墙。不要把本地监听端口直接暴露到公网。

## systemd 全新安装

要求支持 DynamicUser、StateDirectory、LoadCredential 和 %d，存在 /usr/bin/systemctl，本机 18765 端口空闲。先停止试用进程。

```sh
sudo ./vpslens install
sudo systemctl is-active vpslens.service
sudo systemctl is-enabled vpslens.service
sudo ss -lntp 'sport = :18765'
```

安装器拒绝覆盖现有同名文件。它会写入 /usr/local/bin/vpslens、/etc/vpslens/config.json 和 /etc/systemd/system/vpslens.service，重新加载单元并启动服务。服务以动态用户运行，使用独立目录 /var/lib/vpslens，试用库不会自动导入。只在私密终端执行 sudo cat /var/lib/vpslens/vpslens.db.key 查看新密钥。

若服务无法启动，在本机查看 sudo journalctl -u vpslens.service -n 40 --no-pager。确认 18765 确由 VPSLens 监听、仍使用单机本地模式且尚未设置 PanelOrigin 时，可运行 sudo python3 verify_local.py。它会读取本机密钥，登录回环服务，等待约 65 秒检查实时指标、网卡和历史后退出。外部 HTTPS 仍需另验。

## 配置

编辑 /etc/vpslens/config.json，保持权限 0600。直接运行程序时必须用 -config 指定配置文件。每次修改后先校验再重启。

```sh
sudo /usr/local/bin/vpslens -validate -config /etc/vpslens/config.json &&
sudo systemctl restart vpslens.service
```

- Name 关联历史，投用后尽量不改。Interface 留空合计所有非回环网卡，虚拟网卡可能重复计量。建议填写真实出口。磁盘显示根分区。
- Targets 为名称到 TCP 主机与端口的映射。例如在该对象内添加 `"Dashboard": "127.0.0.1:18765"` 可检查本机面板端口。ICMP 为名称到公网 IP 的映射。两类合计最多 12 项。只添加获准检测的目标。无 ping 权限时单独提示，不计入丢包，不必提权运行。
- Returns 最多填 6 个获准诊断的公网 IPv4 或 IPv6 目标，双栈需分开命名。首次配置或新增本机回程标签时，启动后自动测一轮。已有记录的标签随服务重启保留。新 Agent 首次上报时若该节点没有回程历史，主面板会请求首测。之后每天北京时间 21:00 自动测一次，空闲时随时手动重测。实时状态和分钟探测频率不变。多机请先升级主面板。UDP 目的端口 33434，最多 32 跳。每个目标最多对四个未应答跳点各补测一次。UDP 未确认终点时使用 Linux ping 套接字独立补测 ICMP。补测未到达或套接字不可用时保留 UDP 记录，无需提升服务权限。主面板本机可用同一 IP 的近期 TCP 成功记录单独说明服务可达性。星号代表该跳未应答。离线 ASN 只能提供路径证据，不能证明商业线路等级、地理位置或另一方向。连续三次稳定的已到达路径切换到另一条连续三次稳定的路径才记录变化。
- Plans 以节点名为键。LimitGB 用十进制 GB，Mode 可填 both、tx 或 rx，ResetDay 为 1 至 31，短月按月末处理。UTCOffsetMinutes 默认 480。Price、Region 为显示文本，ExpiresOn 格式 YYYY-MM-DD。AutoRenew 仅按月推算日期，不会扣款。缺失数据可能使流量少计。
- AlertPercent 默认为 90，资源持续三个分钟样本达到阈值后记录事件。快速档仅发送 5 次小请求。标准和深度档每节点约 5 和 30 MiB，另计协议开销。HourlyMiB 默认 128，重启会重置窗口。网络与访问路径由用户自行选择。
- 第二台机器接入后自动显示总览与对比。对比周期为 24 小时、7 天和 30 天，晚高峰为北京时间 20 至 23 时。探测排名要求当前目标一致、覆盖率至少 80%、有效样本至少 30 个。更换地址时请改名，同名 DNS 也可能解析到不同节点。

## 手机首页与排查

**本月流量**　点卡片的流量行，在主机输入服务商本账期已用 GB 数。安装前的流量可用这次读数补齐。估算值为该读数加上校准后网卡新增流量，上传与下载明细仍是网卡原始累计。每 5 秒更新，保留两位小数，流量小时数字可能暂时不变。跨账期或计费方向改变时不再应用旧读数。校准后如有漏采、换网卡或服务商延迟记账，请重新校准。可随时恢复网卡统计。不会登录服务商或同步账单。

Plans 下的显示字段都可选，例如 `"Country":"US"`、`"Bandwidth":"500 Mbps"`、`"Role":"Primary"`。Country 使用两位大写国家代码。显示参数不决定实测速率和线路分类。

**回程线路**　展开查看可见的中间网络、每跳线索与近十次记录。7 天和 30 天视图按北京时间展示每天最后一次检测，跳过无记录日期。只用中间跳识别线路段。单独出现 AS4134 不标为 163，只有网段线索时使用问号，ASN 与网段冲突时在详情标出。连续一致表示可见段重复出现，含问号的结果不触发线路变化事件。详情将后段运营商与线路段分开，并统计中间跳出现的不同 59.43 子网，不凭数量区分 GIA 和 GT。UDP 无应答时保留未知，不能由机房或套餐推断隐藏线路。更换目标请换标签。

**本地测速**　首页点一次发送 5 次小请求并下载 4 MiB、上传 1 MiB。详情可只测响应或选深度模式。结果包含 CDN、代理、隧道的影响。测试时保持页面在前台。登录入口需转发 /api/ticket、/api/speeds、/measure 和 /api/measure，保留查询串、X-Measure、请求体和响应头 X-Received-Bytes。主机首次收到网页、404、405 或网络错误时会尝试备用路径。标准上传被拒绝时保留下载结果，可单独重试 512 KiB。优先对照错误阶段检查转发、体积限制、访问策略、时钟和每小时预算。诊断复制只包含版本、模式、阶段、错误和请求计数。不要公开 Cookie、票据或真实地址。远端 Agent 需一起升级。

## 增加 Agent

主机设置 PanelOrigin，在 Agents 中为每个名称分配独立、随机且至少 32 字符的令牌。远端以非特权用户运行同一程序，用 -config 指定私有配置，提供 Name、Endpoint 和 Token。Endpoint 为主面板 HTTPS 源后接 /api/report。时钟需同步。按需在远端配置探测。请用进程管理器托管，install 默认安装主面板。不要把令牌写进命令行、仓库或日志。

Agent 主动上报，默认不监听。跨机测速需在远端设置与主机一致的 PanelOrigin 和仅回环的 SpeedPort，独立 HTTPS 入口只转发 /measure，在主机 SpeedOrigins 里把节点名映射到对应 HTTPS 源。

## 升级、回退与停用

先停服务，完整备份可执行文件、配置、服务定义和实际状态目录，保留原权限。状态目录可能是链接。验证备份，使用校验过的新程序检查旧配置后，以 0755 权限替换 /usr/local/bin/vpslens。启动并验证登录、历史、下一分钟样本。不要重复运行全新安装命令。

失败时停止服务，恢复旧程序、对应的数据库和配置。单元有变化时重新加载 systemd，启动原版本。停用用 sudo systemctl disable --now vpslens.service。彻底移除时先核对归属，只清理本程序的可执行文件与单元，再重新加载单元。默认保留私有数据与凭据。
