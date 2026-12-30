<script setup lang="ts">
import { isBackup, size, orderNet, latency, estimate } from "./fleet-ui"
import { tr, language, changeLanguage, eventText } from './language'
import { computed, ref, onMounted, onUnmounted, watch } from 'vue'
import Spark from './Spark.vue'
import { demo, api, stamp, val, type Device } from './client'
import Routes from './Routes.vue'
import Health from './Health.vue'
import FullHealthCard from './FullHealthCard.vue'
import Compare from './Compare.vue'
import Guide from './DemoHome.vue'
import Fleet from './Fleet.vue'
import QualityWorkbench from './QualityWorkbench.vue'
const DemoHome = __DEMO__ ? Guide : undefined
const fullHealthShowing = ref(false)
type Incident = { Node: string; Label: string; Start: number; Stop: number }
const initializing = ref(true),
  locked = ref(false),
  secret = ref(''),
  remember = ref(true),
  authError = ref(''),
  signing = ref(false)
const page = ref('single'),
  events = ref<Incident[]>([])
const active = computed(() =>
  events.value.filter((e) => !e.Stop && (page.value !== 'single' || e.Node === name.value)),
)
function lock() {
  locked.value = true
  if (!demo) sessionStorage.removeItem('vpslens.healthNode')
  dialog.value?.close()
  nodes.value = []
  name.value = ''
  overview.value = undefined
  events.value = []
  page.value = 'single'
  secret.value = ''
}
async function login() {
  signing.value = true
  authError.value = ''
  try {
    await api('/api/login', { Key: secret.value.trim(), Remember: remember.value })
    secret.value = ''
    locked.value = false
    await live()
  } catch (e) {
    authError.value = e instanceof Error ? e.message : tr('登录失败')
  } finally {
    signing.value = false
  }
}
async function logout() {
  try {
    await api('/api/logout', {})
    lock()
  } catch {
    authError.value = tr('退出失败，请检查网络')
  }
}
async function refreshExtra() {
  if (locked.value || document.hidden || !name.value) return
  const id=name.value
 const [a,h]=await Promise.allSettled([api<Incident[]>('/api/events'),demo?Promise.resolve(undefined):api<NonNullable<typeof healthSummary.value>>('/api/health?summary=1&node='+encodeURIComponent(id))])
  if (!locked.value) {
    if (a.status === 'fulfilled') events.value = a.value
    if(id===name.value) healthSummary.value=h.status==='fulfilled'?h.value:undefined
  }
}
const scrollHost=ref<HTMLElement>()
function pageScroll(y:number){
 window.scrollTo(0,scrollHost.value?.classList.contains('splitnav')?0:y)
 scrollHost.value?.scrollTo(0,y)
}
function choose(id: string) {
  if (demo && location.hash !== '#single') location.hash = 'single'
  if (name.value === id) void home()
  name.value = id
  page.value = 'single'
  pageScroll(0)
}
const healthScroll = ref(0)
const healthSummary=ref<{State:string;Started:number;Ended:number;Configured:number;Done:number;Failed:number;Unconfirmed:number;Unexecuted:number}>()
const healthOrigin=ref('single')
const remoteHealth=computed(()=>!demo && current.value?.FullMode==='remote')
const hubHealth=computed(()=>demo || current.value?.FullMode==='hub')
function fleetHealth(id:string){
  healthOrigin.value='fleet'
  healthScroll.value=scrollHost.value?.scrollTop||0
  name.value=id
  goto('health')
}
function openHealth() { healthOrigin.value='single'; healthScroll.value=scrollHost.value?.scrollTop||window.scrollY; goto('health') }
function backHealth() { goto(healthOrigin.value); requestAnimationFrame(()=>pageScroll(healthScroll.value)) }
const level = ref(0)
function scene() {
  const hash = location.hash.slice(1)
  page.value = ['single', 'fleet', 'compare', 'routes', 'traffic', 'health', 'quality'].includes(hash)
    ? hash
    : 'guide'
  level.value = 0
  dialog.value?.close()
  pageScroll(0)
}
function goto(p: string) {
  if (demo && location.hash !== '#' + p) {
    location.hash = p
    return
  }
  page.value = p
  pageScroll(0)
  void refreshExtra()
}
const navItems = { fleet: tr('总览'), compare: tr('对比'), settings: tr('设置') }
const decor: Record<string, string> = {
  settings: tr('显示设置'),
  usage: tr('流量详情'),
  info: tr('服务器信息'),
  events: tr('事件记录'),
}

type Mini = {
  Values: (number | null)[]
  Failures: number[]
  Attempts: number
  Failed: number
  Streak: number
}
import type { Usage } from './usage'
import { t } from './measure'
type Overview = { From: number; To: number; Step: number; Series: Record<string, Mini>; Usage: Usage }
type ProbeStats = {
  Attempts: number
  Failed: number
  Mean: Value
  Minimum: Value
  Maximum: Value
  Jitter: Value
}
type Value = number | null | undefined
type MapV = Record<string, Value>
type NodeInfo = Device
type Stats = { N: number; Attempts: number; P95: Value; P50: Value; P99: Value }
type Point = { T: number; V: Value }
type HistoryData = {
  Probe: ProbeStats | null
  From: number
  To: number
  Step: number
  Points: Point[]
  Week: Stats
  Month: Stats
  Traffic: MapV
}
const metrics: Record<string, string> = {
  cpu: 'CPU',
  mem: tr('内存'),
  disk: tr('存储'),
  tx: tr('上传'),
  rx: tr('下载'),
}
const ranges: Record<string, string> = {
  '1h': tr('1 小时'),
  '24h': tr('24 小时'),
  '7d': tr('7 天'),
  '30d': tr('30 天'),
  '1y': tr('1 年'),
}
const nodes = ref<NodeInfo[]>([]),
  name = ref(''),
  key = ref(''),
  range = ref('24h')
