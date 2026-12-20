# <img src="web/public/icon.svg" width="36" alt=""> VPSLens

**哪台 VPS 值得续费？把几台机器放在同一个晚高峰里比较。**

在手机上看同一目标的延迟、P95 和失败率，再核对回程、浏览器测速与月费。单机运行一个 Linux 程序就能监控，增加 VPS 时再接入 Agent。数据留在自己的 SQLite 里。

[**体验三机对比**](https://dasliu71.github.io/vpslens/) · [社区讨论](https://github.com/dasliu71/vpslens/discussions) · [English](README.md) · [安装与配置](docs/guide.zh-CN.md) · [数据与隐私](docs/privacy.md) · [参与开发](CONTRIBUTING.md) · [安全反馈](SECURITY.md)

<img src="docs/zh-compare.png" alt="三台 VPS 的 7 天晚高峰排名" width="32%"> <img src="docs/zh-fleet.png" alt="三机总览" width="32%"> <img src="docs/zh.png" alt="单机详情与 24 小时网络曲线" width="32%">

**用模拟数据做一次续费选择**　[查看对比图](docs/zh-compare.png) · [安装包](https://github.com/dasliu71/vpslens/releases/latest) · [两台机器怎么比](docs/compare.md#zh)

| 同一个探测目标，近 7 天 | Aurora | Birch |
| --- | ---: | ---: |
| 全天 P95 | **49.7 ms** | 62.2 ms |
| 晚高峰 P95 | 115.2 ms | **57 ms** |
| 晚高峰探测失败率 | 2.22% | **0.16%** |

晚上使用为主的人更有理由试 Birch。把演示切到 30 天，第三台 Cedar 只有 18 天数据，仍能看数值，但不参与排名。以上均为教学数据，与任何服务商无关。

## 它能帮你判断什么？

- **是机器忙，还是网络慢？** 每 5 秒采集 CPU、内存、磁盘和上下行速率。添加自己的目标后，每分钟检测 TCP 或 ICMP，首页直接看最近 24 小时。
- **今天慢，还是一直慢？** 点击目标对比最新值和 7 天、30 天 P95。百分位数取自成功的原始分钟样本。失败率另算，未采集时段不补零。
- **流量够用到下次重置吗？** 主机可输入服务商当前用量，补上安装前的消耗，之后每 5 秒叠加网卡增量。按自定义重置日结算，采集满一天且覆盖率达到 98% 后再预测。
- **多台服务器怎么选？** 相同目标叠加对比，筛选晚高峰。首页点一次即可测速，约用 5 MiB。上传失败可以单独重试。结果显示当前访问路径下的 HTTP 体验。服务器发出的线路检测可查看掩码网段与离线 ASN 识别结果。

无须注册，没有遥测或远程命令功能。SQLite、网页和 ASN 数据内嵌。默认只监听本机，不预设外部探测目标。主服务器宕机时，面板也会离线。

## 先体验，再安装

[在线演示](https://dasliu71.github.io/vpslens/)打开即用，数据由浏览器模拟。取消勾选「晚高峰」查看排名变化，再选 30 天查看样本不足的节点。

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

首次安装到兼容的 systemd 主机可执行 `sudo ./vpslens install`。服务使用独立数据库和登录密钥。升级与回退步骤见 [运维指南](docs/guide.zh-CN.md)。

## 从源码构建

需要 Linux、Go 1.26、支持静态链接的 GCC 或 musl-gcc、GNU Make、Node.js 24 和 npm。构建演示还需要 Python 3。

```sh
make
./vpslens version
./vpslens -validate -config config.example.json
```

欢迎中英文反馈。先看 [路线图](docs/roadmap.md) 和 [贡献说明](CONTRIBUTING.md)。报告问题只用模拟数据。项目代码采用 Apache-2.0 许可，第三方内容见 [NOTICE](NOTICE)。
