# Contributing · 参与贡献

Start with a problem you can reproduce. Good first contributions include documentation, translation, accessibility, platform checks and reproducible cases where a chart misrepresents missing data. For new storage formats, agents, or permissions, discuss the design first.

1. Fork, branch, and run `make` on Linux. Use Go 1.26, a CGO toolchain, Node 24 and npm. No root is needed for development.
2. Exercise `./vpslens` in a private temporary directory. Never work with production credentials or a live monitoring database in a checkout.
3. Keep user-visible strings in English and Simplified Chinese. Tests must use loopback or simulated responses. Never contact public targets during tests.
4. Run `make test` and `go test -race -tags 'netgo osusergo sqlite_omit_load_extension' ./...`. For UI changes run `make demo`, then `python3 scripts/demo_test.py` and `python3 ui_test.py` with Python Playwright and Chromium installed.
5. Stage only intended files. Run `python3 scripts/release_check.py`, `git diff --cached --check` and a local secret scanner. Explain user impact and how you tested. Use only generated examples in screenshots.
6. Report sensitive issues privately following [SECURITY.md](SECURITY.md). Contributions are made under the repository license.

欢迎用中文提交 Issue 和 PR。优先改进新手安装、手机布局、统计准确性和文档。测试只使用模拟数据或本机回环地址。不要上传个人配置、服务商账单、原始日志、数据库或真实探测截图。保持对话尊重、具体，就代码和证据讨论，避免人身攻击、骚扰和隐私披露。

## Maintainers

Review tests, access changes and data collection before merging. Keep CI jobs read-only on PRs. Run the native release workflow on a tag matching the executable version. Test a clean install, rollback and a previous database snapshot on disposable supported machines before promoting a candidate to stable. Never retag a published version.
