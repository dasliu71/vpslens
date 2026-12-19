<script setup lang="ts">
import { t } from './measure'
import { tr, language, changeLanguage, eventText } from './language'
import { computed, onUnmounted, ref, watch } from 'vue'
import { demo, api, stamp, val, type Route } from './client'
const p = defineProps<{ name: string; enabled: boolean; count: number }>()
const routes = ref<Route[]>([]),
  message = ref(''),
  wait = ref(false)
const recent = computed(() =>
  routes.value.filter(
    (r, i, a) => a.findIndex((q) => q.Label === r.Label && q.Family === r.Family) === i,
  ),
)
function shortPath(r: Route) {
  if (r.Segment) {
    const tail = r.Tail?.split(' ')[0]
    const same =
      (tail === '电信' && /^(CN2\??|163|CTGNet)$/.test(r.Segment)) ||
      (tail === '联通' && /^(AS4837|9929|AS9929|联通国际)$/.test(r.Segment)) ||
      (tail === '移动' && /^(CMI|CMIN2)$/.test(r.Segment))
    return eventText(r.Segment + (tail && !same ? ' → ' + tail : ''))
  }
  const networks = r.Path.split(' → ').filter((v) => /电信|联通|移动/.test(v))
  if (networks.length) return eventText(networks.join(' → '))
  if (!r.Reached) return t('尚未到达目标', 'Not reached')
  return r.Path.length < 22
    ? eventText(r.Path)
    : t('可见 ' + r.Visible + ' 跳', r.Visible + ' visible hops')
}
function summary(r: Route) {
  if (!r.Reached) return t('路径不全', 'Incomplete')
  if (r.Conflict) return t('证据冲突', 'Conflict')
  if (!r.Segment) return t('骨干待确认', 'Unconfirmed')
  if (r.Segment.includes('?')) return t('网段线索', 'Prefix only')
  return r.Repeat === 3 ? t('连续 3 次', '3 in a row') : t('可见段', 'Seen')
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
    message.value = tr('已请求重测，完成后自动更新。每 5 分钟可发起一次。')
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
    message.value = ''
    wait.value = false
    clearInterval(timer)
    void refresh()
  },
  { immediate: true },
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
    <div class="row">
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
      <button class="link" v-if="enabled" :disabled="wait" @click="start">
        {{ wait ? tr('检测中') : tr('重新检测') }}</button><small v-else-if="!demo">{{
        tr('未启用')
      }}</small>
    </div>
    <p v-if="message">{{ message }}</p>
    <p v-if="!recent.length">
      {{ enabled ? tr('等待首次回程记录') : tr('尚未配置经实测验证的回程目标。') }}
    </p>
    <details v-for="r in recent" :key="r.Label + r.Family">
      <summary>
        <b>{{ r.Label }}</b><span>{{ shortPath(r) }}</span>
        <span
          class="pill"
          :class="{
            abnormal: !r.Reached || r.Conflict,
            quiet: r.Reached && (!r.Segment || r.Segment.includes('?')),
          }"
          >{{ summary(r) }}</span><span>›</span>
      </summary>
      <p>
        {{ r.Family }} · {{ stamp(r.At) }} · {{ r.Reached ? tr('到达目标') : tr('路径不完整') }} ·
        {{ t('可见跳数', 'Visible hops') }} {{ r.Visible ?? r.Hops.length }} / {{ r.Hops.length }}
      </p>
      <p>{{ t('中间网络', 'Transit') }}　{{ eventText(r.Path) }}</p>
      <p v-if="r.Segment">
        {{ t('可见线路段', 'Visible segments') }}　{{ eventText(r.Segment) }} ·
        {{ t('连续到达且一致', 'Consecutive matches') }} {{ r.Repeat || 0 }} / 3
      </p>
      <p v-else>
        {{
          t(
            '缺少骨干证据。末段或目标的 ASN 不能证明跨境线路。',
            'Not enough evidence. Access and destination ASNs cannot identify the international path.',
          )
        }}
      </p>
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
      <h3>{{ tr('近期记录') }}</h3>
      <div
        v-for="old in routes.filter((x) => x.Label === r.Label && x.Family === r.Family).slice(0, 10)"
        :key="old.At"
        class="row smallrow"
      >
        <small>{{ stamp(old.At) }}</small>{{ eventText(old.Segment || old.Path) }}
      </div>
    </details>
  </section>
</template>
