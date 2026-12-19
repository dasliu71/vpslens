# Reporting security issues

Use GitHub's **Security → Report a vulnerability** if available. If the button is missing, open a blank issue asking the maintainer to enable private reporting. Do not include the vulnerability, logs, screenshots, IPs, cookies, tokens, configuration, or database files in a public issue. Wait for a private channel before supplying details.

Include the release version, platform, impact, and the smallest safe reproduction using a throwaway local environment. This is a community-maintained release candidate. Security work targets the current main branch and latest candidate. No response-time guarantee is implied.

## Deployment boundaries

- The hub binds only to IPv4 loopback. For remote access use an SSH tunnel or a trusted HTTPS reverse proxy on an isolated origin. Preserve the host, set PanelOrigin, disable caching and do not log access keys, request bodies, cookies or authorization headers.
- Protect the private state directory. Anyone with its login key can view all enrolled nodes. Stop the hub, replace the key with a fresh high-entropy private key or move the old file to a protected location, and restart to invalidate prior sessions. Rotate compromised agent tokens on both ends.
- An agent is trusted to report its own metrics. Each needs a separate token. Never enroll a machine controlled by an untrusted party. Keep endpoint lists local and use only systems you are allowed to monitor.
- If a credential is committed, revoke or rotate it first. Removing the current file alone cannot remove copies, earlier commits or forks.

## 中文

优先在仓库的 Security 页面私下报告漏洞。看不到入口时，公开 Issue 只写“请开启私密漏洞报告”，不要披露细节。不要上传真实配置、密钥、Cookie、日志原文、数据库、地址或未处理截图。若凭据泄露，先撤销或轮换，再处理历史记录与副本。
