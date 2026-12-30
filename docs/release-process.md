# Release and deployment process / 版本发行与部署

## Architecture / 架构

- Hub: Go binary embeds Vue, stores ordinary metrics and full-check job history in SQLite; login/session and node authentication separate.
- Legacy agent: continues HTTPS `POST /api/report`. New full-check agent optionally polls `POST /api/full-agent` with its individual key. The browser talks to administrator-only `/api/remote-full`; it cannot send shell commands, destination addresses or policies. Each node owns its database and approval policy; only bounded operations and redacted reports cross HTTPS. Offline or unconfigured remote results are never replaced by the hub.
- Optional quality collector: separate SQLite with bounded growth; reads explicit locally approved targets and writes an atomic, redacted JSON snapshot. Browser accesses only authenticated `GET /api/quality-snapshot`. No separate public port or Worker required.
- Existing reverse proxies and private hosting configuration remain operator-managed. Do not copy a production configuration or database into the repo. Optional edge-cache implementations must not serve authenticated JSON or retain stale static asset hashes. Use normal immutable hashed frontend paths and preserve the configured origin.

## Source of truth / 版本管理

1. Start from the current public Git commit; keep a private deployment manifest recording source commit, binary SHA-256, exact Go/Node version, build flags, and separate private deployment-policy fingerprints. Do not upload the manifest if it has machine identifiers.
2. Develop in an independent branch. Redact source and fixtures (credentials, IPs, domains, internal routes, data files, raw probe targets); publish only authorized general templates. Run `scripts/release_check.py`, exact-value local privacy scan, dependency review, Go tests/vet/race, Python adapter tests and mobile/desktop synthetic UI tests. Do not use production data in CI.
3. Rehearse fresh install and old-to-new-to-old migration, including fixture DB, keys, old agent, and unavailable nodes. Review any new data fields for backward compatibility. Document absent and externally dependent functions separately.
4. Merge only after required amd64/arm64 checks pass, create an immutable matching version tag (do not overwrite tags), and publish the verified archives, `SHA256SUMS`, changelog and synthetic screenshots. Record CI run/commit. Preserve old releases.
5. Deploy to production only under separate authorization, taking consistent backups first. Use the manifest and verified archive, preserve prior configurations and state, check actual service process/version, confirm ordinary agent reporting, verify history, and roll back on failure. Never modify unrelated services. No production deployment from GitHub Actions.

For a standard installation, verify the release archive against the release SHA256SUMS before extracting in a private empty directory, then run `sudo ./deploy/upgrade.sh`. Custom paths, units or drop-ins require the manual procedure in the existing [guide](guide.md), preserving the actual configuration and state. The helper refuses nonstandard installation and never contacts remote APIs.
