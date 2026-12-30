<script setup lang="ts">
import { isBackup, size, orderNet, latency, estimate } from "./fleet-ui"
import { t } from './measure'
import { routeQualityText } from './route-quality'
import { tr, language, changeLanguage, eventText } from './language'
import { computed, onUnmounted, ref, watch } from 'vue'
import { demo, api, stamp, val, type Route } from './client'
const p = defineProps<{ name: string; enabled: boolean; running: boolean; count: number }>()
const routes = ref<Route[]>([]),
  message = ref(''),
  wait = ref(false)
const recent = computed(() =>
  routes.value.filter(
    (r, i, a) => a.findIndex((q) => q.Label === r.Label && q.Family === r.Family) === i,
  ).sort((a,b)=>orderNet(a.Label)-orderNet(b.Label)),
)
function shortPath(r: Route) {
  if(r.Quality) return routeQualityText(r.Quality)
  if(r.Details?.International && r.Details.Access) return (r.Details.International==='CN2 clues'?t('CN2 特征','CN2 clues'):r.Details.International)+' → '+r.Details.Access
  if (r.Segment) {
    const tail = r.Tail?.split(' ')[0]
    const same =
      (tail === '电信' && /^(CN2\??|163|CTGNet)$/.test(r.Segment)) ||
      (tail === '联通' && /^(AS4837|9929|AS9929|联通国际)$/.test(r.Segment)) ||
      (tail === '移动' && /^(CMI|CMIN2)$/.test(r.Segment))
    const segment = r.Segment.replace(/CN2[?]/g, t('CN2 特征', 'CN2 hint'))
    return eventText(
      segment + (tail && !same && !(tail === '联通' && segment.endsWith('AS4837')) ? ' → ' + tail : ''),
    )
  }
  const networks = r.Path.split(' → ').filter((v) => /电信|联通|移动/.test(v))
  if (networks.length) return eventText(networks.join(' → '))
  if (!r.Reached) return t('线路待确认', 'Unknown route')
  return r.Path.length < 22
    ? eventText(r.Path)
    : t('可见 ' + r.Visible + ' 跳', r.Visible + ' visible hops')
}
function summary(r: Route) {
  if (r.Reached) return t('已到达', 'Reached')
  if (r.TCPMS != null) return t('TCP 可达', 'TCP OK')
  if (r.Error) return t('探测错误', 'Trace error')
  return t('终点未确认', 'Unconfirmed')
}
function method(r: Route) {
  return r.Alternate === 'icmp-reached' ? 'ICMP' : 'UDP'
}
const snapshots = ref<Record<string, Route[]>>({})
const periods = ref<Record<string, number>>({})
const failed = ref<Record<string, boolean>>({})
async function historyFor(r: Route, days: number) {
  const id = p.name,
    key = r.Label
  periods.value[key] = days
  failed.value[key] = false
  try {
    const data = await api<Route[]>(
      '/api/routes?node=' + encodeURIComponent(id) + '&history=' + encodeURIComponent(key),
    )
    if (id === p.name) snapshots.value[key] = data.filter((x) => x.Label === key && x.Family === r.Family)
  } catch {
    if (id === p.name) failed.value[key] = true
  }
}
function records(r: Route) {
  const days = periods.value[r.Label]
  if (!days) return routes.value.filter((x) => x.Label === r.Label && x.Family === r.Family).slice(0, 10)
  const today = Math.floor((Date.now() / 1000 + 28800) / 86400)
  return (snapshots.value[r.Label] ?? []).filter((x) => Math.floor((x.At + 28800) / 86400) > today - days)
}
function lastVisible(r: Route) {
  const h = r.Hops.slice()
    .reverse()
    .find((h) => h.Address)
  return h ? '#' + h.TTL + (h.AS ? ' · AS' + h.AS : '') : t('无', 'None')
}
let timer: number
let before: Map<string, number> | undefined

