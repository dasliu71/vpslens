<script setup lang="ts">
import { isBackup, size, orderNet, latency, estimate } from "./fleet-ui"
import { tr, language, changeLanguage, eventText } from './language'
import { computed, ref, watch, onUnmounted } from 'vue'
import {
  demo,
  api,
  stamp,
  val,
  median,
  type Device,
  type Route,

} from './client'
const p = defineProps<{ nodes: Device[] }>()
type Row = {
  Node: string
  N: number
  Failed: number
  Median: number | null
  P95: number | null
  Planned?: number
  Paired?: number
  PairedMedian?: number | null
  PairedP95?: number | null
  Trend: (number | null)[]
}
const keys = computed(() => Array.from(new Set(p.nodes.flatMap((n) => Object.keys(n.Probes ?? {})))).sort((a,b)=>orderNet(a)-orderNet(b)))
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
  if (!document.hidden) {void load();void refreshRoutes()}
}, 60000)
onUnmounted(() => clearInterval(tick))
const traces=ref<Record<string,Route[]>>({})
async function refreshRoutes(){
 for(const n of p.nodes){
  try{
   const list=await api<Route[]>('/api/routes?node='+encodeURIComponent(n.Name)) || []
   traces.value[n.Name]=list
   paths.value[n.Name]=list.filter((x,i)=>list.findIndex(y=>y.Label===x.Label)===i)
    .sort((a,b)=>orderNet(a.Label)-orderNet(b.Label))
    .map(x=>x.Label+' '+eventText(x.Path)).join(' · ')
  }catch{delete traces.value[n.Name];delete paths.value[n.Name]}
 }
}
watch(()=>p.nodes.map(n=>n.Name).join('|'),refreshRoutes,{immediate:true})
const pair=computed(()=>[...p.nodes].sort((a,b)=>a.Name.localeCompare(b.Name,'zh-CN')))
const matches=computed(()=>keys.value.filter(k=>k.startsWith('tcp/')&&orderNet(k)<3).map(k=>{
 const nodes=pair.value
 const label=k.split('/')[1]
 const values=nodes.map(n=>n.Online&&n.Checked&&n.At-n.Checked<=90?n.Probes?.[k]:undefined)
 const targetIDs=nodes.map(n=>n.Info?.Targets?.[k])
 const checks=nodes.map(n=>n.Checked)
 const comparable=nodes.length>=2 && targetIDs.every(id=>!!id && id===targetIDs[0]) &&
   Math.max(...checks)-Math.min(...checks)<=60 && values.every(v=>v!=null)
 const numeric=values.map(v=>v==null?Infinity:Number(v.toFixed(1)))
 const best=Math.min(...numeric)
 const winner=comparable && numeric.filter(v=>v===best).length===1 ? numeric.indexOf(best) : -1
 const diff=comparable&&numeric.length===2?(Math.round(numeric[1]*10)-Math.round(numeric[0]*10))/10:null
 return {k,label,values,diff,winner}
}))
const tt=(cn:string,en:string)=>language==='zh'?cn:en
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
      qualified: sameTarget.value && r.N >= target && r.N - r.Failed >= 30 && (!metric.value.includes('/') || demo || ((r.Paired??0)>=target && (r.Paired??0)>=30)),
      rankP95: !demo && metric.value.includes('/') ? r.PairedP95 : r.P95,
    }))
    .sort(
      (a, b) =>
        Number(b.qualified) - Number(a.qualified) ||
        (a.qualified && b.qualified ? (a.rankP95 ?? Infinity) - (b.rankP95 ?? Infinity) : 0),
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
</script>
<template>
  <section v-if="pair.length>=2 && pair.length<=3 && matches.length" class="duel" :class="{'trio':pair.length===3}">
    <div class="row"><h2>{{tt('三网实时对比','Live latency')}}</h2><small>TCP · ms</small></div>
    <div class="duelrow headings"><span>{{tt('目标','Target')}}</span><b v-for="n in pair" :key="n.Name">{{n.Name}}</b><span v-if="pair.length===2">{{tt('相差','Gap')}}</span></div>
    <button class="duelrow" v-for="it in matches" :key="it.k" @click="metric=it.k" :aria-pressed="metric===it.k">
      <span>{{it.label}}</span>
      <span v-for="(n,i) in pair" :key="n.Name" :class="{bad:it.values[i]===null}">
        <b :class="{winner:it.winner===i}">{{!n.Online?tt('离线','Offline'):it.values[i]===undefined?tt('未采样','No data'):it.values[i]===null?tt('失败','Failed'):val(it.values[i])}}</b>
        <small>{{estimate(traces[n.Name]?.find(r=>r.Label===it.label))}}</small>
      </span>
      <span v-if="pair.length===2">{{it.diff==null?'—':val(Math.abs(it.diff))}}</span>
    </button>
    <small>{{tt('仅在同目标、60 秒内有效样本中标记唯一最低延迟。≈ 为终点未确认；点行查看趋势。','Highlights the unique lowest latency for matching targets and valid samples within 60 seconds. ≈ means unconfirmed. Select a row for trends.')}}</small>
  </section>
  <section class="compare">
    <div class="row">
      <h2>{{tt('历史趋势','History')}}</h2>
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
        }}<small>{{ r.N }}{{ tr(' 次') }}<template v-if="!demo && metric.includes('/')"> · {{tt('共同成功','Paired success')}} {{r.Paired??0}}/{{r.Planned??0}}</template>{{ r.qualified ? '' : tr(' · 不排名') }}</small></span
      >
      <b>{{ val(r.Median) }}</b><b>{{ val(r.P95) }}</b
      ><b>{{ r.N && metric.includes('/') ? val((100 * r.Failed) / r.N, 2) + '%' : '—' }}</b>
    </div>
    <p>
      <template v-if="!demo && metric.includes('/')">{{tt('排名仅使用共同成功分钟；未排名行展示单机统计。覆盖率分母为完整计划窗口。','Ranking uses common successful minutes; unranked rows show independent statistics. Coverage denominator is the full planned window.')}}</template> {{ tr('单位 ') }}{{ unit
      }}{{
        tr(
          '。按 P95 从低到高排列，覆盖不足 80% 或有效样本不足 30 次不排名。同名目标仅在当前配置地址一致时排名，换目标请改名。晚高峰只纳入北京时间 20:00 至 23:00 前的样本。',
        )
      }}
    </p>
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

<style scoped>
.trio .duelrow{grid-template-columns:minmax(56px,.9fr) repeat(3,minmax(0,1fr));gap:5px;text-align:center}
.trio .duelrow>:last-child{text-align:center}
.trio .headings b{overflow-wrap:anywhere;line-height:1.2}
.trio button.duelrow{min-height:48px}
.trio .duelrow small{line-height:1.2;overflow-wrap:anywhere}
@media(max-width:390px){.trio{padding:12px}.trio .duelrow{gap:3px}.trio .headings{font-size:11px}.trio .duelrow small{font-size:10px}}
</style>
