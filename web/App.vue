<script setup lang="ts">
import { tr, language, changeLanguage, eventText } from './language'
import { computed, ref, onMounted, onUnmounted, watch } from 'vue'
import Spark from './Spark.vue'
import { demo, api, stamp, val, pathNames, type Device, type Speed } from './client'
import Routes from './Routes.vue'
import SpeedPanel from './SpeedPanel.vue'
import Compare from './Compare.vue'
import Fleet from './Fleet.vue'
type Incident = { Node: string; Label: string; Start: number; Stop: number }
const initializing = ref(true),
  locked = ref(false),
  secret = ref(''),
  remember = ref(true),
  authError = ref(''),
  signing = ref(false)
const page = ref('single'),
  events = ref<Incident[]>([]),
  speeds = ref<Speed[]>([])
const latest = computed(() => speeds.value.find((s) => s.Node === name.value))
const active = computed(() =>
  events.value.filter((e) => !e.Stop && (page.value !== 'single' || e.Node === name.value)),
)
function lock() {
  locked.value = true
  dialog.value?.close()
  nodes.value = []
  name.value = ''
  overview.value = undefined
  events.value = []
  speeds.value = []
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
  const [a, b] = await Promise.allSettled([api<Incident[]>('/api/events'), api<Speed[]>('/api/speeds')])
  if (!locked.value) {
    if (a.status === 'fulfilled') events.value = a.value
    if (b.status === 'fulfilled') speeds.value = b.value
  }
}
function choose(id: string) {
  if (name.value === id) void home()
  name.value = id
  page.value = 'single'
  window.scrollTo(0, 0)
}
function goto(p: string) {
  page.value = p
  window.scrollTo(0, 0)
  void refreshExtra()
}
const navItems = { fleet: tr('总览'), speed: tr('测速'), compare: tr('对比'), settings: tr('设置') }
const decor: Record<string, string> = {
  settings: tr('显示设置'),
  usage: tr('流量详情'),
  info: tr('服务器信息'),
  events: tr('事件记录'),
  speed: tr('本地测速'),
}

type Mini = {
  Values: (number | null)[]
  Failures: number[]
  Attempts: number
  Failed: number
  Streak: number
}
type Usage = {
  From: number
  Until: number
  ResetDay: number
  Offset: number
  Mode: string
  ExpiryDays: number | null
  Upload: Value
  Download: Value
  Used: Value
  Forecast: Value
  Limit: number
  Minutes: number
  Expected: number
}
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
  return v.toFixed(1) + '%'
}
let seq = 0,
  busy = false
