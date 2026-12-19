<script setup lang="ts">
import { tr, language, changeLanguage, eventText } from './language'
import { ref, computed, onUnmounted, watch } from 'vue'
import { api, val, type Device, type Route } from './client'
const props = defineProps<{ nodes: Device[] }>()
const emit = defineEmits<{ choose: [name: string] }>()
const text = ref(''),
  order = ref('name'),
  group = ref('')
const tags = computed(() => Array.from(new Set(props.nodes.map((n) => n.Region).filter(Boolean))))
const filtered = computed(() =>
  props.nodes
    .filter(
      (n) =>
        (!group.value || n.Region === group.value) &&
        (n.Name + ' ' + n.Region).toLowerCase().includes(text.value.trim().toLowerCase()),
    )
    .sort((a, b) =>
      order.value === 'cpu'
        ? (b.Live?.cpu ?? -1) - (a.Live?.cpu ?? -1)
        : order.value === 'status'
          ? Number(a.Online) - Number(b.Online)
          : a.Name.localeCompare(b.Name, 'zh-CN'),
    ),
)
type Info = { limit: string; expiry: string; route: string }
const extras = ref<Record<string, Info>>({})
async function refresh() {
  for (const n of props.nodes) {
    try {
      const [a, r] = await Promise.all([
        api<{ Usage: { Limit: number; Used: number | null; ExpiryDays: number | null } }>(
          '/api/overview?node=' + encodeURIComponent(n.Name),
        ),
        api<Route[]>('/api/routes?node=' + encodeURIComponent(n.Name)),
      ])
      const u = a.Usage
      extras.value[n.Name] = {
        limit:
          u.Used == null
            ? tr('流量待采集')
            : u.Limit
              ? tr('已用 ') + val((u.Used / u.Limit) * 100) + '%'
              : val(u.Used / 1e9) + ' GB',
        expiry:
          u.ExpiryDays == null
            ? ''
            : u.ExpiryDays < 0
              ? tr('已到期')
              : tr('剩余 ') + u.ExpiryDays + tr(' 天'),
        route: r
          .filter((x, i) => r.findIndex((y) => y.Label === x.Label) === i)
          .map((x) => eventText(x.Path))
          .join(' · '),
      }
    } catch {}
  }
}
watch(() => props.nodes.map((n) => n.Name).join('|'), refresh, { immediate: true })
const timer = window.setInterval(() => {
  if (!document.hidden) void refresh()
}, 60000)
onUnmounted(() => clearInterval(timer))
function rate(v: number | null | undefined) {
  return v == null ? '—' : v >= 1048576 ? val(v / 1048576) + ' M' : val(v / 1024) + ' K'
}
</script>
<template>
  <div class="row fleethead">
    <h2>{{ tr('我的服务器') }}</h2>
    <small>{{ nodes.filter((n) => n.Online).length }} / {{ nodes.length }}{{ tr(' 在线') }}</small>
  </div>
  <div class="filters" v-if="nodes.length >= 6">
    <input
      v-model="text"
      type="search"
      :placeholder="tr('搜索名称或地区')"
      :aria-label="tr('搜索服务器')"
    />
    <select v-model="group" :aria-label="tr('地区')">
      <option value="">{{ tr('全部地区') }}</option>
      <option v-for="g in tags" :key="g">{{ g }}</option>
    </select>
    <select v-model="order" :aria-label="tr('排序')">
      <option value="name">{{ tr('按名称') }}</option>
      <option value="cpu">{{ tr('按 CPU') }}</option>
      <option value="status">{{ tr('离线优先') }}</option>
    </select>
  </div>
  <div class="fleetgrid">
    <section v-for="n in filtered" :key="n.Name" class="hostcard">
      <button class="wide" @click="emit('choose', n.Name)">
        <div class="row">
          <h2><i :class="{ off: !n.Online }"></i>{{ n.Name }}</h2>
          <small>{{ n.Online ? n.Region : tr('数据过期') }}　›</small>
        </div>
        <div class="metrics" v-if="n.Online">
          <div
            v-for="(label, k) in {
              cpu: 'CPU',
              mem: tr('内存'),
              disk: tr('存储'),
              tx: tr('↑ 每秒'),
              rx: tr('↓ 每秒'),
            }"
            :key="k"
          >
            <small>{{ label }}</small
            ><b>{{
              k === 'tx' || k === 'rx'
                ? rate(n.Live?.[k])
                : val(n.Live?.[k], 0) + (n.Live?.[k] == null ? '' : '%')
            }}</b>
          </div>
        </div>
        <div
          v-if="n.Online && n.Checked && n.At - n.Checked <= 90 && nodes.length < 6"
          class="probechips"
        >
          <span v-for="(v, k) in n.Probes" :key="k"
            >{{ String(k).split('/')[1] }}
            <b :class="{ bad: v == null }">{{ v == null ? tr('失败') : val(v) + ' ms' }}</b></span
          >
        </div>
        <p v-if="extras[n.Name]?.route && nodes.length < 6">
          {{ tr('回程　') }}{{ extras[n.Name].route }}
        </p>
        <div class="row foot">
          <small>{{ extras[n.Name]?.limit }}</small
          ><small>{{ extras[n.Name]?.expiry }}</small>
        </div>
      </button>
    </section>
  </div>
  <p v-if="!filtered.length">{{ tr('没有匹配的节点') }}</p>
</template>
