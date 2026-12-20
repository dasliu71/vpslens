# Local full-health preflight

The full-health executor is off by default. The existing panel and scheduled
monitoring do not need a new policy. Do not feed the executor a public
community directory or create a browser control for arbitrary test targets.

An operator may provide a locally stored JSON policy through
`-full-health-policy /absolute/private/file.json`. Use
`-validate-full-health -full-health-policy /absolute/private/file.json` first.
A private file named `<config>.full-health.json` beside an explicitly
selected local config is equivalent; the explicit flag wins. This avoids
editing a deployed unit or loosening its privileges.
This checks the policy, selected source on the accounting interface, existing
socket prerequisites and verified tools. No target probe, upload, or download
is sent by that check. Do not use this option on an existing production unit
until isolated acceptance and release verification are complete.

The private policy contains:

- An `Approval` with an explicit measurement scope, current quota/counter
  attestation and expiration, the accounting interface, a bidirectional budget
  with a stop reserve, and evidence references for every exact IPv4/port pair.
  The tool does not fetch or infer consent from the reference URLs. References
  are never copied into the report.
- One matching group of fixed TCP latency targets, TCP and UDP route targets,
  limited iPerf3 sites, and a separate approved 1400-byte UDP echo target.
  Latency, route and throughput inventories are not interchangeable.
- Separately installed, vetted executable paths and recorded digests. The
  NextTrace adapter is limited to the reviewed source revision, numeric IPv4,
  one fixed protocol, fixed limits, and output with map, geography and reverse
  DNS disabled. It requires existing socket access. It does not set capability
  bits, execute via sudo, loosen the unit, or install the tool.
- Operator-verified test limits for each throughput site and both directions.
  iPerf3 requested bytes are a target and not a billing counter. Use the
  measured interface delta, a cancellation reserve and a time limit.

A TCP connect is a latency observation, not evidence of the intermediate TCP
route. The native IPv4 UDP error queue can identify some UDP hops without raw
socket permission; it is not substituted for TCP. Missing TCP route evidence
blocks full acceptance even if UDP works. Route targets can define UDPPort
when the operator publishes separate TCP and UDP ports; the runner binds
each port to its approved protocol, and a port change makes reports
incomparable. Loopback samples and mock results
do not establish WAN routes, carrier coverage or production throughput.

During isolated acceptance, a verified quota/counter receipt is one-use
for the full live run, including cancellation or restart. Reopening the
same run is safe, but replaying its receipt cannot reset the 10 GB stop
budget. Review the observed data and verify the remaining allowance before
authorizing a different run. This does not modify the normal monitoring
schedules or past reports.

The private pair-comparison core admits only two independent local workers
with the same measurement scope, distinct meter receipts, and a shared batch
ID. Neither worker starts probing before both are admitted. The report pairs
only complete, overlapping runs with eighteen matched latency slots. It
does not pool network counters or use one node as a second node. Authorized
cross-host transport is not provided by this core and must be separately
verified before making pair measurement available in a live panel.

For approved WAN packet targets, a full nonce echo or an exact matching
ICMP port-unreachable originating at the pinned UDP target is recorded
separately. A timeout, intermediate router reply, short uncorrelated quote
or refused locally oversized send never becomes proof of WAN arrival.
Receive-side confirmation does not establish the return path's MTU.

For a trial explicitly opting into `DomesticOptional`, leave the domestic
inventory empty if no approved station is available. The saved report
marks the mainland stage not tested and keeps an explicit partial status;
the eight international sites, route, latency, and combined budget checks
remain required. Configured mainland sites still use the normal adapter
and validation. No application code accepts Ookla terms for a user.

In this version's overseas-VPS preflight, the official Ookla CLI returned
`NoServersException` for mainland candidates, and its nearby directory
only supplied local US sites. No valid mainland result was obtained; US
results were not substituted. The exact reason for provider-side server
selection was not independently confirmed.

To use unprivileged Linux sockets explicitly, specify
`"RouteEngine":"linux-native-v1"` and omit `RouteTool`. This never grants
raw-socket privileges or invokes an external route tool. UDP uses its own
error queue; TCP uses per-hop TTL and only reports ICMP errors the kernel
actually exposes to that TCP socket. A connected TCP endpoint with no
intermediate-hop evidence is recorded as endpoint-only and does not satisfy
the full route gate. Do not combine TCP and UDP evidence. Runs from
different engines are not comparable. The older verified NextTrace option
continues to require pre-existing privileges and is not needed for ordinary
monitoring.

An expired or removed measurement approval blocks new tests and does not
discard existing reports or block the ordinary panel. After an interrupted
process, readback preserves the last recorded progress and does not replay a
bandwidth test automatically.

A local **isolated copy**, with its test service stopped, can use
`-retry-international <saved-run-id> -db /absolute/isolated.db` and a new
explicitly approved companion policy to retry a recorded international stage
where every slot was attempted but none passed. It refuses a running test,
an altered inventory or a reused receipt, and makes no attempts for latency,
route, packet or mainland stages. The local JSON output is separate from the
original report. A mixed success/failure report does not use this retry:
older reports do not retain enough private ordering information to identify
only the failed peers after reordering.

### Isolated international acceptance follow-up

The local `-retry-international` operator command requires a real partial
source run in a temporary database under `/tmp`. It is not a dashboard command.
After a first retry ends with both valid and failed stations, one continuation
may be authorized using a fresh one-use receipt. Keep the first retry's policy
and final output as root-owned, non-writable-by-others files and add
`RetryContinuation` to the new private policy with `PriorPolicy`,
`PriorReport` and `PriorReportSHA256`. Use absolute paths; do not publish these
files. Preserve the exact station identities and order and the tool digest.
Only recorded failed stations may run again; successful stations are not
probed, and prior results remain separate and unchanged. Keep a combined traffic
reserve. Failure codes distinguish a busy server, reset, connection error and
invalid result without exposing raw tool text or endpoint identities.


### Repeatable manual checks

Schema 1 remains a one-use trial. For a private operator-managed inventory set
`Approval.Schema` to 2 and `Approval.ManualDailyLimit` to a number of bytes
between `BidirectionalLimit` and 10,000,000,000 inclusive. Set a real
`VerifiedOn` after reviewing each endpoint and the egress meter. Set
`Expires` to an explicit cutoff or omit it for a standing manual policy.
Review and remove obsolete servers locally. Keep the policy and executables
outside public web roots. With systemd credentials, load the file as
`config.json.full-health.json` alongside `config.json`. Restart the service
to apply or revoke a policy.

Each authenticated start requires confirmation and reserves a full run in
SQLite. Finished checks charge observed interface bytes. Interrupted and
cancelled checks conservatively keep the reservation for 24 hours. Reopening
a page never starts a check. The cap limits diagnostics, not other traffic,
and does not predict a provider invoice.

Use `-validate-full-coverage` to require two sites per mainland carrier
and eight international sites during a local no-traffic check. For a
partial international-only profile use `-validate-full-health`.
Only approved distinct addresses count as sites. Extra sites in policy
order are standbys (up to ten mainland and twelve international sites
total). Each throughput measurement may have one explicit `BackupPort`
on the same host, covered by the same operator authorization. A short
busy/reset handshake can be retried once per direction after a pause.
Ports are never discovered dynamically. Failed and single-direction
samples remain visible and do not count as bidirectional results.
