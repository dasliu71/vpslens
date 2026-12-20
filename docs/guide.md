# VPSLens operating guide

[中文](guide.zh-CN.md) · [Privacy](privacy.md)

## First run

Check `uname -sm` and verify the selected release archive against its SHA256SUMS. A checksum from the same source detects transfer errors but does not prove publisher identity. In a private directory, run `./vpslens check` for a read-only check of installation paths, network interfaces and metrics. Try `./vpslens` as a regular user. It creates vpslens.db and vpslens.db.key in the working directory. The hub listens on 127.0.0.1:18765. Use -port for another unprivileged local port or -db for a different database path. The key follows the database path with a .key suffix.

Open the dashboard and use the generated key from a private terminal. Remembered sessions last up to 30 days. Other sessions expire after 12 hours or when the browser drops the cookie. Sign out to revoke the session. Rates appear after about five seconds and the first historical traffic sample after about a minute. Stop with Ctrl+C.

## Remote access

To try the dashboard from another computer without publishing a port, run the following on that computer with your SSH account and host substituted.

```sh
ssh -N -L 127.0.0.1:18765:127.0.0.1:18765 user@server.example
```

Browse to http://127.0.0.1:18765 on that computer. For a phone, set up a trusted HTTPS reverse proxy at the root of a dedicated domain and set PanelOrigin to the exact origin including any nonstandard port, with no trailing slash. Example value `https://panel.example.invalid`. Preserve Host, cookies and request headers. Do not cache, transform or buffer speed payloads. Do not log secrets. After setting the origin use HTTPS for sign-in. The application does not configure DNS, TLS, reverse proxies or firewall rules.

## New systemd installation

Requires systemd with DynamicUser, StateDirectory, LoadCredential and %d support, /usr/bin/systemctl and a free local port 18765. Stop your trial first. Only the installer requires root.

```sh
sudo ./vpslens install
sudo systemctl is-active vpslens.service
sudo systemctl is-enabled vpslens.service
sudo ss -lntp 'sport = :18765'
```

The installer refuses to replace existing files. It writes /usr/local/bin/vpslens, /etc/vpslens/config.json and /etc/systemd/system/vpslens.service, reloads systemd and enables the service. The service runs as a dynamic user with its own state under /var/lib/vpslens. It does not import a manual trial. In a private terminal read the new key with `sudo cat /var/lib/vpslens/vpslens.db.key`. If startup fails inspect `sudo journalctl -u vpslens.service -n 40 --no-pager` locally. Never post the raw output.

For a single hub before enabling HTTPS, confirm that the expected service owns port 18765. Run `sudo python3 verify_local.py` only on that trusted host. This optional script reads the local service key and signs into the loopback listener, checks a sampling interval and signs out. It requires network counters. A successful run does not prove public reachability.

## Configuration

Edit /etc/vpslens/config.json locally. Keep mode 0600. Always validate before restarting. Outside systemd, pass the file explicitly with -config. The executable never reads a working-directory config automatically.

```sh
sudo /usr/local/bin/vpslens -validate -config /etc/vpslens/config.json &&
sudo systemctl restart vpslens.service
```

The example below opts into a TCP check of the local dashboard. All plan values are fictitious. The default shipped configuration contains no probes or plans.

```json
{
  "Name": "Local",
  "Interface": "",
  "Targets": {"Dashboard": "127.0.0.1:18765"},
  "ICMP": {},
  "Returns": {},
  "Plans": {"Local": {"ResetDay": 1, "Mode": "both", "UTCOffsetMinutes": 0, "LimitGB": 500}},
  "Agents": {}
}
```