watch([page,name],()=>{
 if(demo)return
 if(page.value==='health'&&name.value)sessionStorage.setItem('vpslens.healthNode',name.value)
 else sessionStorage.removeItem('vpslens.healthNode')
})
watch(name,()=>{healthSummary.value=undefined;void refreshExtra()})
const current = computed(() => nodes.value.find((n) => n.Name === name.value))
const hist = ref<HistoryData>(),
  disconnected = ref(false),
  historyError = ref(false)
const isUp = computed(() => current.value?.Online && !disconnected.value)
const title = computed(() => metrics[key.value] ?? key.value.split('/')[1])
const probe = computed(() => key.value.includes('/'))
const rate = computed(() => ['tx', 'rx'].includes(key.value))
const pad = (n: number) => String(n).padStart(2, '0')
function when(t: number, axis = false) {
  if (!t) return tr('等待采集')
  const d = new Date(t * 1000),
    hm = pad(d.getHours()) + ':' + pad(d.getMinutes())
  if (!axis) return hm + ':' + pad(d.getSeconds())
  return ['1h', '24h'].includes(range.value) ? hm : d.getMonth() + 1 + '/' + d.getDate()
}
function bytes(v: Value, speed = false) {
  if (v == null) return '—'
  let i = 0
  while (v >= 1024 && i < 4) {
    v /= 1024
    i++
  }
  return (
    v.toFixed(v >= 100 || i === 0 ? 0 : 1) + ' ' + ['B', 'KB', 'MB', 'GB', 'TB'][i] + (speed ? '/s' : '')
  )
}
function show(v: Value, k = key.value) {
  if (v == null) return '—'
  if (k === 'rx' || k === 'tx') return bytes(v, true)
  if (k.includes('/')) return v.toFixed(v < 1 ? 2 : 1) + ' ms'
  return Number(v.toFixed(2)) + '%'
}
let seq = 0,
  busy = false
const json = api
async function live() {
  if (locked.value || busy || document.hidden) return
  busy = true
  try {
    nodes.value = (await json<NodeInfo[]>('/api/live'))
    disconnected.value = false
    if (!current.value) {
      const resume=demo ? null : sessionStorage.getItem('vpslens.healthNode')
      const restored=nodes.value.find(x=>x.Name===resume)
      name.value = restored?.Name ?? nodes.value[0]?.Name ?? ''
      if (demo) scene()
      else page.value = restored ? 'health' : nodes.value.length > 1 ? 'fleet' : 'single'
      void refreshExtra()
    }
  } catch {
    disconnected.value = true
  } finally {
    busy = false
    initializing.value = false
  }
}
async function load(clear = false) {
  if (!key.value || !name.value || document.hidden) return
  const id = ++seq
  if (clear) {
    hist.value = undefined
    historyError.value = false
  }
  try {
    const data = await json<HistoryData>(
      '/api/history?' + new URLSearchParams({ node: name.value, metric: key.value, range: range.value }),
    )
    if (id === seq) {
      hist.value = data
      historyError.value = false
    }
  } catch {
    if (id === seq) {
      hist.value = undefined
      historyError.value = true
    }
  }
}

const overview = ref<Overview>(),
  overviewError = ref(false),
  dialog = ref<HTMLDialogElement>()
const mode = ref(''),
  theme = ref('auto')
let homeSeq = 0
const series = computed(() => overview.value?.Series ?? {})
const u = computed(() => {
  const raw = current.value?.Usage ?? overview.value?.Usage
  const data=raw
  if (!demo || page.value !== 'traffic' || !data) return data
  const used = [375, 825, 1075][level.value] * 1e9
  return { ...data, Used: used, Upload: used * 0.72, Download: used * 0.28, Forecast: (used * 30) / 16 }
})
const partial = computed(
  () => u.value && (u.value.Calibration ? u.value.Gap : u.value.Minutes < u.value.Expected),
)
const amount = ref<string | number>(''),
  note = ref(''),
  saving = ref(false)
async function calibrate(clear = false) {
  if (saving.value || !u.value || demo) return
  // Vue may coerce an input[type=number] model to a number, including zero.
  const raw = String(amount.value).trim()
  const gb = Number(raw)
  if (!clear && (!raw || !Number.isFinite(gb) || gb < 0 || gb > 1e9)) {
    note.value = t('请输入非负 GB 数值', 'Enter a non-negative GB value')
    return
  }
  saving.value = true
  const id = name.value
  try {
    await api('/api/calibrate?node=' + encodeURIComponent(id), {
      From: u.value.From,
      ...(clear ? { Clear: true } : { GB: gb }),
    })
    if (id !== name.value) return
    amount.value = ''
    note.value = clear
      ? t('已清除校准值', 'Calibration removed')
      : t('已校准，后续用量为估算', 'Saved. Subsequent totals are estimates.')
    await Promise.all([live(), home()])
  } catch {
    note.value = t(
      '校准失败，请检查网卡、账期与在线状态',
      'Check the interface, billing period and online status.',
    )
  } finally {
    saving.value = false
  }
}
function failure(k: string) {
  const a = series.value[k]
  return a?.Attempts ? Number(((100 * a.Failed) / a.Attempts).toFixed(2)) + '%' : '—'
}
function peakLabel(k:string){
 const data=(series.value[k]?.Values??[]).filter((v):v is number=>v!=null).sort((a,b)=>a-b)
 const hi=data[data.length-1]
 return data.length>=3 && hi>300 && hi>data[Math.floor(data.length/2)]*1.5 ? t('峰值 ','Peak ')+Math.round(hi)+' ms':''
}
function isPort(k: string) {
  return k.startsWith('tcp/') && /本机|本地|local|port|端口|443/i.test(k)
}
const flag = computed(() =>
  /^[A-Z]{2}$/.test(current.value?.Country ?? '')
    ? Array.from(current.value!.Country!)
        .map((c) => String.fromCodePoint(127397 + c.charCodeAt(0)))
        .join('')
    : '',
)

