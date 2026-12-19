# <img src="web/public/icon.svg" width="36" alt=""> VPSLens

**在手机上看清 VPS 的负载、网络质量和本月流量。** 一台 Linux 服务器只需运行一个程序。以后增加机器，再接入轻量 Agent。

[English](README.md) · [安装与配置](docs/guide.zh-CN.md) · [数据与隐私](docs/privacy.md) · [参与开发](CONTRIBUTING.md) · [安全反馈](SECURITY.md)

<img src="docs/zh.png" alt="手机首页与 24 小时网络曲线" width="31%"> <img src="docs/zh-history.png" alt="原始分钟样本与百分位数" width="31%"> <img src="docs/zh-dark.png" alt="深色模式" width="31%">

*VPSLens 6.1 · 截图使用模拟数据。升级请先查看[更新说明](CHANGELOG.md)。*

## 它能帮你判断什么？

- **是机器忙，还是网络慢？** 每 5 秒采集 CPU、内存、磁盘和上下行速率。添加自己的目标后，每分钟检测 TCP 或 ICMP，首页直接看最近 24 小时。
- **今天慢，还是一直慢？** 点击目标对比最新值和 7 天、30 天 P95。百分位数取自成功的原始分钟样本。失败率另算，未采集时段不补零。
- **流量够用到下次重置吗？** 主机可输入服务商当前用量，补上安装前的消耗，之后每 5 秒叠加网卡增量。按自定义重置日结算，采集满一天且覆盖率达到 98% 后再预测。
- **多台服务器怎么选？** 相同目标叠加对比，筛选晚高峰。首页点一次即可测速，约用 5 MiB。上传失败可以单独重试。结果显示当前访问路径下的 HTTP 体验。服务器发出的线路检测可查看掩码网段与离线 ASN 识别结果。

无须注册，没有遥测或远程命令功能。SQLite、网页和 ASN 数据内嵌。默认只监听本机，不预设外部探测目标。主服务器宕机时，面板也会离线。

## 先体验，再安装

在 [Releases](https://github.com/dasliu71/vpslens/releases) 中选择 VPSLens-demo.html，保存后用浏览器打开。离线演示不连接服务器，也不会发起真实测速。也可以在源码目录执行 `make ui demo`，打开 `out/VPSLens-demo.html`。

## 在 Linux 上试用

从同一个发布版本下载适合本机的安装压缩包和 SHA256SUMS。x86-64 选 amd64，AArch64 选 arm64。在仅包含这两个文件的空目录运行以下命令，核实安装包校验通过。

```sh
sha256sum --check --ignore-missing SHA256SUMS &&
tar -xzf vpslens-*-linux-*.tar.gz &&
./vpslens check &&
./vpslens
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
