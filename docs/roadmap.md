# Roadmap · 路线图

**Goal** · Help someone with one Linux VPS understand a slow evening or an unexpected bill from a phone. Keep deployment simple and measurements honest as more servers are added.

| Stage | Evidence needed before moving on |
| --- | --- |
| Platform coverage | Verify a clean systemd install, upgrade and rollback on disposable Debian and Ubuntu systems. Check native ARM64, mobile Safari, IPv6 and ping permissions. Document failure modes. |
| Reliability | Demonstrate recovery from a backup, preserve history across an upgrade and publish measured footprint over multiple days. Review access controls and dependencies. |
| Easier onboarding | Test whether people can reach the first chart without help. Explain the first empty minute and provide local-only configuration validation with clearer hints. |
| Better network decisions | Validate peak-hour comparisons across time zones, show paired sample counts, and make label changes obvious. Never infer service tier from a single ASN. |
| Community growth | Invite anonymized issue reports and translations. Publish short release walkthroughs showing one real problem with simulated data. Track public downloads, reproducible installation reports, issue resolution and repeat contributors. No in-app tracking. |

**6.2 后续验证**，优先验证真实安装、升级回退、长期占用、ARM64、IPv6 和手机 Safari。验证新人能否独立找到多机对比、切换晚高峰并解释不排名的原因。欢迎提交可复现的脱敏案例、翻译和兼容性改进。项目通过公开发布下载量、社区自愿反馈和问题解决情况判断改进方向，不嵌入用户行为追踪。
