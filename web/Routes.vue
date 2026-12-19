<script setup lang="ts">
import { tr, language, changeLanguage, eventText } from './language'
import { computed, onUnmounted, ref, watch } from 'vue'
import { demo, api, stamp, val, type Route } from './client'
const p = defineProps<{ name: string; enabled: boolean }>()
const routes = ref<Route[]>([]),
  message = ref(''),
  wait = ref(false)
const recent = computed(() =>
  routes.value.filter((r, i, a) => a.findIndex((q) => q.Label === r.Label) === i),
)
let timer: number
async function refresh() {
  const id = p.name
  try {
    const x = await api<Route[]>('/api/routes?node=' + encodeURIComponent(id))
    if (id === p.name) routes.value = x
  } catch {
    if (id === p.name) message.value = tr('回程记录读取失败')
  }
}
async function start() {
  const id = p.name
  try {
    wait.value = true
    await api('/api/routes?node=' + encodeURIComponent(id), {})
    message.value = tr('已请求重测，完成后自动更新。每 5 分钟可发起一次。')
    let left = 45
    clearInterval(timer)
    timer = window.setInterval(() => {
      if (--left <= 0) {
        clearInterval(timer)
        wait.value = false
        message.value = ''
      }
      void refresh()
    }, 5000)
  } catch (e) {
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
      <h2>{{ tr('回程线路') }}</h2>
      <button class="link" v-if="enabled" :disabled="wait" @click="start">
        {{ wait ? tr('检测中') : tr('重新检测') }}</button
      ><small v-else-if="!demo">{{ tr('未启用') }}</small>
    </div>
    <p v-if="message">{{ message }}</p>
    <p v-if="!recent.length">
      {{ enabled ? tr('等待首次回程记录') : tr('尚未配置经实测验证的回程目标。') }}
    </p>
    <details v-for="r in recent" :key="r.Label">
      <summary>
        <span
          >{{ r.Label }}<small>{{ r.Family }} · {{ stamp(r.At) }}</small></span
        ><b
          >{{ eventText(r.Path)
          }}<small
            >{{ r.Reached ? tr('到达目标') : tr('路径不完整') }}{{ tr(' · 依据')
            }}{{ eventText(r.Confidence) }}</small
          ></b
        >
      </summary>
      <p v-if="r.Error" class="bad">{{ eventText(r.Error) }}</p>
      <p>
        {{ tr('显示脱敏网段和可见 ASN。星号表示该跳未返回诊断信息，不能据此判定丢包或商业套餐等级。') }}
      </p>
      <div v-for="h in r.Hops" :key="h.TTL" class="hop">
        <span>{{ h.TTL }}</span
        ><span
          >{{ h.Address || '＊' }}<small v-if="h.AS">AS{{ h.AS }} {{ eventText(h.Carrier) }}</small></span
        ><b>{{ h.MS != null ? val(h.MS) + ' ms' : '—' }}</b>
      </div>
      <h3>{{ tr('近期记录') }}</h3>
      <div
        v-for="old in routes.filter((x) => x.Label === r.Label).slice(0, 10)"
        :key="old.At"
        class="row smallrow"
      >
        <small>{{ stamp(old.At) }}</small
        >{{ eventText(old.Path) }}
      </div>
    </details>
  </section>
</template>
