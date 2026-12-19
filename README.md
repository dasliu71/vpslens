# <img src="web/public/icon.svg" width="36" alt=""> VPSLens

**A mobile-first, self-hosted VPS dashboard for Linux.** Track server load, network quality and monthly traffic in one place. One executable on your first server. Optional agents for the next ones.

[简体中文](README.zh-CN.md) · [Install and configure](docs/guide.md) · [Privacy](docs/privacy.md) · [Contribute](CONTRIBUTING.md) · [Security](SECURITY.md)

<img src="docs/en.png" alt="Demo server with 24-hour network charts and traffic allowance" width="31%"> <img src="docs/en-history.png" alt="Probe history and raw-sample percentiles" width="31%"> <img src="docs/en-dark.png" alt="Dark appearance on mobile" width="31%">

*VPSLens 6.1 · Simulated data. See the [change log](CHANGELOG.md) before upgrading.*

## What can I learn?

- **Is my VPS busy or is the network slow?** See CPU, RAM, disk and transfer rates every five seconds. Add your own TCP or ICMP destinations for one-minute checks. The 24-hour view separates timeouts from missing data.
- **Is that spike unusual?** Compare the latest reading with 7-day and 30-day P95 calculated from successful minute samples. Check failures separately. Expand a server-side route to see masked hops and offline ASN attribution.
- **Will I run out of traffic?** Choose reset day and billing direction. On the hub, enter the current provider total once to include usage before installation. Live interface deltas update the estimate every five seconds. Forecasts wait for at least a day of history and 98% coverage.
- **Which server works best from here?** Tap Start test for a 5 MiB browser test. Retain partial results and retry a failed upload separately. Compare matching probes and test batches across nodes. HTTP results include any proxy or CDN in your path.

No account signup, analytics or remote shell. SQLite, web assets and ASN data are embedded. Network probes are off until configured. A hub outage takes its dashboard offline.

## Try it before installing

Look for **VPSLens-demo.html** in [Releases](https://github.com/dasliu71/vpslens/releases). Open it locally to explore the dashboard without any server connection. To build the same demo from source, run `make ui demo` and open `out/VPSLens-demo.html`.

## Run on Linux

Use a published archive for x86-64 (amd64) or AArch64 (arm64) and its SHA256SUMS. From an empty directory containing both files, verify the archive and try an unprivileged local run.

```sh
sha256sum --check --ignore-missing SHA256SUMS &&
tar -xzf vpslens-*-linux-*.tar.gz &&
./vpslens check &&
./vpslens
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
