# Compare two VPSs on your phone

[中文](#zh) · [Agent setup](guide.md#agent-enrollment)

1. Without a server, use the three-node demo built from this source. Switch peak hours off and on. Look at **P95** (the threshold at or below which roughly 95% of successful measurements fall) and the failure rate separately. Pick 30 days to see an unranked node.
2. For your own test, connect a second node following the agent guide. On both machines set the same probe label, protocol and destination. For TCP include the same port. Use an address you control or have permission to check. Reusing a hostname does not guarantee identical DNS answers.
3. Choose **Compare → 24 h** after a full day. Then try 7 and 30 days. Peak hours are 20:00–23:00 UTC+8, end excluded. Choose the same measurement type, check sample counts and review the overlaid chart.
4. At one sample per minute a full seven-day evening window contains 1,260 attempts. A node needs at least 1,008 attempts and 30 successes to qualify. A timeout counts as an attempt. Missing minutes reduce coverage. The current configuration must match, so rename a probe whenever its endpoint changes. For network-series ranking, the eligible matching-target nodes must additionally achieve 80% common successful minute coverage over the original planned window. Unranked values remain independent.
5. Compare failures, costs, transfer allowance and same-batch VPS probes to shared targets before renewing.

<a id="zh"></a>
## 在手机上比较两台 VPS

1. 不安装也能体验。打开从当前源码构建的三机演示，切换晚高峰，看第一名如何变化。P95 表示约 95% 的成功样本没有超过的值。失败单独统计。切到 30 天，观察样本不足的节点。
2. 真机按[接入指南](guide.zh-CN.md)添加第二台 Agent。两边用同一个标签、同一协议和同一个获准探测的地址，TCP 还要同端口。域名相同也可能解析到不同地址。
3. 采满一天后，进入「对比 → 24 小时」，按需切换 7 天、30 天。晚高峰按北京时间 20:00 至 23:00 前统计。先确认样本数，再看趋势线。
4. 一分钟一次，7 天晚高峰共 1,260 次机会。至少要有 1,008 次尝试、30 次成功才能参排。超时算尝试，缺采降低覆盖率。系统比对当前目标配置，正式网络指标排名还要求符合资格的同目标节点共同成功分钟占完整计划窗口至少80%；未排名行保留单机统计。换地址请更换标签。
5. 续费前结合失败率、月费、流量和同批次相同目标的 VPS 探测结果。