- Name is the history identifier. Interface defaults to the sum of non-loopback interfaces, which may double count bridges. Set the real egress interface. Root filesystem use and host counters can differ from container limits.
- Targets maps names to TCP host:port pairs. ICMP maps names to public IP literals. Up to 12 combined. A host that cannot open a ping socket is marked unavailable. Do not run as root to suppress this indication. TCP checks establish a connection and close it without an application handshake.
- Returns maps up to six unique names to authorized public IPv4 or IPv6 addresses. A newly configured hub checks immediately if a label has no saved trace. The hub requests a first check from an agent with no saved routes on enrollment. After that, automatic checks run daily at 21:00 UTC+8. The dashboard accepts manual runs whenever idle. Live metrics and minute checks keep their original cadence. Upgrade the hub first. UDP port 33434, up to 32 hops, Linux error queue. Up to four unanswered hops per destination get one extra attempt each. If UDP does not confirm the destination, the worker tries an independent ICMP trace using a Linux ping socket. If that fails or is unavailable, UDP evidence remains. A recent successful TCP check to the same literal IP on the hub may confirm service reachability separately. No additional privileges are required to run the panel. Asterisks indicate no reply. The offline ASN lookup cannot certify a route product, city or reverse direction. Recent results include up to 60 traces per node. The 7 and 30 day views show the final observation of each sampled day in UTC+8. Stable changes require three matching completed routes on each side of a change.
- Plans uses node names. Mode is both, tx or rx. LimitGB uses decimal GB. ResetDay is 1–31 with month-end clamping. UTCOffsetMinutes defaults to 480. Price and Region are free text. ExpiresOn uses YYYY-MM-DD. AutoRenew advances the displayed date by calendar months only. No payment is made. Billing estimates exclude unobserved periods.
- AlertPercent defaults to 90 for three consecutive minute samples. Events are displayed in the dashboard. Quick sends five small requests. Standard adds 5 MiB and Deep uses 30 MiB per node plus overhead. HourlyMiB defaults to 128 per process window. Restart resets this allowance. Speed test paths and network labels are supplied by the operator.
- With two or more nodes the fleet view appears. Compare 24 hours, 7 days or 30 days. Peak hours are 20:00–23:00 UTC+8. Probe ranking needs matching current endpoints, at least 80% coverage and 30 successes. Change names if addresses change. Equal DNS names can resolve differently.

## Using the dashboard

**Monthly traffic** · On the hub, tap the usage row and enter the current provider total in decimal GB. The estimate adds only subsequent interface bytes to that reading. Directional totals still show local counters. The estimate updates every five seconds, rounded to two decimals. It stops applying on a new period or different billing mode. Recalibrate after a gap, interface change or delayed provider update. Remove calibration to return to interface totals. No provider credentials or automated billing requests are needed. Optional plan fields include `"Country":"US"`, `"Bandwidth":"500 Mbps"` and `"Role":"Primary"`. Use an uppercase two-letter country code.

**Routes** · Expand a row for masked hops, visible segments and recent evidence. The destination does not establish transit. AS4134 alone cannot establish a 163 segment. A question mark signals prefix evidence only. Downstream carriers and distinct 59.43 subnets are shown separately. Subnet counts cannot distinguish GIA from GT. Conflicts are flagged per hop. Repetition counts completed traces with matching visible segments. Uncertain matches cannot trigger change events. Use a new label when changing destinations.

**Local test** · Stay in the foreground. One tap sends five small requests, downloads 4 MiB and uploads 1 MiB. Details offers latency-only and deep modes. Measurements include any proxies, tunnels and CDNs. Forward /api/ticket, /api/speeds, /measure and /api/measure with query, body, X-Measure and the X-Received-Bytes response header intact. The hub tries the alternate path on an initial HTML response, 404, 405 or network error. If upload fails, keep the download and retry with 512 KiB. Check access rules, proxy size limits, clocks and hourly budgets. Copy diagnostics omits hostnames, credentials and addresses. Upgrade remote agents with the hub.

## Agent enrollment

On the hub set PanelOrigin and add a unique agent name under Agents with an independently generated random token of at least 32 characters. On each remote host run the same executable as a nonprivileged user with a private -config file containing Name, Endpoint (the hub HTTPS origin followed by /api/report) and the matching Token. Optionally configure local probes. Keep clocks synchronized. Use a service manager to supervise the agent. The install command sets up a hub by default. Do not put tokens on the command line.

Agents initiate HTTPS reports and have no default listener. Remote browser tests additionally need an agent SpeedPort on loopback, PanelOrigin equal to the hub origin, and a dedicated HTTPS proxy forwarding only /measure. Map the agent name to its HTTPS origin in the hub's SpeedOrigins. Keep separate tokens for each node. Do not expose an agent port directly.

## Upgrade, rollback and removal

Stop the service and back up the executable, unit, configuration and complete resolved state directory with private permissions. The state path may be a symlink. Verify the backup and record the current version. Validate the current configuration with the new verified binary, install it in /usr/local/bin/vpslens with mode 0755, and start the service. Verify login, history and the next minute sample. Do not rerun the fresh installer.

If verification fails stop the service, restore the original executable and matching state, configuration and unit from your backup, reload systemd if the unit changed, and start the previous version. To retire the service run `sudo systemctl disable --now vpslens.service`. After reviewing ownership, remove only its executable and unit and reload systemd. Preserve the private configuration, key and database unless you intend to erase them.