const pct = computed(() =>
  u.value?.Limit && u.value.Used != null ? (u.value.Used / u.value.Limit) * 100 : null,
)
const risk = computed(
  () => u.value?.Limit && u.value.Forecast != null && u.value.Forecast > u.value.Limit,
)
const overdue = computed(() => u.value?.ExpiryDays)
const expiry = computed(() =>
  overdue.value == null
    ? ''
    : overdue.value === 0
      ? tr('今天到期')
      : overdue.value < 0
        ? tr('已到期')
        : tr('到期还剩 ') + overdue.value + tr(' 天'),
)
const duration = computed(() => {
  const t = current.value?.Uptime
  if (!t || !isUp.value) return ''
  return t >= 86400
    ? Math.floor(t / 86400) + tr(' 天 ') + Math.floor((t % 86400) / 3600) + tr(' 小时')
    : t >= 3600
      ? Math.floor(t / 3600) + tr(' 小时 ') + Math.floor((t % 3600) / 60) + tr(' 分钟')
      : t >= 60
        ? Math.floor(t / 60) + tr(' 分钟')
        : tr('不足 1 分钟')
})
const fresh = computed(
  () => isUp.value && current.value?.Checked && current.value.At - current.value.Checked <= 90,
)
const probes = computed(() =>
  Object.keys(current.value?.Probes ?? {}).sort((a, b) => {
    const order = (x: string) =>
      x.includes('本机')
        ? 9
        : x.includes('电信')
          ? 1
          : x.includes('联通')
            ? 2
            : x.includes('移动')
              ? 3
              : 4
    return order(a) - order(b) || a.localeCompare(b, 'zh-CN')
  }),
)
const warning = computed(() => {
  if (disconnected.value) return tr('面板连接中断，正在重试')
  if (current.value?.At && !isUp.value) return tr('采集已中断，实时数据已过期')
  if (probes.value.length && !fresh.value) return tr('探测数据已过期，等待下次检测')
  const failed = probes.value.filter(
    (k) => fresh.value && current.value?.Probes?.[k] == null && (series.value[k]?.Streak ?? 0) >= 3,
  )
  if (failed.length)
    return failed
      .map(
        (k) =>
          k.split('/')[1] +
          tr('连续 ') +
          series.value[k].Streak +
          (k.startsWith('icmp/') ? tr(' 次未响应') : tr(' 次连接失败')),
      )
      .join(' · ')
  if ((pct.value ?? 0) >= 100) return tr('已采集流量达到或超过套餐额度')
  if (risk.value) return t('按近期用量估算，本月流量可能超额', 'Projected to exceed allowance')
  if (overviewError.value) return tr('历史数据读取失败，正在重试')
  return ''
})
function traffic(v: Value) {
  if (v == null) return '—'
  const unit = ['B', 'KB', 'MB', 'GB', 'TB', 'PB']
  let i = 0
  while (v >= 1000 && i < 5) {
    v /= 1000
    i++
  }
  return Number(v.toFixed(2)) + ' ' + unit[i]
}
function date(t: number) {
  const d = new Date((t + (u.value?.Offset ?? 480) * 60) * 1000)
  return d.getUTCMonth() + 1 + tr(' 月 ') + d.getUTCDate() + tr(' 日')
}
function currentValue(k: string) {
  if(isUp.value && (k==='mem'||k==='disk') && current.value?.Live?.[k]!=null) return val(current.value.Live[k],1)+'%'
  return show(isUp.value ? current.value?.Live?.[k] : null, k)
}
async function home() {
  if (!name.value || document.hidden) return
  const id = ++homeSeq
  try {
    const data = await json<Overview>('/api/overview?' + new URLSearchParams({ node: name.value }))
    if (id === homeSeq) {
      overview.value = data
      overviewError.value = false
    }
  } catch {
    if (id === homeSeq) {
      overview.value = undefined
      overviewError.value = true
    }
  }
}
function open(kind: string, k = '') {
  note.value = ''
  amount.value = ''
  mode.value = kind
  range.value = '24h'
  key.value = k
  dialog.value?.showModal()
}
function close() {
  mode.value = ''
  key.value = ''
  hist.value = undefined
  seq++
}
watch(name, () => {
  dialog.value?.close()
  close()
  overview.value = undefined
  homeSeq++
  void home()
})
watch(
  () => current.value?.Checked,
  (n, old) => {
    if (old !== undefined && n !== old) {
      void home()
      void load()
    }
  },
)
watch([key, range], () => load(true))
watch(theme, (t) => {
  document.documentElement.dataset.theme = t
  try {
    localStorage.setItem('vpslens.theme', t)
  } catch {}
})
let a: number, b: number
function wake() {
  void refreshExtra()
  void live()
  void home()
  void load()
}
onMounted(() => {
  if (demo) window.addEventListener('hashchange', scene)
  window.addEventListener('locked', lock)

  try {
    theme.value = localStorage.getItem('vpslens.theme') || 'auto'
  } catch {}
  void live()
  a = window.setInterval(live, 5000)
  b = window.setInterval(() => {
    void refreshExtra()
    if (!current.value?.Checked || !fresh.value || overviewError.value) {
      void home()
      void load()
    }
  }, 60000)
  document.addEventListener('visibilitychange', wake)
})
onUnmounted(() => {
  if (demo) window.removeEventListener('hashchange', scene)
  window.removeEventListener('locked', lock)
  clearInterval(a)
  clearInterval(b)
  document.removeEventListener('visibilitychange', wake)
})
const points = computed(() => hist.value?.Points.filter((p) => p.V != null) ?? [])
const top = computed(() => {
  const high = Math.max(0.01, ...points.value.map((p) => p.V!))
  return rate.value || probe.value ? high * 1.15 : Math.min(100, Math.ceil(high / 10) * 10)
})
const chart = computed(() => {
  const h = hist.value
  if (!h) return { path: '', dots: [] }
  let path = '',
    prev = 0
  const dots = points.value.map((p) => {
    const x = 2 + (296 * (p.T - h.From)) / (h.To - h.From),
      y = 108 - (104 * p.V!) / top.value
    path += (p.T - prev === h.Step ? 'L' : 'M') + x.toFixed(2) + ' ' + y.toFixed(2) + ' '
    prev = p.T
    return { x, y }
  })
  return { path, dots }
})
const summaries = computed(() => (hist.value ? [hist.value.Week, hist.value.Month] : []))
const detail = computed(() => hist.value?.Probe)
</script>
<template>
  <main v-if="initializing" class="access">{{ tr('正在连接 VPSLens…') }}</main>
  <main v-else-if="locked" class="access">
    <section>
      <img src="/icon.svg" width="46" height="46" alt="" />
      <button class="link lang" @click="changeLanguage">
        {{ language === 'en' ? '简体中文' : 'English' }}
      </button>
      <h1>VPSLens</h1>
      <p>{{ tr('登录后查看服务器和网络状态') }}</p>
      <form @submit.prevent="login">
        <label
          >{{ tr('登录密钥')
          }}<input
            type="password"
            v-model="secret"
            autocomplete="current-password"
            :placeholder="tr('输入本机生成的密钥')"
            required
        /></label>
        <label class="inline"
          ><input type="checkbox" v-model="remember" />{{ tr('记住此设备 30 天') }}</label
        >
        <p role="alert" v-if="authError" class="bad">{{ authError }}</p>
        <button class="primary" :disabled="signing">{{ signing ? tr('正在登录…') : tr('登录') }}</button>
      </form>
    </section>
  </main>
  <main v-else ref="scrollHost" :class="{ 'fleet-three':page==='fleet' && nodes.length===3, multi: nodes.length > 1, splitnav: nodes.length>1 && ['fleet','single','compare','health'].includes(page) }">
    <header>
      <div class="logo">
        <img src="/icon.svg" alt="" width="31" height="31" />VPSLens<small v-if="demo" class="demo">{{
          language === 'zh' ? '演示数据' : 'Demo'
        }}</small>
      </div>
      <small class="updated" v-if="page === 'single' && current"
        ><i :class="{ off: !isUp }"></i
        >{{ isUp ? when(current.At) + tr(' 更新') : tr('数据已过期') }}</small
      >
      <button class="eventsbtn" @click="open('events')" :aria-label="tr('事件记录')">
        {{ tr('事件') }}{{ active.length ? ' · ' + active.length : '' }}
      </button>
      <button :aria-label="tr('显示设置')" @click="open('settings')">
        <svg
          width="22"
          height="22"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="1.7"
          stroke-linecap="round"
        >
          <path d="M3 6h3m5 0h10M3 12h10m5 0h3M3 18h5m5 0h8" />
          <circle cx="8.5" cy="6" r="2.2" />
          <circle cx="15.5" cy="12" r="2.2" />
          <circle cx="10.5" cy="18" r="2.2" />
        </svg>
      </button>
    </header>
    <aside v-if="(page === 'single' && warning) || (page !== 'single' && disconnected)" role="status">
      {{ disconnected ? tr('面板连接中断，正在重试') : warning }}
    </aside>
    <button v-else-if="active.length" class="notice" @click="open('events')">
      {{ active[0].Node }} · {{ eventText(active[0].Label) }}
      {{ active.length > 1 ? tr('等 ') + active.length + tr(' 项') : '' }} ›
    </button>
    <a
      v-if="demo && page !== 'guide'"
      href="#guide"
      style="display: inline-block; color: var(--accent); padding: 11px 4px; text-decoration: none"
      >‹ {{ t('演示首页', 'All demos') }}</a
    >
    <DemoHome v-if="demo && page === 'guide'" />
    <template v-else-if="page === 'health'">
      <div class="row health-top"><button class="link" @click="backHealth">{{t('‹ 返回','‹ Back')}}</button><b>{{name}}</b></div>
      <FullHealthCard v-if="(hubHealth || remoteHealth) && !demo" :remote="remoteHealth" :key="name" :node-name="name" />
      <Health :key="name" :node="name" :nodes="nodes.map(n=>n.Name)" @back="backHealth" />
    </template>
    <Routes
      v-else-if="demo && page === 'routes'"
      :name="name"
      :enabled="false"
      :running="false"
      :count="3"
    />
    <template v-else-if="page === 'fleet'"><Fleet :nodes="nodes" @choose="choose" @health="fleetHealth" /><button class="link" @click="goto('quality')">{{t('网络质量 · 证据工作台 ›','Network quality · evidence ›')}}</button></template>
    <template v-else-if="page === 'quality'"><button class="back link" @click="goto(nodes.length>1?'fleet':'single')">{{t('‹ 返回','‹ Back')}}</button><QualityWorkbench /></template>
    <Compare v-else-if="page === 'compare'" :nodes="nodes" />
    <template v-else>
      <button v-if="nodes.length > 1 && page !== 'traffic'" class="back link" @click="goto('fleet')">
        {{ tr('‹ 全部服务器') }}
      </button>
      <section v-if="demo && page === 'traffic'">
        <h2>{{ t('流量预测', 'Traffic forecast') }}</h2>
        <nav class="tabs three">
          <button
            v-for="(label, i) in [t('正常', 'Normal'), t('预警', 'At risk'), t('超额', 'Over')]"
            :key="label"
            :class="{ chosen: i === level }"
            @click="level = i"
          >
            {{ label }}
          </button>
        </nav>
        <p v-if="u">
          {{ tr('预计周期用量 ') }} <b :class="{ bad: risk }">{{ traffic(u.Forecast) }}</b> /
          {{ traffic(u.Limit) }}
        </p>
        <p>
          {{
            t(
              '点下方流量条查看详情。预测基于网卡统计，账单以服务商为准。',
              'Tap the usage bar for details. Check your provider for billed usage.',
            )
          }}
        </p>
      </section>
      <div class="grid">
        <section class="live">
          <div class="row titlebar">
            <h1>
              <span v-if="flag" class="flag">{{ flag }}</span>
              <select v-if="nodes.length > 1" :aria-label="tr('切换服务器')" v-model="name">
                <option v-for="n in nodes" :key="n.Name">{{ n.Name }}</option>
              </select>
              <button v-else @click="open('info')">
                {{ [current?.Region, name].filter(Boolean).join(' ') || tr('等待连接') }}
              </button>
            </h1>
            <button v-if="nodes.length > 1 || current?.Role" @click="open('info')" class="pill" :class="{alternate:isBackup(current)}">
              {{ current?.Role || tr('主机信息 ›') }}
            </button>
          </div>
          <div class="meta" :class="{ bad: overdue != null && overdue <= 3 }">
            <span
              v-for="x in [
                current?.Region,
                current?.Price,
                current?.Bandwidth,
                expiry,
                expiry
                  ? current?.AutoRenew
                    ? t('按月顺延', 'Rolling date')
                    : t('手动续费', 'Manual renewal')
                  : '',
              ].filter(Boolean)"
              :key="x"
              >{{ x }}</span
            >
            <span v-if="!current?.Price && !expiry && duration">{{ tr('已运行 ') }}{{ duration }}</span>
          </div>
          <div class="flow">
            <button @click="open('usage')" class="wide">
              <div class="row amount61">
                <div>
                  <b>{{ tr('本月流量') }}</b> <strong>{{ traffic(u?.Used) }}</strong><small
                    v-if="u?.Limit"
                  >
                    / {{ traffic(u.Limit) }}</small
                  >
                </div>
                <span v-if="pct != null && !partial" :class="{ bad: pct >= 90 || risk }"
                  >{{ tr('剩余 ') }}<b>{{ Number(Math.max(0, 100 - pct).toFixed(2)) }}%</b> ›</span
                >
                <span class="blue" v-else>{{ t('详情', 'Details') }} ›</span>
              </div>
              <progress
                v-if="pct != null"
                :value="Math.min(100, pct)"
                max="100"
                :class="{ warn: risk || pct >= 90, critical: pct >= 100 }"
                :aria-label="tr('本月流量')"
              ></progress>
              <div class="row sources" v-if="u">
                <small :class="{gapnote:u.Gap}" v-if="u.Calibration"
                  >{{
                    u.Gap ? t('采集有缺口', 'Data gap') : t('校准估算', 'Estimate')
                  }}
                  <template v-if="!u.Gap">· {{ stamp(u.Calibration.At) }}</template></small
                >
                <small v-else>{{
                  partial ? t('仅已采集时段', 'Partial records') : t('网卡统计', 'Interface')
                }}</small>
                <small
                  ><template v-if="!partial && u.Limit && u.Used != null"
                    >{{ t('余 ', 'Left ') }}{{ traffic(Math.max(0, u.Limit - u.Used)) }} · </template
                  >{{ date(u.Until) }}{{ t('重置', ' reset') }} UTC{{
                    u.Offset === 0 ? '' : (u.Offset > 0 ? '+' : '') + String(u.Offset / 60)
                  }}</small
                >
              </div>
            </button>
          </div>
          <div class="metrics">
            <button
              v-for="(label, k) in metrics"
              :key="k"
              @click="open('history', String(k))"
              :aria-label="label + tr('历史')"
            >
              <span>{{ k === 'tx' ? '↑ ' : k === 'rx' ? '↓ ' : '' }}{{ label }}</span>
              <b
                >{{ currentValue(k).split(' ')[0]
                }}<em v-if="k === 'tx' || k === 'rx'">{{ currentValue(k).split(' ')[1] }}</em></b
              >
              <span class="gauge" v-if="k!=='tx' && k!=='rx'"><span :style="{width:Math.min(100,Math.max(0,isUp ? current?.Live?.[k]??0 : 0))+'%'}"></span></span>
            </button>
          </div>
        </section>
        <section class="network">
          <div class="row dashboard-card-head">
            <h2>
              <svg
                width="18"
                height="18"
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                stroke-width="2"
              >
                <path d="M2 12h5l3-9 4 18 3-9h5" />
              </svg>
              {{
                probes.some((k) => k.includes('电信')) &&
                probes.some((k) => k.includes('联通')) &&
                probes.some((k) => k.includes('移动'))
                  ? tr('三网延迟与服务')
                  : tr('网络与服务')
              }}
            </h2>
            <small>{{
              current?.Checked ? when(current.Checked) + tr(' 检测') : tr('每 60 秒检测')
            }}</small>
            <button class="link dashboard-card-action" v-if="probes.length" @click="open('history', probes[0])">
              {{ t('历史曲线', 'History') }} ›
            </button>
          </div>
          <div class="legend">
            <span>{{ tr('探测目标') }}</span><span>{{ tr('近 24 小时') }}</span
            ><span>{{ t('最新延迟', 'Latest') }}</span
            ><span>{{ t('失败率', 'Failed') }}</span>
          </div>
          <button class="probe" v-for="k in probes" :key="k" @click="open('history', k)">
            <span>{{ k.split('/')[1] }}</span>
            <small v-if="isPort(k)">TCP {{ t('连接', '') }}</small>
            <small v-else-if="series[k] && series[k].Attempts < 45"
              >{{ t('已采 ', '') }}{{ series[k].Attempts }}{{ t(' 次', ' checks') }}</small
            >
            <span v-else class="miniplot"><Spark :values="series[k]?.Values" :failures="series[k]?.Failures" /><small v-if="peakLabel(k)">{{peakLabel(k)}}</small></span>
            <b :class="[fresh && !isPort(k) ? latency(current?.Probes?.[k]) : '',{ bad: fresh && current?.Probes?.[k] == null }]"
              >{{
                !fresh
                  ? tr('已过期')
                  : current?.Probes?.[k] == null
                    ? k.startsWith('icmp/')
                      ? tr('未响应')
                      : tr('连接失败')
                    : show(current?.Probes?.[k], k)
              }} </b><span
              class="pill"
              :class="{
                abnormal: !fresh || current?.Probes?.[k] == null || series[k]?.Failed,
                muted: !series[k]?.Attempts,
              }"
              >{{
                isPort(k)
                  ? !fresh
                    ? '—'
                    : current?.Probes?.[k] == null
                      ? t('异常', 'Fail')
                      : t('正常', 'OK')
                  : failure(k)
              }}</span
            >
          </button>
          <p v-for="k in current?.Unavailable" :key="k" class="bad">
            {{ k }}{{ tr(' · 本机无权或无法发起检测，本次不计丢包') }}
          </p>
          <p v-if="!probes.length && !current?.Unavailable?.length">
            {{ tr('尚未启用探测。请在配置文件的 Targets 或 ICMP 中添加目标。') }}
          </p>
          <small v-if="probes.some((k) => series[k]?.Failed)" class="failure-note">{{
            tr('橙色标记表示该时段有探测失败')
          }}</small>
        </section>
        <Routes
          v-if="name"
          :name="name"
          :enabled="!!current?.CanTrace"
          :running="!!current?.Tracing"
          :count="current?.Info.TraceCount ?? 0"
        />
        <FullHealthCard v-if="name && (hubHealth || remoteHealth)" :remote="remoteHealth" :key="name" :node-name="name" @visible="fullHealthShowing = $event" />
        <section v-if="hubHealth" class="card check-link"><button class="link" @click="goto('quality')">{{t('网络质量 · 证据工作台 ›','Network quality · evidence ›')}}</button></section>
        <section v-if="!hubHealth || !fullHealthShowing || nodes.length>1" class="card check-link"><button class="link" @click="openHealth">{{ fullHealthShowing ? t('更多体检项目与专项报告 ›','More checks and reports ›') : t('网络体检 · 查看报告或选择项目 ›','Network health · reports and checks ›') }}</button>
        <p v-if="healthSummary?.State" role="status">{{ healthSummary.State==='running'?t('正在检测','Running')+' '+healthSummary.Done+'/'+healthSummary.Configured:stamp(healthSummary.Ended||healthSummary.Started) }}
        <template v-if="healthSummary.State!=='running'"> · {{t('失败','Failed')}} {{healthSummary.Failed}} · {{t('终点未确认','Unconfirmed')}} {{healthSummary.Unconfirmed}} · {{t('未测','Not run')}} {{healthSummary.Unexecuted}}</template></p></section></div>
    </template>
    <div class="bottom" v-if="nodes.length > 1 && page !== 'guide'">
      <button
        v-for="(v, k) in navItems"
        :key="k"
        :class="{ selected: page === k || (page === 'single' && k === 'fleet') }"
        @click="k === 'settings' ? open('settings') : goto(k)"
      >
        <svg aria-hidden="true" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
          <path v-if="k==='fleet'" d="M3 4h18v6H3zM3 14h18v6H3zM7 7h1M7 17h1"/>
          <path v-else-if="k==='compare'" d="M4 20V9m8 11V4m8 16v-8"/>
          <path v-else d="M3 7h5m4 0h9M3 17h10m4 0h4M8 5h4v4H8zM13 15h4v4h-4z"/>
        </svg>{{ v }}
      </button>
    </div>
    <footer v-if="demo" style="padding: 18px 0 90px">
      <a
        style="color: inherit"
        href="https://github.com/dasliu71/vpslens"
        target="_blank"
        rel="noreferrer noopener"
        >{{ language === 'zh' ? '查看 VPSLens 源码与安装说明' : 'VPSLens source and setup' }} ↗</a
      >
    </footer>
    <footer v-else>{{ tr('主机每 5 秒更新　·　已配置目标每分钟检测') }}</footer>
    <dialog ref="dialog" @close="close" :aria-label="tr('详情')">
      <div class="row sheet-head">
        <h2>{{ decor[mode] || title + tr('趋势') }}</h2>
        <button @click="dialog?.close()">{{ tr('完成') }}</button>
      </div>
      <div v-if="mode === 'events'">
        <p v-if="!events.length">{{ tr('暂无异常事件') }}</p>
        <div v-for="e in events" :key="e.Node + e.Label + e.Start" class="record">
          <b>{{ e.Node }} · {{ eventText(e.Label) }}</b>
          <p>
            {{ stamp(e.Start) }}　<span :class="{ bad: !e.Stop }">{{
              e.Stop ? (e.Stop === e.Start ? tr('已记录') : tr('恢复于 ') + stamp(e.Stop)) : tr('持续中')
            }}</span>
          </p>
        </div>
      </div>
      <div v-if="mode === 'info' && current" class="text">
        <p>{{ tr('已运行 ') }}{{ duration }}</p>
        <h3>{{ current.Name }}　{{ current.Region }}</h3>
        <p>{{ current.Info.CPU || tr('暂无处理器信息') }}</p>
        <div class="row">
          {{ tr('架构与核心 ') }}<b>{{ current.Info.Arch || '—' }} · {{ current.Info.Cores || '—' }}</b>
        </div>
        <div class="row">
          {{ tr('内存 ') }}<b>{{ bytes(current.Info.RAM || null) }}</b>
        </div>
        <div class="row">
          {{ tr('根分区 ') }}<b>{{ bytes(current.Info.Disk || null) }}</b>
        </div>
        <div class="row">
          {{ tr('套餐 ') }}<b>{{ current.Price || tr('未设置') }}</b>
        </div>
        <p>Linux {{ current.Info.Kernel }} · {{ current.Info.TraceCount }}{{ tr(' 个回程目标') }}</p>
      </div>
      <div v-if="mode === 'settings'" class="text">
        <button class="link lang" @click="changeLanguage">
          {{ language === 'en' ? '简体中文' : 'English' }}</button><label class="row"
          >{{ tr('外观')
          }}<select v-model="theme">
            <option value="auto">{{ tr('跟随系统') }}</option>
            <option value="light">{{ tr('浅色') }}</option>
            <option value="dark">{{ tr('深色') }}</option>
          </select></label
        >
        <p>
          {{
            tr(
              '主机状态每 5 秒刷新，网络每分钟检测一次。首页每 15 分钟显示一个均值，右侧是最新检测结果。',
            )
          }}
        </p>
        <p>{{ tr('目标、套餐、到期日由服务器本地配置管理。此页面只保存本机外观偏好。') }}</p>
        <div class="row">
          <small>VPSLens 6.6.0</small
          ><button class="link" v-if="!demo" @click="logout">{{ tr('退出登录') }}</button>
        </div>
        <p v-if="authError" class="bad">{{ authError }}</p>
      </div>
      <div v-if="mode === 'usage' && u" class="text">
        <p>
          {{ date(u.From) }}{{ tr(' 至 ') }}{{ date(u.Until) }}{{ tr(' 零时 · UTC')
          }}{{ u.Offset >= 0 ? '+' : '' }}{{ u.Offset / 60 }}
        </p>
        <div class="row">
          {{ u.Calibration ? t('校准后估算', 'Estimated usage') : tr('已记录流量 ')
          }}<b>{{ traffic(u.Used) }}</b>
        </div>
        <div class="row">
          {{ tr('统计口径 ')
          }}<b>{{
            u.Mode === 'tx' ? tr('仅上传') : u.Mode === 'rx' ? tr('仅下载') : tr('上传与下载合计')
          }}</b>
        </div>
        <div class="row">
          {{ tr('已记录分钟数 ') }}<b>{{ u.Minutes }} / {{ u.Expected }}</b>
        </div>
        <div class="row">
          {{ tr('套餐额度 ') }}<b>{{ u.Limit ? traffic(u.Limit) : tr('未设置') }}</b>
        </div>
        <div class="row" v-if="u.Forecast != null">
          {{ tr('预计周期用量 ') }}<b>{{ traffic(u.Forecast) }}</b>
        </div>
        <div class="row">
          {{ t('网卡累计', 'Interface total') }}
          <b>↑ {{ traffic(u.Upload) }}　↓ {{ traffic(u.Download) }}</b>
        </div>
        <div class="row" v-if="isUp">
          {{ t('实时速率', 'Live rate') }} <b>↑ {{ currentValue('tx') }}　↓ {{ currentValue('rx') }}</b>
        </div>
        <div v-if="u.Calibration" class="row">
          {{ t('服务商读数', 'Provider reading') }} <template v-if="!u.Gap">· {{ stamp(u.Calibration.At) }}</template>
          <b>{{ traffic(u.Calibration.Bytes) }}</b>
        </div>
        <form v-if="!demo && current?.Usage" class="cal" @submit.prevent="calibrate()">
          <h3>{{ t('校准本月流量', 'Calibrate this billing period') }}</h3>
          <p>
            {{
              t(
                '输入服务商当前已用总量。只叠加校准后新增的流量，重置日自动失效。',
                'Use the current provider total. Only new bytes are added. Expires on reset.',
              )
            }}
          </p>
          <div class="row">
            <input
              type="number"
              inputmode="decimal"
              step="any"
              min="0"
              max="1000000000"
              required
              v-model="amount"
              :placeholder="t('已用量 (GB)', 'Used GB')"
              :aria-label="t('已用量 (GB)', 'Used GB')"
            />
            <button class="primary" :disabled="saving || !isUp">{{ t('校准', 'Save') }}</button>
          </div>
          <button
            type="button"
            v-if="u.Calibration"
            class="link"
            :disabled="saving"
            @click="calibrate(true)"
          >
            {{ t('恢复网卡统计', 'Remove calibration') }}
          </button>
          <p role="status">{{ note }}</p>
        </form>
        <p>{{ tr('本机按网卡字节增量统计，1 GB = 10⁹ 字节。缺失时段不补零，实际结算以服务商为准。') }}</p>
        <p v-if="u.Limit">
          {{ tr('本周期已满 24 小时且采集覆盖率达到 98% 后，按最近最多 7 天的平均用量估算剩余时段。') }}
        </p>
      </div>
      <p v-if="mode === 'usage' && !u">{{ tr('暂无流量数据') }}</p>
      <template v-if="mode === 'history'">
        <div class="row">
          <small class="node">{{ name }}</small><small v-if="hist"
            >{{
              hist.Step < 3600
                ? hist.Step / 60 + tr(' 分钟')
                : hist.Step === 86400
                  ? tr('1 天')
                  : hist.Step / 3600 + tr(' 小时')
            }}{{ tr(' / 点') }}</small
          >
        </div>
        <nav :aria-label="tr('时间范围')">
          <button
            v-for="(v, k) in ranges"
            :key="k"
            @click="range = String(k)"
            :aria-pressed="range === k"
            :class="{ chosen: range === k }"
          >
            {{ v }}
          </button>
        </nav>
        <div class="plot" v-if="hist && points.length">
          <div class="axis">
            <span>{{ show(top) }}</span><span>{{ show(top / 2) }}</span
            ><span>0</span>
          </div>
          <svg
            viewBox="0 0 300 112"
            preserveAspectRatio="none"
            role="img"
            :aria-label="title + tr('历史曲线')"
          >
            <path d="M0 4H300 M0 56H300 M0 108H300" stroke="#dfe5ef" stroke-dasharray="3 3" fill="none" />
            <path
              :d="chart.path"
              stroke="#176bfb"
              stroke-width="2.2"
              fill="none"
              stroke-linejoin="round"
              vector-effect="non-scaling-stroke"
            />
            <circle
              v-for="(p, i) in chart.dots"
              :key="i"
              :cx="p.x"
              :cy="p.y"
              :r="chart.dots.length < 12 ? 2 : 0.85"
              fill="#176bfb"
            />
          </svg>
          <div class="times">
            <span>{{
              range === '24h' ? tr('昨天 ') + when(hist.To - 86400, true) : when(hist.From, true)
            }}</span><span>{{
              when(range === '24h' ? hist.To - 43200 : (hist.From + hist.To) / 2, true)
            }}</span
            ><span>{{ range === '24h' ? tr('今天 ') : '' }}{{ when(hist.To, true) }}</span>
          </div>
        </div>
        <div class="empty" v-else>
          <span>{{
            historyError
              ? tr('历史读取失败')
              : !hist
                ? tr('正在读取历史…')
                : probe
                  ? tr('此时段没有成功的探测')
                  : tr('此时段暂无样本')
          }}</span><button v-if="historyError" @click="load(true)">{{ tr('重新读取') }}</button
          ><small v-else-if="hist">{{ probe ? tr('失败次数计入下方统计') : tr('每分钟记录一次') }}</small>
        </div>
        <div class="split" v-if="hist">
          <div v-for="(s, i) in summaries" :key="i">
            <small>{{ i ? 30 : 7 }}{{ tr(' 天 P95') }}</small
            ><strong>{{ show(s.P95) }}</strong
            ><small>P50 {{ show(s.P50) }}</small
            ><small>P99 {{ show(s.P99) }}</small
            ><small
              >{{ tr('有效 ') }}{{ s.N.toLocaleString()
              }}{{ probe ? tr(' · 失败 ') + (s.Attempts - s.N).toLocaleString() : '' }}</small
            >
          </div>
        </div>
        <div class="text" v-if="detail">
          <div class="row">
            {{ tr('最新检测 ')
            }}<b>{{
              !fresh
                ? tr('已过期')
                : current?.Probes?.[key] == null
                  ? key.startsWith('icmp/')
                    ? tr('未响应')
                    : tr('连接失败')
                  : show(current?.Probes?.[key])
            }}</b>
          </div>
          <div class="row">
            {{ tr('平均延迟 ') }}<b>{{ show(detail.Mean) }}</b>
          </div>
          <div class="row">
            {{ tr('最低延迟 ') }}<b>{{ show(detail.Minimum) }}</b>
          </div>
          <div class="row">
            {{ tr('最高延迟 ') }}<b>{{ show(detail.Maximum) }}</b>
          </div>
          <div class="row">
            {{ tr('相邻分钟平均波动 ') }}<b>{{ show(detail.Jitter) }}</b>
          </div>
          <div class="row">
            {{ key.startsWith('icmp/') ? tr('ICMP 丢包率') : tr('TCP 连接失败率') }}
            <b>{{
              detail.Attempts ? ((100 * detail.Failed) / detail.Attempts).toFixed(2) + '%' : '—'
            }}</b>
          </div>
          <small
            >{{ tr('当前时段检测 ') }}{{ detail.Attempts }}{{ tr(' 次，失败 ') }}{{ detail.Failed
            }}{{ tr(' 次。未检测的时段不计入失败率。') }}</small
          >
        </div>
      </template>
    </dialog>
  </main>
</template>