const json = api
async function live() {
  if (locked.value || busy || document.hidden) return
  busy = true
  try {
    nodes.value = await json<NodeInfo[]>('/api/live')
    disconnected.value = false
    if (!current.value) {
      name.value = nodes.value[0]?.Name ?? ''
      page.value = nodes.value.length > 1 ? 'fleet' : 'single'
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
const u = computed(() => overview.value?.Usage)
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
  if (risk.value) return tr('按近期用量估算，本周期流量可能超额')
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
  return Number(v.toFixed(v >= 100 ? 1 : 2)) + ' ' + unit[i]
}
function date(t: number) {
  const d = new Date((t + (u.value?.Offset ?? 480) * 60) * 1000)
  return d.getUTCMonth() + 1 + tr(' 月 ') + d.getUTCDate() + tr(' 日')
}
function currentValue(k: string) {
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
  <main v-else :class="{ multi: nodes.length > 1 }">
    <header>
      <div class="logo">
        <img src="/icon.svg" alt="" width="31" height="31" />VPSLens<small v-if="demo" class="demo">{{
          language === 'zh' ? '演示数据' : 'Demo'
        }}</small>
      </div>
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
    <Fleet v-if="page === 'fleet'" :nodes="nodes" @choose="choose" />
    <Compare v-else-if="page === 'compare'" :nodes="nodes" :speeds="speeds" />
    <section v-else-if="page === 'speed'">
      <h2>{{ tr('本地测速') }}</h2>
      <SpeedPanel :nodes="nodes" :node="name" :speeds="speeds" all @refresh="refreshExtra" />
    </section>
    <template v-else>
      <button v-if="nodes.length > 1" class="back link" @click="goto('fleet')">
        {{ tr('‹ 全部服务器') }}
      </button>
      <div class="grid">
        <section class="live">
          <div class="row">
            <h1>
              <i :class="{ off: !isUp }" :aria-label="isUp ? tr('在线') : tr('未连接')"></i>
              <select v-if="nodes.length > 1" :aria-label="tr('切换服务器')" v-model="name">
                <option v-for="n in nodes" :key="n.Name">{{ n.Name }}</option>
              </select>
              <button v-else @click="open('info')">
                {{ name || tr('等待连接') }} <span class="arrow">›</span>
              </button>
            </h1>
            <small>{{
              isUp
                ? when(current?.At ?? 0) + tr(' 更新')
                : current?.At
                  ? tr('数据已过期')
                  : tr('等待采集')
            }}</small>
          </div>
          <button v-if="nodes.length > 1" class="link" @click="open('info')">
            {{ tr('主机信息 ›') }}
          </button>
          <div class="metrics">
            <button
              v-for="(label, k) in metrics"
              :key="k"
              @click="open('history', String(k))"
              :aria-label="label + tr('历史')"
            >
              <span>{{ label }}</span>
              <b
                >{{ currentValue(k).split(' ')[0].replace('%', '')
                }}<em v-if="currentValue(k).endsWith('%')">%</em></b
              >
              <small v-if="k === 'tx' || k === 'rx'">{{ currentValue(k).split(' ')[1] }}</small>
              <Spark v-else :values="series[k]?.Values" metric />
            </button>
          </div>
          <div class="row billing" v-if="expiry || duration || current?.Price">
            <small :class="{ bad: overdue != null && overdue <= 3 }">{{
              [current?.Price, expiry].filter(Boolean).join(' · ')
            }}</small
            ><small v-if="duration"
              >{{ tr('已运行 ') }}<b>{{ duration }}</b></small
            >
          </div>
        </section>
        <section class="flow">
          <button class="row" @click="open('usage')">
            <h2>{{ u?.ResetDay ? tr('本周期流量') : tr('本月流量') }}</h2>
            <b v-if="pct != null" :class="{ bad: risk || pct >= 90 }"
              >{{ pct.toFixed(1) }}% <span class="arrow">›</span></b
            >
            <small v-else>{{ tr('按已采集时段累计 ') }}<span class="arrow">›</span></small>
          </button>
          <template v-if="u && u.Used != null">
            <div class="row amount">
              <div>
                <strong>{{ traffic(u.Used) }}</strong
                ><small v-if="u.Limit"> / {{ traffic(u.Limit) }}</small>
              </div>
              <small v-if="u.Limit"
                >{{ tr('剩余 ') }}<b>{{ traffic(Math.max(0, u.Limit - u.Used)) }}</b></small
              >
              <small v-else>{{ u.ResetDay ? tr('本期') : tr('当月') }}{{ tr('已采集') }}</small>
            </div>
            <progress
              v-if="pct != null"
              :value="pct"
              max="100"
              :class="{ warn: risk || pct >= 90, critical: pct >= 100 }"
              :aria-label="tr('已用流量')"
            ></progress>
            <div class="row foot">
              <small>↑ {{ traffic(u.Upload) }}　↓ {{ traffic(u.Download) }}</small>
              <small v-if="u.ResetDay && overview"
                >{{ tr('距重置 ') }}{{ Math.ceil((u.Until - overview.To) / 86400) }}{{ tr(' 天') }}</small
              >
              <small v-else>{{ tr('自然月') }}</small>
            </div>
            <small class="partial" v-if="u.Limit && u.Minutes < u.Expected">{{
              tr('记录不完整，剩余额度仅供参考')
            }}</small>
          </template>
          <p v-else>{{ overviewError ? tr('流量读取失败') : tr('暂无流量样本') }}</p>
        </section>
        <section class="network">
          <div class="row">
            <h2>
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
          </div>
          <div class="legend">
            <span>{{ tr('探测目标') }}</span
            ><span>{{ tr('近 24 小时') }}</span
            ><span>{{ tr('最新值') }}</span>
          </div>
          <button class="probe" v-for="k in probes" :key="k" @click="open('history', k)">
            <span>{{ k.split('/')[1] }}<small v-if="k.startsWith('icmp/')"> ICMP</small></span
            ><Spark :values="series[k]?.Values" :failures="series[k]?.Failures" />
            <b :class="{ bad: fresh && current?.Probes?.[k] == null }"
              >{{
                !fresh
                  ? tr('已过期')
                  : current?.Probes?.[k] == null
                    ? k.startsWith('icmp/')
                      ? tr('未响应')
                      : tr('连接失败')
                    : show(current?.Probes?.[k], k)
              }}
              <span class="arrow">›</span></b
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
        <Routes v-if="name" :name="name" :enabled="!!current?.CanTrace" />
        <section class="local">
          <button class="row" :disabled="demo" @click="open('speed')">
            <h2>{{ tr('本地测速') }}</h2>
            <b class="link" v-if="!demo">{{ tr('手动检测 ›') }}</b>
          </button>
          <div class="triplet">
            <div>
              {{ tr('响应 ms') }}<b>{{ val(latest?.Latency) }}</b>
            </div>
            <div>
              {{ tr('下载 Mbps') }}<b>{{ val(latest?.Down) }}</b>
            </div>
            <div>
              {{ tr('上传 Mbps') }}<b>{{ val(latest?.Up) }}</b>
            </div>
          </div>
          <p v-if="latest">
            {{ latest.Network }} · {{ pathNames[latest.Path] }} · {{ stamp(latest.At) }}
          </p>
          <p v-else>{{ tr('尚未测速。不会自动消耗带宽。') }}</p>
        </section>
      </div></template
    >
    <div class="bottom" v-if="nodes.length > 1">
      <button
        v-for="(v, k) in navItems"
        :key="k"
        :class="{ selected: page === k || (page === 'single' && k === 'fleet') }"
        @click="k === 'settings' ? open('settings') : goto(k)"
      >
        {{ v }}
      </button>
    </div>
    <footer>{{ tr('主机每 5 秒更新　·　已配置目标每分钟检测') }}</footer>
    <dialog ref="dialog" @close="close" :aria-label="tr('详情')">
      <div class="row sheet-head">
        <h2>{{ decor[mode] || title + tr('趋势') }}</h2>
        <button @click="dialog?.close()">{{ tr('完成') }}</button>
      </div>
      <SpeedPanel
        v-if="!demo && mode === 'speed'"
        :nodes="nodes"
        :node="name"
        :speeds="speeds"
        :all="false"
        @refresh="refreshExtra"
      />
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
          <small>VPSLens 1.0.0-rc.1</small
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
          {{ tr('已记录流量 ') }}<b>{{ traffic(u.Used) }}</b>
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
        <p>{{ tr('本机按网卡字节增量统计，1 GB = 10⁹ 字节。缺失时段不补零，实际结算以服务商为准。') }}</p>
        <p v-if="u.Limit">
          {{ tr('本周期已满 24 小时且采集覆盖率达到 98% 后，按最近最多 7 天的平均用量估算剩余时段。') }}
        </p>
      </div>
      <p v-if="mode === 'usage' && !u">{{ tr('暂无流量数据') }}</p>
      <template v-if="mode === 'history'">
        <div class="row">
          <small class="node">{{ name }}</small
          ><small v-if="hist"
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
            <span>{{ show(top) }}</span
            ><span>{{ show(top / 2) }}</span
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
            }}</span
            ><span>{{ when(range === '24h' ? hist.To - 43200 : (hist.From + hist.To) / 2, true) }}</span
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
          }}</span
          ><button v-if="historyError" @click="load(true)">{{ tr('重新读取') }}</button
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
