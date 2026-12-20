<script setup lang="ts">
import { tr, language, changeLanguage, eventText } from './language'
import { computed, ref, watch, onUnmounted } from 'vue'
import {
  demo,
  api,
  stamp,
  val,
  median,
  pathNames,
  modeNames,
  type Device,
  type Route,
  type Speed,
} from './client'
const p = defineProps<{ nodes: Device[]; speeds: Speed[] }>()
type Row = {
  Node: string
  N: number
  Failed: number
  Median: number | null
  P95: number | null
  Trend: (number | null)[]
}
const keys = computed(() => Array.from(new Set(p.nodes.flatMap((n) => Object.keys(n.Probes ?? {})))))
const metric = ref(keys.value.find((k) => !k.includes('本机')) ?? keys.value[0] ?? 'cpu'),
  days = ref(demo ? 7 : 1),
  peak = ref(demo),
  rows = ref<Row[]>([]),
  err = ref('')
const colors = ['#287aff', '#00a884', '#ef872e', '#a270f5', '#d75274', '#8998aa']
const paths = ref<Record<string, string>>({})
let seq = 0
async function load() {
  const id = ++seq
  err.value = ''
  try {
    const q = new URLSearchParams({
      metric: metric.value,
      days: String(days.value),
      peak: peak.value ? '1' : '0',
    })
    const results = await api<Row[]>('/api/compare?' + q)
    if (id === seq) rows.value = results
  } catch {
    if (id === seq) err.value = tr('对比数据读取失败')
  }
}
watch(
  [metric, days, peak],
  () => {
    rows.value = []
    void load()
  },
  { immediate: true },
)
const tick = window.setInterval(() => {
  if (!document.hidden) void load()
}, 60000)
onUnmounted(() => clearInterval(tick))
for (const n of p.nodes) {
  api<Route[]>('/api/routes?node=' + encodeURIComponent(n.Name))
    .then((list) => {
      paths.value[n.Name] = list
        .filter((x, i) => list.findIndex((r) => r.Label === x.Label) === i)
        .map((x) => x.Label + ' ' + eventText(x.Path))
        .join(' · ')
    })
    .catch(() => {})
}
const sameTarget = computed(() => {
  if (!metric.value.includes('/')) return true
  const ids = rows.value
    .filter((r) => r.N)
    .map((r) => p.nodes.find((n) => n.Name === r.Node)?.Info?.Targets?.[metric.value])
  return ids.length > 1 && ids.every((id) => !!id && id === ids[0])
})
const sorted = computed(() => {
  const target = days.value * (peak.value ? 180 : 1440) * 0.8
  return rows.value
    .map((r, i) => ({
      ...r,
      tone: colors[i % 6],
      qualified: sameTarget.value && r.N >= target && r.N - r.Failed >= 30,
    }))
    .sort(
      (a, b) =>
        Number(b.qualified) - Number(a.qualified) ||
        (a.qualified && b.qualified ? (a.P95 ?? Infinity) - (b.P95 ?? Infinity) : 0),
    )
})
const maxVal = computed(() => Math.max(0.1, ...rows.value.flatMap((r) => r.Trend.map((x) => x ?? 0))))
const unit = computed(() => (metric.value.includes('/') ? 'ms' : '%'))
function line(r: Row) {
  let d = '',
    on = false
  r.Trend.forEach((v, i) => {
    if (v == null) {
      on = false
      return
    }
    d +=
      (on ? 'L' : 'M') +
      (2 + (296 * i) / 47).toFixed(1) +
      ' ' +
      (107 - (100 * v) / maxVal.value).toFixed(1) +
      (on ? ' ' : 'h.1 ')
    on = true
  })
  return d
}
const available = computed(() =>
  p.speeds.filter(
    (s) =>
      s.At > Date.now() / 1000 - days.value * 86400 &&
      (!peak.value || ((s.At / 3600 + 8) % 24 >= 20 && (s.At / 3600 + 8) % 24 < 23)),
  ),
)
const groups = computed(() => Array.from(new Set(available.value.map((s) => s.Batch))))
const batch = ref('')
watch(
  groups,
  (gs) => {
    if (!gs.includes(batch.value)) batch.value = gs[0] ?? ''
  },
  { immediate: true },
)
const pair = computed(() => available.value.filter((s) => s.Batch === batch.value))
const sampled = computed(() => {
  const first = pair.value[0]
  if (!first) return []
  return p.nodes.map((n) => {
    const matches = available.value.filter(
      (s) =>
        s.Node === n.Name &&
        s.Network === first.Network &&
        s.Mode === first.Mode &&
        s.Path === first.Path,
    )
    const rates = matches.flatMap((v) => (v.Down == null ? [] : [v.Down]))
    return { id: n.Name, n: rates.length, rate: median(rates) }
  })
})
function describe(id: string) {
  const s = available.value.find((s) => s.Batch === id)
  return s ? stamp(s.At) + ' · ' + s.Network + ' · ' + modeNames[s.Mode] + ' · ' + pathNames[s.Path] : ''
}
</script>
<template>
  <section class="compare">
    <div class="row">
      <h2>{{ tr('多机对比') }}</h2>
      <label class="inline"><input type="checkbox" v-model="peak" />{{ tr('晚高峰') }}</label>
    </div>
    <p v-if="demo" style="color: var(--fg); line-height: 1.55">
      {{
        language === 'zh'
          ? '切换晚高峰看排名变化，选 30 天看谁样本不足。数据均为模拟。'
          : 'Toggle peak hours to compare ranks. Try 30 days to spot missing data. Simulated results.'
      }}
    </p>
    <nav class="tabs three">
      <button v-for="d in [1, 7, 30]" :key="d" :class="{ chosen: days === d }" @click="days = d">
        {{ d === 1 ? tr('24 小时') : d + tr(' 天') }}
      </button>
    </nav>
    <div class="row smallrow">
      <select v-model="metric" :aria-label="tr('对比指标')">
        <option v-for="k in keys" :key="k" :value="k">
          {{ k.split('/')[1] }} · {{ k.split('/')[0].toUpperCase() }}
        </option>
        <option value="cpu">CPU</option>
        <option value="mem">{{ tr('内存') }}</option>
        <option value="disk">{{ tr('存储') }}</option></select
      ><small>{{ peak ? tr('北京时间 20–23 时') : tr('全时段') }}</small>
    </div>
    <p v-if="err">{{ err }}</p>
    <p v-else-if="rows.length && !sameTarget" class="bad">
      {{ tr('缺少相同目标的多机数据，暂不排名。') }}
    </p>
    <div class="overlay" v-if="sorted.some((r) => r.N > r.Failed)">
      <small>{{ tr('峰值格均值 ') }}{{ val(maxVal) }} {{ unit }}</small>
      <svg viewBox="0 0 300 110" preserveAspectRatio="none" role="img" :aria-label="tr('多机趋势叠加')">
        <path
          d="M0 7H300M0 57H300M0 107H300"
          stroke="currentColor"
          opacity=".18"
          stroke-dasharray="3 4"
        />
        <path
          v-for="r in sorted"
          :key="r.Node"
          :d="line(r)"
          :stroke="r.tone"
          fill="none"
          stroke-width="2"
          stroke-linecap="round"
          vector-effect="non-scaling-stroke"
        />
      </svg>
      <div class="row">
        <small>{{ days }}{{ tr(' 天前') }}</small
        ><small>{{ tr('现在') }}</small>
      </div>
    </div>
    <div class="comprow subhead">
      <span>{{ tr('节点') }}</span><span>{{ tr('中位数') }}</span
      ><span>P95</span><span>{{ tr('失败率') }}</span>
    </div>
    <div class="comprow" v-for="r in sorted" :key="r.Node">
      <span
        ><svg width="9" height="9"><circle cx="4.5" cy="4.5" r="4" :fill="r.tone" /></svg> {{ r.Node
        }}<small>{{ r.N }}{{ tr(' 次') }}{{ r.qualified ? '' : tr(' · 不排名') }}</small></span
      >
      <b>{{ val(r.Median) }}</b><b>{{ val(r.P95) }}</b
      ><b>{{ r.N && metric.includes('/') ? val((100 * r.Failed) / r.N, 2) + '%' : '—' }}</b>
    </div>
    <p>
      {{ tr('单位 ') }}{{ unit
      }}{{
        tr(
          '。按 P95 从低到高排列，覆盖不足 80% 或有效样本不足 30 次不排名。同名目标仅在当前配置地址一致时排名，换目标请改名。晚高峰只纳入北京时间 20:00 至 23:00 前的样本。',
        )
      }}
    </p>
  </section>
  <section>
    <h2>{{ tr('本地测速对比') }}</h2>
    <p v-if="!groups.length">{{ tr('当前时段暂无记录。可在测速页选择全部可测节点。') }}</p>
    <template v-else>
      <select :aria-label="tr('测速批次')" v-model="batch" class="wide">
        <option v-for="g in groups" :value="g" :key="g">{{ describe(g) }}</option>
      </select>
      <div class="comprow subhead">
        <span>{{ tr('本轮节点') }}</span><span>{{ tr('响应 ms') }}</span
        ><span>{{ tr('下载') }}</span
        ><span>{{ tr('上传') }}</span>
      </div>
      <div class="comprow" v-for="s in pair" :key="s.Node">
        <b>{{ s.Node }}</b><span>{{ val(s.Latency) }}</span
        ><span>{{ val(s.Down) }}</span
        ><span>{{ val(s.Up) }}</span>
      </div>
      <p>
        {{ tr('速度单位 Mbps。同一轮从同一浏览器依次发起，网络与路径由使用者标注。')
        }}{{ pair.length < 2 ? tr('本轮仅一台，无法横向比较。') : '' }}
      </p>
      <h3>{{ tr('同网络标签、模式与路径的下载中位数') }}</h3>
      <div v-for="s in sampled" :key="s.id" class="row smallrow">
        {{ s.id }}<small>{{ s.n }}{{ tr(' 次 · ') }}{{ val(s.rate) }} Mbps</small>
      </div>
    </template>
  </section>
  <section>
    <h2>{{ tr('回程与费用') }}</h2>
    <div v-for="n in nodes" :key="n.Name" class="record">
      <div class="row">
        <b>{{ n.Name }}</b><small>{{ n.Price || tr('费用未设置') }}</small>
      </div>
      <p>{{ paths[n.Name] || tr('暂无回程记录') }}</p>
    </div>
  </section>
</template>
