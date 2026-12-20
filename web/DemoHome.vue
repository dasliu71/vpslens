<script setup lang="ts">
import { language } from './language'
const zh = language === 'zh'
const cards = [
  [
    'single',
    '单机监控',
    'One server',
    '资源、速率与 24 小时曲线',
    'Resources and 24h trends',
    'M3 12h5l3-8 4 16 2-8h4',
  ],
  [
    'fleet',
    '多机总览',
    'Fleet',
    '三台机器的月费与负载',
    'Costs and load by host',
    'M3 4h18v6H3zM3 14h18v6H3zM7 7h1M7 17h1',
  ],
  [
    'compare',
    '晚高峰对比',
    'Peak hours',
    '切换时段，查看排名变化',
    'Toggle peak hours to re-rank',
    'M4 20v-6m7 6V4m7 16V9',
  ],
  [
    'routes',
    '回程线路',
    'Return routes',
    '展开跳点，查看补测结果',
    'Inspect hops and retries',
    'M5 7a2 2 0 1 1 0-4 2 2 0 1 1 0 4M7 5h9a4 4 0 1 1 0 8H8a3 3 0 0 0 0 6h9m-3-3 3 3-3 3',
  ],
  [
    'traffic',
    '流量预测',
    'Traffic budget',
    '切换正常、预警和超额',
    'Try three usage levels',
    'M4 18a10 10 0 1 1 16 0M12 14l5-6',
  ],
  [
    'speed',
    '本地测速',
    'Browser speed',
    '同一批次的三台测速记录',
    'Three hosts in one batch',
    'M7 3v17m-4-4 4 4 4-4M17 21V4m-4 4 4-4 4 4',
  ],
]
</script>
<template>
  <div class="guide">
    <div class="intro">
      <span>VPSLens　/　{{ zh ? '交互演示' : 'Interactive demo' }}</span>
      <h1>{{ zh ? '哪台 VPS 更值得续费？' : 'Which VPS would you renew?' }}</h1>
      <p>
        {{
          zh ? '近 7 天 · 同一目标 · 晚高峰 P95 越低越好' : '7 days · Same target · Lower peak P95 wins'
        }}
      </p>
      <div v-for="(ms, n) in [115.2, 57]" :key="ms" class="meter">
        <b>{{ n ? 'Birch' : 'Aurora' }}</b>
        <div><i :style="{ width: ms / 1.2 + '%' }"></i></div>
        {{ ms }} ms
      </div>
      <a href="#compare">{{ zh ? '切换晚高峰，比较排名' : 'Explore peak vs. all-day' }} →</a>
    </div>
    <div class="choices">
      <a v-for="c in cards" :key="c[0]" :href="'#' + c[0]">
        <svg
          width="23"
          height="23"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="2"
          stroke-linecap="round"
          stroke-linejoin="round"
        >
          <path :d="c[5]" />
        </svg>
        <strong>{{ c[zh ? 1 : 2] }}</strong><span>{{ c[zh ? 3 : 4] }}</span>
      </a>
    </div>
    <p>
      {{
        zh
          ? '全部为模拟数据。无需登录，不会发起真实探测或测速。'
          : 'Simulated data. No login, live probes or speed tests.'
      }}
    </p>
  </div>
</template>
<style scoped>
.guide {
  max-width: 790px;
  margin: 12px auto;
}
.intro {
  background: linear-gradient(125deg, #101f49, #183b83 74%, #184da1);
  padding: clamp(17px, 4vw, 32px);
  border-radius: 22px;
  color: white;
}
.intro span,
.intro p {
  color: #c9dfff;
  font-size: 13px;
}
.intro h1 {
  color: white;
  font-size: clamp(21px, 5vw, 32px);
  margin: 12px 0;
  white-space: normal;
  line-height: 1.2;
}
.meter {
  display: grid;
  grid-template-columns: 53px 1fr 75px;
  align-items: center;
  text-align: right;
  gap: 8px;
  margin: 9px 0;
  font-size: 13px;
}
.meter b {
  text-align: left;
}
.meter div,
.meter i {
  display: block;
  height: 8px;
  border-radius: 8px;
  background: #ffffff20;
}
.meter i {
  background: #8cc4ff;
}
.meter:last-of-type i {
  background: #59e8c3;
}
.guide a {
  text-decoration: none;
}
.intro a {
  display: inline-block;
  margin-top: 10px;
  padding: 11px 14px;
  border-radius: 12px;
  background: white;
  color: #163977;
  font-weight: bold;
}
.choices {
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  gap: 10px;
  margin: 13px 0;
}
.choices a {
  padding: 15px;
  border-radius: 17px;
  background: var(--paper);
  color: var(--fg);
  display: grid;
  align-content: start;
  gap: 6px;
  border: 1px solid var(--line);
}
.choices a:hover {
  border-color: var(--accent);
}
.choices svg {
  color: var(--accent);
}
.choices strong {
  font-size: 16px;
}
.choices span,
.guide > p {
  font-size: 12px;
  color: var(--muted);
  line-height: 1.5;
}
@media (min-width: 650px) {
  .choices {
    grid-template-columns: repeat(3, 1fr);
  }
}
</style>
