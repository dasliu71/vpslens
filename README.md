# <img src="web/public/icon.svg" width="36" alt=""> VPSLens

**Which VPS would you renew? Compare several servers against the same destination at peak hours.**

See median latency, P95 and failed checks side by side on your phone. Inspect routes, browser speed tests and monthly prices. Start with one Linux binary and a local SQLite database. Add agents when you have more servers.

[**Try the three-server demo**](https://dasliu71.github.io/vpslens/) · [Discussions](https://github.com/dasliu71/vpslens/discussions) · [简体中文](README.zh-CN.md) · [Install and configure](docs/guide.md) · [Privacy](docs/privacy.md) · [Contribute](CONTRIBUTING.md) · [Security](SECURITY.md)

<img src="docs/en-compare.png" alt="Seven days of peak-hour latency across three VPSs" width="32%"> <img src="docs/en-fleet.png" alt="Three demo servers" width="32%"> <img src="docs/en.png" alt="Host details and 24-hour network history" width="32%">

**Try a renewal decision** · [Comparison](docs/en-compare.png) · [Linux downloads](https://github.com/dasliu71/vpslens/releases/latest) · [Pair two nodes](docs/compare.md)

| Same target over 7 days | Aurora | Birch |
| --- | ---: | ---: |
| All-day P95 | **49.7 ms** | 62.2 ms |
| Peak P95 | 115.2 ms | **57 ms** |
| Failed peak checks | 2.22% | **0.16%** |

For evening use, try Birch first. Switch to 30 days and Cedar stays visible but unranked with only 18 days of coverage. All values are simulated for the walkthrough. No provider is represented.

## What can I learn?

- **Is my VPS busy or is the network slow?** See CPU, RAM, disk and transfer rates every five seconds. Add your own TCP or ICMP destinations for one-minute checks. The 24-hour view separates timeouts from missing data.
- **Is that spike unusual?** Compare the latest reading with 7-day and 30-day P95 calculated from successful minute samples. Check failures separately. Expand a server-side route to see masked hops and offline ASN attribution.
- **Will I run out of traffic?** Choose reset day and billing direction. On the hub, enter the current provider total once to include usage before installation. Live interface deltas update the estimate every five seconds. Forecasts wait for at least a day of history and 98% coverage.
- **Which server works best from here?** Tap Start test for a 5 MiB browser test. Retain partial results and retry a failed upload separately. Compare matching probes and test batches across nodes. HTTP results include any proxy or CDN in your path.

No account signup, analytics or remote shell. SQLite, web assets and ASN data are embedded. Network probes are off until configured. A hub outage takes its dashboard offline.

## Try it before installing

[Open the live demo](https://dasliu71.github.io/vpslens/) without signing in. Toggle peak hours to see the ranking change, then select 30 days to see why one server is unranked. All demo data is simulated in your browser.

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

For a first systemd installation on a compatible Linux host, stop the trial and run `sudo ./vpslens install`. The service has its own database and key. See the [operating guide](docs/guide.md) for the exact paths, upgrades and rollback.

## Build from source

Linux, Go 1.26, GCC with static C libraries or musl-gcc, GNU Make, Node.js 24 and npm. Python 3 builds the offline demo. Development runs need no root access.

```sh
make
./vpslens version
./vpslens -validate -config config.example.json
```

Issues and contributions are welcome in English and Chinese. Start with the [roadmap](docs/roadmap.md) and [contribution guide](CONTRIBUTING.md). Use synthetic data in reports.

Apache-2.0 for project code. [Third-party notices](NOTICE) · [ASN data attribution](licenses/IPtoASN.txt).