async function refresh() {
  const id = p.name
  try {
    const x = await api<Route[]>('/api/routes?node=' + encodeURIComponent(id))
    if (id === p.name) {
      routes.value = x
      if (
        wait.value &&
        before &&
        new Set(x.filter((r) => r.At > (before?.get(r.Label) ?? 0)).map((r) => r.Label)).size >=
          Math.max(1, p.count)
      ) {
        clearInterval(timer)
        wait.value = false
        message.value = t('检测已完成', 'Check complete')
      }
    }
  } catch {
    if (id === p.name) message.value = tr('回程记录读取失败')
  }
}
async function start() {
  const id = p.name
  try {
    before = new Map(recent.value.map((r) => [r.Label, r.At]))
    wait.value = true
    await api('/api/routes?node=' + encodeURIComponent(id), {})
    if (p.name !== id) return
    message.value = t('正在追踪回程，结果会逐条更新。', 'Checking routes. Results appear as they arrive.')
    let left = 52
    clearInterval(timer)
    timer = window.setInterval(() => {
      if (--left <= 0) {
        clearInterval(timer)
        wait.value = false
        message.value = t('等待新记录，稍后自动更新', 'Waiting for new samples')
      }
      void refresh()
    }, 5000)
  } catch (e) {
    if (id !== p.name) return
    message.value = e instanceof Error ? e.message : tr('请求失败')
    wait.value = false
  }
}
watch(
  () => p.name,
  () => {
    routes.value = []
    periods.value = {}
    snapshots.value = {}
    failed.value = {}
    message.value = ''
    wait.value = false
    clearInterval(timer)
    void refresh()
  },
  { immediate: true },
)
watch(
  () => p.running,
  (now, prev) => {
    if (prev && !now) void refresh()
  },
)
const regular = window.setInterval(() => {
  if (!document.hidden) void refresh()
}, 60000)
onUnmounted(() => {
  clearInterval(timer)
  clearInterval(regular)
})
</script>
<template>
  <section class="routes">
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
          <circle cx="5" cy="6" r="2.5" />
          <circle cx="19" cy="18" r="2.5" />
          <path d="M8 6h10a3 3 0 0 1 0 6H6a3 3 0 0 0 0 6h10" /></svg
        >{{ tr('回程线路') }}
      </h2>
      <button class="link dashboard-card-action" v-if="enabled" :disabled="wait || running" @click="start">
        {{ wait || running ? tr('检测中') : tr('重新检测') }}</button><small v-else-if="!demo">{{
        tr('未启用')
      }}</small>
    </div>
    <p v-if="enabled && !demo">{{ t('每天 21:00 自动检测（北京时间）', 'Daily at 21:00 UTC+8') }}</p>
    <p role="status" v-if="message">{{ message }}</p>
    <p v-if="!recent.length">
      {{
        enabled
          ? running || wait
            ? t('正在检测回程线路…', 'Checking routes…')
            : t('暂无记录，可点击重新检测。', 'No records. Run a check above.')
          : tr('尚未配置经实测验证的回程目标。')
      }}
    </p>
    <details v-for="r in recent" :key="r.Label + r.Family">
      <summary>
        <b>{{ r.Label }}</b><span>{{ r.Quality?.Line ? estimate(r) : shortPath(r) }}</span>
        <span
          class="pill"
          :class="{
            abnormal: !!r.Error || r.Conflict,
            quiet: !r.Reached && r.TCPMS == null && !r.Error && !r.Conflict,
          }"
          >{{ summary(r) }}</span><span>›</span>
      </summary>
      <p>
        {{ r.Family }} · {{ method(r) }} · {{ stamp(r.At) }} ·
        {{ r.Reached ? tr('到达目标') : t('UDP 未确认终点', 'UDP destination unconfirmed') }} ·
        {{ t('可见跳数', 'Visible hops') }} {{ r.Visible ?? r.Hops.length }} / {{ r.Hops.length }}
      </p>
      <p v-if="r.Quality">{{t('算法推断','Inferred')}} · {{r.Quality.Raw}}<template v-if="r.Quality.EntryTTL"> · {{t('估计入口','Estimated entry')}} #{{r.Quality.EntryTTL}} <template v-if="r.Quality.EntryAS">AS{{r.Quality.EntryAS}}</template></template>
        <template v-if="r.Quality.Approximate"> · {{t('脱敏网段估算','Masked prefix estimate')}}</template> · <a href="https://db-ip.com" rel="noreferrer">IP Geolocation by DB-IP</a></p>
      <p v-if="r.Alternate === 'icmp-reached'">
        {{
          t(
            'UDP 未确认终点，以下跳点来自 ICMP 补测。',
            'UDP unconfirmed. Hops below are from the ICMP retry.',
          )
        }}
      </p>
      <p v-if="r.Alternate === 'icmp-unavailable'">
        {{ t('ICMP 补测不可用，已保留 UDP 记录。', 'ICMP unavailable. Showing UDP results.') }}
      </p>
      <p v-if="r.Alternate === 'icmp-unconfirmed'">
        {{ t('ICMP 补测也未确认终点。', 'ICMP also returned no destination reply.') }}
      </p>
      <p v-if="!r.Reached">
        {{ t('最后可见', 'Last visible') }} {{ lastVisible(r) }} ·
        {{
          t(
            '探测到第 ' + r.Hops.length + ' 跳，不能据此判断断网或丢包率。',
            'Probed ' + r.Hops.length + ' hops. Missing replies do not establish an outage or loss rate.',
          )
        }}
      </p>
      <p v-if="!r.Reached && r.TCPMS != null && r.TCPAt">
        {{ t('同一 IP 的 TCP 探测成功', 'TCP succeeded at the same IP') }} · {{ stamp(r.TCPAt) }} ·
        {{ val(r.TCPMS) }} ms
      </p>
      <dl v-if="r.Details">
        <dt>{{t('海外上游','Overseas network')}}</dt><dd>{{r.Details.Foreign||t('未知','Unknown')}}</dd>
        <dt>{{t('国际骨干','International backbone')}}</dt><dd>{{r.Details.International==='CN2 clues'?t('CN2 特征（跨境未证实）','CN2 clues (crossing not verified)'):(r.Details.International||t('未知','Unknown'))}}</dd>
        <dt>{{t('大陆入口','Mainland handoff')}}</dt><dd>{{r.Details.Entrance||t('未知','Unknown')}} <small v-if="r.Details.Source">{{r.Details.Source}} · {{r.Details.Revision}}</small></dd>
        <dt>{{t('国内接入','Domestic access')}}</dt><dd>{{r.Details.Access||t('未知','Unknown')}}</dd>
      </dl>
      <p v-for="a in r.Attempts" :key="a.Method">{{a.Method}} · {{a.Reached?t('已到达','Reached'):a.Status==='unavailable'?t('不可用','Unavailable'):t('终点未确认','Endpoint unconfirmed')}} · {{a.Visible}} {{t('可见跳','visible hops')}}</p>
      <p>{{ t('中间网络', 'Transit') }}　{{ eventText(r.Path) }}</p>
      <p v-if="r.Segment">
        {{ t('可见线路段', 'Visible segments') }}　{{ eventText(r.Segment) }}
        <template v-if="r.Reached">
          · {{ t('连续到达且一致', 'Consecutive matches') }} {{ r.Repeat || 0 }} / 3</template
        >
      </p>
      <p v-else>
        {{
          t(
            '缺少骨干证据。末段或目标的 ASN 不能证明跨境线路。',
            'Not enough evidence. Access and destination ASNs cannot identify the international path.',
          )
        }}
      </p>
      <p v-if="r.LegacyEvidence">{{t('旧记录来源（入口精度未核实）','Legacy source (handoff precision not verified)')}} · {{r.LegacyEvidence.Source}} {{r.LegacyEvidence.Revision}}</p>
      <p v-if="r.Reinterpretation">{{t('按当前目录重算，不是原观测','Reinterpreted with the current catalog, not the original observation')}} · {{stamp(r.Reinterpretation.InterpretedAt)}}<br>{{t('大陆入口','Mainland handoff')}} {{r.Reinterpretation.Details.Entrance||t('未知','Unknown')}} · {{r.Reinterpretation.Details.Source}} {{r.Reinterpretation.Details.Revision}} <span v-if="r.Reinterpretation.Details.Conflict">{{t('证据冲突','Conflicting evidence')}}</span></p>
      <p v-if="r.Tail">{{ t('后段可见网络', 'Downstream network') }} · {{ eventText(r.Tail) }}</p>
      <p v-if="r.CN2Prefixes">
        {{ t('不同的 59.43 子网', 'Distinct 59.43 subnets') }} · {{ r.CN2Prefixes }} × /24 ·
        {{ t('仅凭这些跳点无法区分 GIA 和 GT。', 'These hops alone cannot distinguish GIA from GT.') }}
      </p>
      <p v-if="r.Conflict" class="bad">
        {{
          t(
            '网段与 ASN 不一致，冲突跳不用于判断骨干。',
            'Conflicting ASN and prefix. Hop excluded from classification.',
          )
        }}
      </p>
      <p v-if="r.Error" class="bad">{{ eventText(r.Error) }}</p>
      <p>
        {{ tr('显示脱敏网段和可见 ASN。星号表示该跳未返回诊断信息，不能据此判定丢包或商业套餐等级。') }}
      </p>
      <div v-for="h in r.Hops" :key="h.TTL" class="hop">
        <span>{{ h.TTL }}</span><span
          >{{ h.Address || '＊'
          }}<small v-if="h.AS"
            >AS{{ h.AS }} {{ eventText((h.Carrier || '').replace('AS' + h.AS, '')) }}</small
          ><small v-if="h.Evidence">{{ eventText(h.Evidence) }}</small
          ><small v-if="r.Reached && h.TTL === r.Hops.length">{{
            t('目标节点', 'Destination')
          }}</small></span
        ><b>{{ h.MS != null ? val(h.MS) + ' ms' : '—' }}</b>
      </div>
      <div class="row">
        <button
          v-for="days in [0, 7, 30]"
          :key="days"
          class="link"
          :aria-pressed="(periods[r.Label] || 0) === days"
          :style="{ fontWeight: (periods[r.Label] || 0) === days ? 700 : 400 }"
          @click="days ? historyFor(r, days) : (periods[r.Label] = 0)"
        >
          {{ days ? t(days + ' 天', days + ' days') : tr('近期记录') }}
        </button>
      </div>
      <p v-if="periods[r.Label]">
        {{
          failed[r.Label]
            ? tr('回程记录读取失败')
            : t('按北京时间每天显示最后一次结果', 'Last check per day in UTC+8')
        }}
      </p>
      <div v-for="old in records(r)" :key="old.At" class="row smallrow">
        <small>{{ stamp(old.At) }} · {{ method(old) }}</small
        >{{ shortPath(old) }} · {{ summary(old) }}
      </div>
    </details>
  </section>
</template>
