# <img src="web/public/icon.svg" width="36" alt=""> VPSLens

**为 VPS 玩家打造的轻量自托管监控面板**

一台看状态，多台比性能，长期看线路，续费有依据。打开手机，就能把服务器负载、晚高峰延迟和流量余量放在一起看。

[**在线演示**](https://dasliu71.github.io/vpslens/) · [社区讨论](https://github.com/dasliu71/vpslens/discussions) · [English](README.md) · [安装与配置](docs/guide.zh-CN.md) · [数据与隐私](docs/privacy.md) · [参与开发](CONTRIBUTING.md) · [安全反馈](SECURITY.md)

<a href="https://dasliu71.github.io/vpslens/#single"><img src="docs/zh.png" width="32%" alt="单机监控"></a> <a href="https://dasliu71.github.io/vpslens/#fleet"><img src="docs/zh-fleet.png" width="32%" alt="多机总览"></a> <a href="https://dasliu71.github.io/vpslens/#compare"><img src="docs/zh-compare.png" width="32%" alt="晚高峰排名"></a>

[单机监控](https://dasliu71.github.io/vpslens/#single) · [多机总览](https://dasliu71.github.io/vpslens/#fleet) · [晚高峰对比](https://dasliu71.github.io/vpslens/#compare) · [回程线路](https://dasliu71.github.io/vpslens/#routes) · [流量预测](https://dasliu71.github.io/vpslens/#traffic) · [网络体检](docs/network-health.md)

## 哪台 VPS 更适合晚上用？

**用模拟数据做一次续费选择**　[查看对比图](docs/zh-compare.png) · [安装包](https://github.com/dasliu71/vpslens/releases/latest) · [两台机器怎么比](docs/compare.md#zh)

| 同一个探测目标，近 7 天 | Aurora | Birch |
| --- | ---: | ---: |
| 全天 P95 | **49.7 ms** | 62.2 ms |
| 晚高峰 P95 | 115.2 ms | **57 ms** |
| 晚高峰探测失败率 | 2.22% | **0.16%** |

晚上使用为主的人更有理由试 Birch。把演示切到 30 天，第三台 Cedar 只有 18 天数据，仍能看数值，但不参与排名。以上均为教学数据，与任何服务商无关。

在[对比页](https://dasliu71.github.io/vpslens/#compare)取消勾选「晚高峰」，看 Aurora 和 Birch 互换位置。晚高峰按北京时间 20:00–23:00 统计。排名要求目标一致、覆盖率至少 80%、有效样本至少 30 个。P95 来自成功的原始分钟样本，失败率单列。

## 手动网络体检

从三网卡下方进入，按需运行体检、查看 31 × 3 可选目录矩阵和独立历史。[配置及限制](docs/network-health.md)。默认不配置全国目标或启用外部服务。

## 从一次卡顿查到续费决定

<a href="https://dasliu71.github.io/vpslens/#routes"><img src="docs/zh-routes.png" width="32%" alt="回程补测"></a> <a href="https://dasliu71.github.io/vpslens/#traffic"><img src="docs/zh-traffic.png" width="32%" alt="流量预警"></a>

| 想知道什么 | 打开演示试一试 |
| --- | --- |
| 机器忙还是网络慢？ | [单机](https://dasliu71.github.io/vpslens/#single)每 5 秒更新 CPU、内存、磁盘与实时上下行。自定义三网或服务目标，每分钟检查 TCP 或 ICMP。 |
| 这次卡顿持续了多久？ | [点一个目标](https://dasliu71.github.io/vpslens/#single)看 [24 小时曲线](docs/zh-history.png)，再对照 7 天和 30 天 P95。分钟样本保留 90 天，小时数据保留两年，每日统计长期保留。 |
| 哪台更值得留？ | [总览](https://dasliu71.github.io/vpslens/#fleet)查月费、到期日和用量，再[同目标对比](https://dasliu71.github.io/vpslens/#compare)全天与晚高峰。 |
| 回程为什么有星号？ | [展开第二条线路](https://dasliu71.github.io/vpslens/#routes)看 UDP 未确认终点后的 ICMP 补测。脱敏跳点与离线 ASN 提供 CN2、163、AS4837、CMIN2 等线路线索。缺跳不能证明丢包，线路特征不能证明 GIA 等商业等级。 |
| 流量够用到重置吗？ | [切换正常、预警、超额](https://dasliu71.github.io/vpslens/#traffic)。自定义重置日与计费方向，主机可手动校准。采满一天且覆盖率达到 98% 后预测，账单以服务商为准。 |
| 哪条线路更稳定？ | 比较同目标的延迟、失败率和回程。手动网络体检从 VPS 发起。 |

## 部署与隐私

- 手机优先，支持[深色模式](docs/zh-dark.png)。Go 单文件内嵌 Vue 页面与 SQLite，无需 Docker。单机自采，增加机器再装 Agent。
- 无需注册，无遥测，无远程命令。默认仅监听本机，外部探测目标由你设置。主机离线时面板也会离线。
- 演示全部使用模拟数据，不连接你的服务器，也不消耗测速流量。

## 如何选择监控工具

按各项目官方介绍整理，链接直达来源。这里只列推荐先看的用途，功能可能重叠。

| 项目 | 优先了解的场景 |
| --- | --- |
| [VPSLens](https://dasliu71.github.io/vpslens/#compare) | 对比多台 VPS 的晚高峰表现、回程与月度额度 |
| [Nezha](https://github.com/nezhahq/nezha) | 主机和网站监控、告警、定时任务与网页终端 |
| [Komari](https://github.com/komari-monitor/komari) | 通过轻量 Agent 收集服务器指标，在网页集中查看 |
| [Beszel](https://github.com/henrygd/beszel) | 主机与 Docker 容器历史指标、告警 |
| [Uptime Kuma](https://github.com/louislam/uptime-kuma) | HTTP、TCP、DNS 可用性与多个状态页 |

### 离线演示

从当前源码执行 `make ui demo` 生成三机演示，打开 `out/VPSLens-demo.html`。v6.2.0 的发布附件仅演示单机。在 [Releases](https://github.com/dasliu71/vpslens/releases) 中选择 VPSLens-demo.html，保存后用浏览器打开。离线演示不连接服务器，也不会发起真实测速。

## 在 Linux 上试用

从同一个发布版本下载适合本机的安装压缩包和 SHA256SUMS。x86-64 选 amd64，AArch64 选 arm64。在仅包含这两个文件的空目录运行以下命令，核实安装包校验通过。

```sh
(
  set -eu
  set -- vpslens-*-linux-*.tar.gz
  test "$#" -eq 1 && test -f "$1" || exit 1
  awk -v f="$1" '$2 == f {print; n++} END {if (n != 1) exit 1}' SHA256SUMS > .archive.sha256
  sha256sum -c .archive.sha256
  tar -xzf "$1"
  ./vpslens check
  ./vpslens
)
```

浏览器打开本机 **http://127.0.0.1:18765**。在私密终端读取当前目录的 `vpslens.db.key` 登录。远程服务器请看 [SSH 端口转发说明](docs/guide.zh-CN.md)。试用结束按 Ctrl+C。

首次安装到兼容的 systemd 主机可执行 `sudo ./vpslens install`。服务使用独立数据库和登录密钥。升级、回退、停用与移除步骤见 [运维指南](docs/guide.zh-CN.md)。

## 从源码构建

需要 Linux、Go 1.26、支持静态链接的 GCC 或 musl-gcc、GNU Make、Node.js 24 和 npm。构建演示还需要 Python 3。

```sh
make
./vpslens version
./vpslens -validate -config config.example.json
```

欢迎中英文反馈。先看 [路线图](docs/roadmap.md) 和 [贡献说明](CONTRIBUTING.md)。报告问题只用模拟数据。项目代码采用 Apache-2.0 许可，第三方内容见 [NOTICE](NOTICE)。

## 可选持续网络质量工作台（6.6）

[配置、统计口径与限制](docs/quality.md) · [架构、发行与回退流程](docs/release-process.md)。本机独立采集器支持授权双栈 TCP/TLS、TCP MTR 回程、可选 Globalping 真实去程、RIPE RIS/RPKI、DROP 和 Tor 证据；公开版本不自带私人或未经授权的端点。外部缺测不替代为本机数据。远端完整体检通过独立节点身份、HTTPS 长轮询及本机私有策略。

### 6.6 双端界面截图

由隔离环境浏览器自动验收实拍，节点、指标和报告均为模拟数据，不代表真实网络结果。

| 界面 | 手机端 | 电脑端 |
|---|---|---|
| 多机总览 | [390px](docs/v66-fleet-390.png) | [1366px](docs/v66-fleet-1366.png) |
| 多机对比 | [390px](docs/v66-compare-390.png) | [1366px](docs/v66-compare-1366.png) |
| 网络质量工作台 | [390px](docs/v66-quality-390.png) | [1366px](docs/v66-quality-1366.png) |

