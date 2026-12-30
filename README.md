# <img src="web/public/icon.svg" width="36" alt=""> VPSLens

**Lightweight, self-hosted monitoring for VPS owners.**

Check a single server on your phone. Compare several over the same evening hours. Use latency history, transfer budgets and monthly costs to decide which to renew.

[**Live demo**](https://dasliu71.github.io/vpslens/) · [Discussions](https://github.com/dasliu71/vpslens/discussions) · [简体中文](README.zh-CN.md) · [Install and configure](docs/guide.md) · [Privacy](docs/privacy.md) · [Contribute](CONTRIBUTING.md) · [Security](SECURITY.md)

<a href="https://dasliu71.github.io/vpslens/#single"><img src="docs/en.png" width="32%" alt="Single server"></a> <a href="https://dasliu71.github.io/vpslens/#fleet"><img src="docs/en-fleet.png" width="32%" alt="Fleet"></a> <a href="https://dasliu71.github.io/vpslens/#compare"><img src="docs/en-compare.png" width="32%" alt="Peak hours"></a>

[One server](https://dasliu71.github.io/vpslens/#single) · [Fleet](https://dasliu71.github.io/vpslens/#fleet) · [Peak hours](https://dasliu71.github.io/vpslens/#compare) · [Return routes](https://dasliu71.github.io/vpslens/#routes) · [Traffic forecast](https://dasliu71.github.io/vpslens/#traffic) · [Network health](docs/network-health.md)

## Which server would you use at night?

**Try a renewal decision** · [Comparison](docs/en-compare.png) · [Linux downloads](https://github.com/dasliu71/vpslens/releases/latest) · [Pair two nodes](docs/compare.md)

| Same target over 7 days | Aurora | Birch |
| --- | ---: | ---: |
| All-day P95 | **49.7 ms** | 62.2 ms |
| Peak P95 | 115.2 ms | **57 ms** |
| Failed peak checks | 2.22% | **0.16%** |

For evening use, try Birch first. Switch to 30 days and Cedar stays visible but unranked with only 18 days of coverage. All values are simulated for the walkthrough. No provider is represented.

[Turn off peak hours](https://dasliu71.github.io/vpslens/#compare) to see Aurora and Birch trade places. Peak hours run from 20:00 to 23:00 UTC+8. Ranking requires a matching target, at least 80% coverage and 30 valid samples. P95 uses successful minute samples. Failures are counted separately.

## From a slow connection to a renewal decision

<a href="https://dasliu71.github.io/vpslens/#routes"><img src="docs/en-routes.png" width="32%" alt="ICMP retry"></a> <a href="https://dasliu71.github.io/vpslens/#traffic"><img src="docs/en-traffic.png" width="32%" alt="Usage warning"></a>

| Question | Explore the demo |
| --- | --- |
| CPU or network? | [One server](https://dasliu71.github.io/vpslens/#single) shows CPU, RAM, disk and transfer rates every five seconds. Configure TCP or ICMP targets for minute checks. |
| How long was the spike? | [Tap a target](https://dasliu71.github.io/vpslens/#single) to see [24 hours](docs/en-history.png) and compare 7- and 30-day P95. Minute data lasts 90 days, hourly data two years and daily summaries indefinitely. |
| Which VPS should I keep? | [Review costs, renewals and usage](https://dasliu71.github.io/vpslens/#fleet), then [compare matching targets](https://dasliu71.github.io/vpslens/#compare) across time windows. |
| Why are hops missing? | [Expand the second route](https://dasliu71.github.io/vpslens/#routes) for an ICMP retry after an unconfirmed UDP trace. Masked hops and offline ASN data can suggest CN2, 163, AS4837 or CMIN2. Missing replies do not establish packet loss. Hops cannot verify commercial tiers such as GIA. |
| Will my allowance last? | [Try three budget levels](https://dasliu71.github.io/vpslens/#traffic). Set reset day and billing direction. Calibrate the hub with a provider reading. Forecasts require a day of data and 98% coverage. Confirm billing with your provider. |
| Which network is steadier? | Compare the same targets across hosts. Start manual probes from the VPS. |

## Manual network health

The network health entry below the probe table opens on-demand local checks, a 31 × 3 optional catalog matrix, and independent report history. [Configuration and limits](docs/network-health.md). No national endpoints or external services are enabled by default.

## Optional continuous network quality (6.6)

[Configuration, methodology and limits](docs/quality.md) · [Architecture, release and rollback process](docs/release-process.md). Add explicitly authorized dual-stack TCP/TLS targets and TCP MTR returns; opt into actual Globalping forward probes and RIPE RIS/RPKI, DROP and Tor evidence. Empty coverage and unavailable sources remain visible. Full-check agents can use their own private policy and storage over the authenticated HTTPS exchange.

## Hosting and privacy

- Mobile layout with [dark mode](docs/en-dark.png). One Go binary embeds Vue and SQLite. No Docker required. Add agents only for additional hosts.
- No signup, telemetry or remote shell. Listens on loopback by default. You choose external targets. A hub outage takes the dashboard offline.
- The demo uses simulated data and never connects to your servers or runs real speed tests.

## Choosing a monitoring tool

Based on the linked project descriptions. These starting points overlap.

| Project | Start here for |
| --- | --- |
| [VPSLens](https://dasliu71.github.io/vpslens/#compare) | Comparing peak hours, routes and traffic budgets |
| [Nezha](https://github.com/nezhahq/nezha) | Server and website checks, alerts, scheduled jobs and web terminal |
| [Komari](https://github.com/komari-monitor/komari) | Agent-based server metrics in a web dashboard |
| [Beszel](https://github.com/henrygd/beszel) | Host and Docker statistics, history and alerts |
| [Uptime Kuma](https://github.com/louislam/uptime-kuma) | HTTP, TCP and DNS uptime checks and multiple status pages |

### Offline demo

To run the three-node demo offline, use `make ui demo` from this source tree and open `out/VPSLens-demo.html`. The v6.2.0 release includes the earlier single-node demo. Look for **VPSLens-demo.html** in [Releases](https://github.com/dasliu71/vpslens/releases). Open it locally to explore the dashboard without any server connection.

## Run on Linux

Use a published archive for x86-64 (amd64) or AArch64 (arm64) and its SHA256SUMS. From an empty directory containing both files, verify the archive and try an unprivileged local run.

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

Open **http://127.0.0.1:18765** on that machine. Read the generated `vpslens.db.key` in a private terminal. For a remote VPS use the [SSH tunnel instructions](docs/guide.md#remote-access). Do not publish the key. Press Ctrl+C to stop.

For a first systemd installation on a compatible Linux host, stop the trial and run `sudo ./vpslens install`. The service has its own database and key. See the [operating guide](docs/guide.md) for the exact paths, upgrades, rollback and removal.

## Build from source

Linux, Go 1.26, GCC with static C libraries or musl-gcc, GNU Make, Node.js 24 and npm. Python 3 builds the offline demo. Development runs need no root access.

```sh
make
./vpslens version
./vpslens -validate -config config.example.json
```

Issues and contributions are welcome in English and Chinese. Start with the [roadmap](docs/roadmap.md) and [contribution guide](CONTRIBUTING.md). Use synthetic data in reports.

Apache-2.0 for project code. [Third-party notices](NOTICE) · [ASN data attribution](licenses/IPtoASN.txt).

### 6.6 dashboard screenshots

Captured from the isolated browser acceptance tests using only synthetic nodes and measurements. These illustrate the responsive dashboard, not actual network results.

| View | Mobile | Desktop |
|---|---|---|
| Fleet | [390px](docs/v66-fleet-390.png) | [1366px](docs/v66-fleet-1366.png) |
| Comparison | [390px](docs/v66-compare-390.png) | [1366px](docs/v66-compare-1366.png) |
| Quality workbench | [390px](docs/v66-quality-390.png) | [1366px](docs/v66-quality-1366.png) |

